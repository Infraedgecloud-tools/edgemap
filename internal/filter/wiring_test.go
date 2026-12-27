package filter

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/parse"
	"github.com/Infraedgecloud-tools/edgemap/internal/plan"
)

func build(t *testing.T, options graph.Options, files map[string]string) *graph.Graph {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := graph.BuildWith(context.Background(), parse.Terraform{}, dir, options)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

const loadBalancer = `
provider "aws" { region = "eu-west-2" }
resource "aws_lb" "web" {}
resource "aws_lb_listener" "https" {
  load_balancer_arn = aws_lb.web.arn
  certificate_arn   = aws_acm_certificate.web.arn
  default_action { target_group_arn = aws_lb_target_group.web.arn }
}
resource "aws_lb_listener_rule" "api" { listener_arn = aws_lb_listener.https.arn }
resource "aws_lb_target_group" "web" {}
resource "aws_lb_target_group_attachment" "web" {
  target_group_arn = aws_lb_target_group.web.arn
  target_id        = aws_instance.web.id
}
resource "aws_instance" "web" {}
resource "aws_acm_certificate" "web" {}
`

func hasEdge(g *graph.Graph, from, to string) bool {
	return slices.ContainsFunc(g.Edges, func(e graph.Edge) bool { return e.From == from && e.To == to })
}

func TestWiringFoldsAndCarriesItsArrows(t *testing.T) {
	input := build(t, graph.Options{}, map[string]string{"main.tf": loadBalancer})
	g := Apply(input, Options{})
	for _, id := range []string{"aws_lb_listener.https", "aws_lb_listener_rule.api", "aws_lb_target_group_attachment.web"} {
		if g.Nodes[id] != nil {
			t.Errorf("%s was not folded", id)
		}
	}
	for _, want := range [][2]string{{"aws_lb.web", "aws_lb_target_group.web"}, {"aws_lb.web", "aws_acm_certificate.web"}, {"aws_lb_target_group.web", "aws_instance.web"}} {
		if !hasEdge(g, want[0], want[1]) {
			t.Errorf("missing arrow %s -> %s in %v", want[0], want[1], g.Edges)
		}
	}
	if got := g.Nodes["aws_lb.web"].Folded; !slices.Equal(got, []string{"aws_lb_listener.https", "aws_lb_listener_rule.api"}) {
		t.Errorf("load balancer folded %v", got)
	}
	if shown := Apply(input, Options{ShowWiring: true}); shown.Nodes["aws_lb_listener.https"] == nil {
		t.Error("--show-wiring did not draw the listener")
	}
}

func TestPlannedRemovalOfWiringIsDrawn(t *testing.T) {
	g := build(t, graph.Options{KeepDisabled: true}, map[string]string{"main.tf": loadBalancer})
	change := func(address, kind, action string) plan.Change {
		c := plan.Change{Address: address, Type: kind}
		c.Change.Actions = []string{action}
		return c
	}
	if _, err := plan.Apply(g, []plan.Change{
		change("aws_lb_listener.https", "aws_lb_listener", "delete"),
		change("aws_lb_target_group_attachment.web", "aws_lb_target_group_attachment", "create"),
	}); err != nil {
		t.Fatal(err)
	}
	result := Apply(g, Options{})
	if n := result.Nodes["aws_lb_listener.https"]; n == nil || n.Change != "destroy" {
		t.Error("a listener about to be destroyed was folded away")
	}
	if n := result.Nodes["aws_lb_target_group.web"]; n.Change != "update" || !slices.Contains(n.Badge, "wiring: change 1") {
		t.Errorf("target group does not report its changing attachment: %q %v", n.Change, n.Badge)
	}
}

func TestSharedAndOwnerlessWiringStaysDrawn(t *testing.T) {
	g := Apply(build(t, graph.Options{}, map[string]string{"main.tf": `
provider "aws" { region = "eu-west-2" }
resource "aws_cloudwatch_log_group" "shared" {}
resource "aws_lambda_function" "a" { log_group = aws_cloudwatch_log_group.shared.name }
resource "aws_lambda_function" "b" { log_group = aws_cloudwatch_log_group.shared.name }
resource "aws_route" "outside" { route_table_id = "rtb-1" }
`}), Options{})
	for _, id := range []string{"aws_cloudwatch_log_group.shared", "aws_route.outside"} {
		if g.Nodes[id] == nil {
			t.Errorf("%s is missing", id)
		}
	}
}

func TestSwitchedOffResourcesAreLeftOut(t *testing.T) {
	files := map[string]string{
		"main.tf": `
provider "aws" { region = var.region }
variable "region" { default = "eu-west-2" }
variable "queue" { default = true }
module "app" {
  source = "./app"
  queue  = var.queue
}
module "none" {
  source = "./app"
  count  = 0
}
`, "app/main.tf": `
variable "queue" {}
variable "topic" { default = false }
locals { queue = aws_sqs_queue.this }
resource "aws_sqs_queue" "this" { count = var.queue ? 1 : 0 }
resource "aws_sns_topic" "this" { count = var.topic ? 1 : 0 }
resource "aws_dynamodb_table" "this" { name = local.queue[0].name }
`,
	}
	input := build(t, graph.Options{}, files)
	g := Apply(input, Options{})
	if g.Nodes["module.app.aws_sqs_queue.this"] == nil || g.Nodes["region:eu-west-2"] == nil {
		t.Errorf("nodes = %v", g.IDs())
	}
	if g.Nodes["module.app.aws_sns_topic.this"] != nil || g.Nodes["module.none.aws_sqs_queue.this"] != nil {
		t.Errorf("switched-off resources are drawn: %v", g.IDs())
	}
	if g.Omitted != 4 {
		t.Errorf("omitted = %d, want 4", g.Omitted)
	}
	if !hasEdge(g, "module.app.aws_dynamodb_table.this", "module.app.aws_sqs_queue.this") {
		t.Errorf("reference through a local was lost: %v", g.Edges)
	}
	if g.Nodes["module.app.aws_sqs_queue.this"].Label != "app" {
		t.Errorf(`"this" was not named after its module: %q`, g.Nodes["module.app.aws_sqs_queue.this"].Label)
	}
	if shown := Apply(input, Options{ShowDisabled: true}); shown.Nodes["module.app.aws_sns_topic.this"] == nil {
		t.Error("--show-disabled did not draw the topic")
	}
	files["terraform.tfvars"] = "queue = false"
	if g := Apply(build(t, graph.Options{}, files), Options{}); g.Nodes["module.app.aws_sqs_queue.this"] != nil {
		t.Error("terraform.tfvars was not applied")
	}
}

// Whatever the diagram leaves out has to be accounted for: folded into a drawn
// owner, switched off, or one of the documented hidden kinds.
func TestNothingDisappears(t *testing.T) {
	for _, fixture := range []string{"two-tier", "multi-az", "local-modules", "vpc-module", "for-each", "broken", "existing-vpc"} {
		input, err := graph.Build(context.Background(), parse.Terraform{}, "../../testdata/"+fixture)
		if err != nil {
			t.Fatal(err)
		}
		if lost := Lost(input, Apply(input, Options{})); len(lost) > 0 {
			t.Errorf("%s: %v disappeared", fixture, lost)
		}
	}
}
