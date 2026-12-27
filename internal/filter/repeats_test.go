package filter

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/plan"
)

// threeRegions calls one module per region, the last with an extra topic.
func threeRegions() map[string]string {
	var main strings.Builder
	main.WriteString("resource \"aws_s3_bucket\" \"logs\" {}\n")
	for i, region := range []string{"eu-west-1", "eu-west-2", "us-east-1"} {
		fmt.Fprintf(&main, `
provider "aws" {
  alias  = %[1]q
  region = %[1]q
}
module "base_%[1]s" {
  source    = "./base"
  bucket    = aws_s3_bucket.logs.id
  topic     = %[2]t
  providers = { aws = aws.%[1]s }
}
`, region, i == 2)
	}
	return map[string]string{"main.tf": main.String(), "base/main.tf": `
variable "bucket" {}
variable "topic" {}
resource "aws_sqs_queue" "events" {}
resource "aws_cloudtrail" "audit" {
  s3_bucket_name = var.bucket
  queue          = aws_sqs_queue.events.arn
}
resource "aws_sns_topic" "extra" { count = var.topic ? 1 : 0 }
`}
}

func TestIdenticalRegionsAreDrawnOnce(t *testing.T) {
	input := build(t, graph.Options{}, threeRegions())
	g := Apply(input, Options{})
	if g.Nodes["region:eu-west-2"] != nil || g.Nodes["region:us-east-1"] == nil {
		t.Errorf("nodes = %v", g.IDs())
	}
	if got := g.Nodes["region:eu-west-1"].Label; got != "2 identical regions: eu-west-1, eu-west-2" {
		t.Errorf("label = %q", got)
	}
	trail := "module.base_eu-west-1.aws_cloudtrail.audit"
	if got := g.Nodes[trail].Repeats; !slices.Equal(got, []string{"module.base_eu-west-2.aws_cloudtrail.audit"}) {
		t.Errorf("repeats = %v", got)
	}
	if !hasEdge(g, trail, "aws_s3_bucket.logs") || !hasEdge(g, trail, "module.base_eu-west-1.aws_sqs_queue.events") {
		t.Errorf("arrows = %v", g.Edges)
	}
	if lost := Lost(input, g); len(lost) > 0 {
		t.Errorf("%v disappeared", lost)
	}
	if shown := Apply(input, Options{ShowRepeats: true}); shown.Nodes["region:eu-west-2"] == nil {
		t.Error("--show-repeats merged regions")
	}
}

func TestRegionWithADifferentPlanStaysSeparate(t *testing.T) {
	g := build(t, graph.Options{KeepDisabled: true}, threeRegions())
	c := plan.Change{Address: "module.base_eu-west-2.aws_sqs_queue.events", Type: "aws_sqs_queue"}
	c.Change.Actions = []string{"delete"}
	if _, err := plan.Apply(g, []plan.Change{c}); err != nil {
		t.Fatal(err)
	}
	if n := Apply(g, Options{}).Nodes[c.Address]; n == nil || n.Change != "destroy" {
		t.Error("a planned removal was merged into another region")
	}
}

func TestInterchangeableSiblingsShareABox(t *testing.T) {
	var main strings.Builder
	main.WriteString("provider \"aws\" { region = \"eu-west-2\" }\nresource \"aws_sns_topic\" \"ops\" {}\n")
	for i := range 6 {
		fmt.Fprintf(&main, "resource \"aws_cloudwatch_metric_alarm\" \"a%d\" { alarm_actions = [aws_sns_topic.ops.arn] }\n", i)
	}
	main.WriteString("resource \"aws_cloudwatch_metric_alarm\" \"alone\" {}\n")
	for i := range 3 {
		fmt.Fprintf(&main, "resource \"aws_sqs_queue\" \"q%d\" {}\n", i)
	}
	input := build(t, graph.Options{}, map[string]string{"main.tf": main.String()})
	g := Apply(input, Options{})
	n := g.Nodes["aws_cloudwatch_metric_alarm.a0"]
	if n.Label != "a0\na1\na2\nand 3 more" || !slices.Contains(n.Badge, "6 alike") {
		t.Errorf("label %q, badges %v", n.Label, n.Badge)
	}
	if g.Nodes["aws_cloudwatch_metric_alarm.alone"] == nil {
		t.Error("an alarm with other arrows was merged")
	}
	if g.Nodes["aws_sqs_queue.q2"] == nil {
		t.Error("three queues were merged; that hides more than it saves")
	}
	if len(g.Edges) != 1 {
		t.Errorf("arrows = %v", g.Edges)
	}
	if lost := Lost(input, g); len(lost) > 0 {
		t.Errorf("%v disappeared", lost)
	}
}

func TestUnlistedAttachmentsFoldByName(t *testing.T) {
	g := Apply(build(t, graph.Options{}, map[string]string{"main.tf": `
provider "aws" { region = "eu-west-2" }
resource "aws_ssoadmin_permission_set" "admin" {}
resource "aws_ssoadmin_managed_policy_attachment" "admin" { permission_set_arn = aws_ssoadmin_permission_set.admin.arn }
resource "aws_quicksight_thing_association" "x" { queue = aws_sqs_queue.q.arn }
resource "aws_sqs_queue" "q" {}
`}), Options{})
	if g.Nodes["aws_ssoadmin_managed_policy_attachment.admin"] != nil {
		t.Error("the attachment was not folded")
	}
	if g.Nodes["aws_quicksight_thing_association.x"] == nil {
		t.Error("an association was folded into another service")
	}
}
