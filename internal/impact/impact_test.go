package impact

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/parse"
	"github.com/Infraedgecloud-tools/edgemap/internal/plan"
)

func build(t *testing.T, text string) *graph.Graph {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	g, err := graph.BuildWith(context.Background(), parse.Terraform{}, dir, graph.Options{KeepDisabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(g.Warnings, " "), "main.tf") {
		t.Fatalf("the test configuration does not parse: %v", g.Warnings)
	}
	return g
}

func fromPlan(t *testing.T, g *graph.Graph, changes string) *Report {
	t.Helper()
	details, err := plan.ReadDetails(strings.NewReader(`{"resource_changes":[` + changes + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	report, err := FromPlan(g, details)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func whatIf(t *testing.T, g *graph.Graph, address string) *Report {
	t.Helper()
	report, err := WhatIf(g, []string{address})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func affected(r *Report) []string {
	var ids []string
	for _, a := range r.Affected {
		ids = append(ids, a.Address)
	}
	slices.Sort(ids)
	return ids
}

func expect(t *testing.T, r *Report, want ...string) {
	t.Helper()
	if got := affected(r); !slices.Equal(got, want) {
		t.Errorf("affected %v, want %v", got, want)
	}
}

const app = `
provider "aws" { region = "eu-west-2" }
resource "aws_vpc" "main" {}
resource "aws_flow_log" "main" { vpc_id = aws_vpc.main.id }
resource "aws_subnet" "a" { vpc_id = aws_vpc.main.id }
resource "aws_nat_gateway" "a" { allocation_id = "eip" }
resource "aws_route_table" "a" { vpc_id = aws_vpc.main.id }
resource "aws_route" "out" {
  route_table_id = aws_route_table.a.id
  nat_gateway_id = aws_nat_gateway.a.id
}
resource "aws_route_table_association" "a" {
  subnet_id      = aws_subnet.a.id
  route_table_id = aws_route_table.a.id
}
resource "aws_security_group" "app" { vpc_id = aws_vpc.main.id }
resource "aws_security_group" "db" { vpc_id = aws_vpc.main.id }
resource "aws_security_group_rule" "db_from_app" {
  security_group_id        = aws_security_group.db.id
  source_security_group_id = aws_security_group.app.id
}
resource "aws_security_group_rule" "db_out" { security_group_id = aws_security_group.db.id }
resource "aws_db_instance" "main" { vpc_security_group_ids = [aws_security_group.db.id] }
resource "aws_lambda_function" "worker" {
  role = aws_iam_role.worker.arn
  vpc_config {
    subnet_ids         = [aws_subnet.a.id]
    security_group_ids = [aws_security_group.app.id]
  }
}
resource "aws_iam_role" "worker" {}
resource "aws_iam_policy" "read" { policy = data.aws_iam_policy_document.read.json }
data "aws_iam_policy_document" "read" {
  statement { resources = [aws_s3_bucket.data.arn] }
}
resource "aws_iam_role_policy_attachment" "read" {
  role       = aws_iam_role.worker.name
  policy_arn = aws_iam_policy.read.arn
}
resource "aws_s3_bucket" "data" {}
resource "aws_s3_bucket_policy" "data" {
  bucket = aws_s3_bucket.data.id
  policy = aws_iam_role.worker.arn
}
`

func TestReachFollowsHowAWSBehaves(t *testing.T) {
	for _, tc := range []struct {
		change string
		want   []string
	}{
		// A policy reaches the function through the attachment and the role.
		{"aws_iam_policy.read", []string{"aws_iam_role.worker", "aws_iam_role_policy_attachment.read", "aws_lambda_function.worker"}},
		// A rule changes its own group, not the group it lets in, nor its sibling rules.
		{"aws_security_group_rule.db_from_app", []string{"aws_db_instance.main", "aws_security_group.db"}},
		// A gateway carries the traffic of the subnets routed to it.
		{"aws_nat_gateway.a", []string{"aws_lambda_function.worker", "aws_route.out", "aws_route_table.a", "aws_route_table_association.a", "aws_subnet.a"}},
		// A bucket policy that names the role does not make the bucket depend on it.
		{"aws_iam_role.worker", []string{"aws_lambda_function.worker", "aws_s3_bucket_policy.data"}},
		// A flow log only watches.
		{"aws_flow_log.main", nil},
	} {
		t.Run(tc.change, func(t *testing.T) {
			report := whatIf(t, build(t, app), tc.change)
			expect(t, report, tc.want...)
			if report.Changed[0].Reaches != len(tc.want) {
				t.Errorf("reaches %d, want %d", report.Changed[0].Reaches, len(tc.want))
			}
		})
	}
}

func TestVPCReachesWhatIsNestedInIt(t *testing.T) {
	got := affected(whatIf(t, build(t, app), "aws_vpc.main"))
	for _, id := range []string{"aws_subnet.a", "aws_security_group.db", "aws_db_instance.main", "aws_lambda_function.worker"} {
		if !slices.Contains(got, id) {
			t.Errorf("%s is missing from %v", id, got)
		}
	}
}

func TestPathExplainsTheReach(t *testing.T) {
	report := whatIf(t, build(t, app), "aws_iam_policy.read")
	last := report.Affected[len(report.Affected)-1]
	want := []string{"aws_iam_policy.read", "aws_iam_role_policy_attachment.read", "aws_iam_role.worker", "aws_lambda_function.worker"}
	if !slices.Equal(last.Path, want) || last.Distance != 3 {
		t.Errorf("path %v, distance %d", last.Path, last.Distance)
	}
}

func TestTagsOnlyReachNothing(t *testing.T) {
	report := fromPlan(t, build(t, app), `
 {"address":"aws_vpc.main","type":"aws_vpc","change":{"actions":["update"],"before":{"cidr_block":"10.0.0.0/8","tags":{"a":"1"},"tags_all":{"a":"1"}},"after":{"cidr_block":"10.0.0.0/8","tags":{"a":"2"}},"after_unknown":{"tags_all":true,"ipam":{}}}}`)
	if report.Changed[0].Effect != Labels || len(report.Affected) != 0 {
		t.Errorf("tags-only update: %+v", report)
	}
}

// An update with nothing to show for it, such as one that only changes what is
// marked sensitive, must not pass for a tags-only one.
func TestUnexplainedUpdateCounts(t *testing.T) {
	for name, change := range map[string]string{
		"nothing differs": `"before":{"tags":{}},"after":{"tags":{}}`,
		"no values":       `"before":null,"after":null`,
		"unknown setting": `"before":{"tags":{},"cidr_block":"a"},"after":{"tags":{"a":"b"}},"after_unknown":{"cidr_block":true}`,
		"nested unknown":  `"before":{"tags":{},"x":[{"y":"a"}]},"after":{"tags":{"a":"b"},"x":[{}]},"after_unknown":{"x":[{"y":true}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			report := fromPlan(t, build(t, app), `{"address":"aws_vpc.main","type":"aws_vpc","change":{"actions":["update"],`+change+`}}`)
			if report.Changed[0].Effect != Behaviour || len(report.Affected) == 0 {
				t.Errorf("effect %s, %d affected", report.Changed[0].Effect, len(report.Affected))
			}
		})
	}
}

func TestInstancesShareAnEntry(t *testing.T) {
	g := build(t, app)
	report := fromPlan(t, g, `
 {"address":"aws_subnet.a[\"x\"]","type":"aws_subnet","change":{"actions":["update"],"before":{"tags":{}},"after":{"tags":{"a":"b"}}}},
 {"address":"aws_subnet.a[\"y\"]","type":"aws_subnet","change":{"actions":["delete","create"]}},
 {"address":"aws_subnet.a[\"z\"]","type":"aws_subnet","change":{"actions":["no-op"]}},
 {"address":"data.aws_ami.x","type":"aws_ami","change":{"actions":["read"]}}`)
	c := report.Changed[0]
	if len(report.Changed) != 1 || c.Instances != 2 || c.Action != "replace" || c.Effect != Behaviour {
		t.Errorf("changed %+v", report.Changed)
	}
	if report.Summary.Changes["update"] != 1 || report.Summary.Changes["replace"] != 1 {
		t.Errorf("summary %v", report.Summary.Changes)
	}
}

func TestAffectedSaysWhatElseIsInThePlan(t *testing.T) {
	report := fromPlan(t, build(t, app+`resource "aws_db_instance" "new" { vpc_security_group_ids = [aws_security_group.db.id] }`), `
 {"address":"aws_security_group.db","type":"aws_security_group","change":{"actions":["delete","create"],"replace_paths":[["name"]],"before":{"name":"a","id":"1"},"after":{"name":"b"},"after_unknown":{"id":true}}},
 {"address":"aws_db_instance.new","type":"aws_db_instance","change":{"actions":["create"]}},
 {"address":"aws_db_instance.main","type":"aws_db_instance","change":{"actions":["update"],"before":{"x":1},"after":{"x":2}}}`)
	// Creating something that uses a changed resource puts nothing at risk.
	expect(t, report, "aws_db_instance.main")
	if !report.Affected[0].Changing || report.Summary.Unplanned != 0 {
		t.Errorf("report %+v", report)
	}
	for _, c := range report.Changed {
		if c.Action == "replace" && !slices.Equal(c.Attributes, []string{"name"}) {
			t.Errorf("replacement is forced by name, not %v", c.Attributes)
		}
	}
}

func TestRemovedResourceNeedsTheEarlierFiles(t *testing.T) {
	const after = `resource "aws_lambda_function" "worker" {}`
	const before = after + "\n" + `resource "aws_sqs_queue" "jobs" {}
resource "aws_lambda_event_source_mapping" "jobs" {
  function_name    = aws_lambda_function.worker.arn
  event_source_arn = aws_sqs_queue.jobs.arn
}`
	const removal = `
 {"address":"aws_sqs_queue.jobs","type":"aws_sqs_queue","change":{"actions":["delete"]}},
 {"address":"aws_lambda_event_source_mapping.jobs","type":"aws_lambda_event_source_mapping","change":{"actions":["delete"]}}`
	alone := fromPlan(t, build(t, after), removal)
	if alone.Complete || len(alone.Gaps) != 2 || alone.Changed[0].Found {
		t.Errorf("a removal that cannot be traced must be a gap: %+v", alone)
	}
	g := build(t, after)
	Merge(g, build(t, before))
	report := fromPlan(t, g, removal)
	if !report.Complete || report.Affected[0].Worst != "delete" {
		t.Errorf("report %+v", report)
	}
	expect(t, report, "aws_lambda_function.worker")
}

func TestForgottenResourceDisturbsNothing(t *testing.T) {
	report := fromPlan(t, build(t, app), `{"address":"aws_vpc.main","type":"aws_vpc","change":{"actions":["forget"]}}`)
	if report.Changed[0].Effect != StateOnly || len(report.Affected) != 0 {
		t.Errorf("report %+v", report)
	}
}

func TestCollapsedModuleIsAGap(t *testing.T) {
	g := build(t, `
module "vpc" { source = "terraform-aws-modules/vpc/aws" }
resource "aws_instance" "web" { subnet_id = module.vpc.private_subnets[0] }`)
	report := fromPlan(t, g, `{"address":"module.vpc.aws_subnet.private[0]","type":"aws_subnet","change":{"actions":["delete","create"]}}`)
	expect(t, report, "aws_instance.web")
	if report.Complete || report.Changed[0].DrawnAs != "module.vpc" {
		t.Errorf("report %+v", report)
	}
}

func TestSwitchedOffResourcesAreNotAffected(t *testing.T) {
	const files = `
resource "aws_kms_key" "main" {}
resource "aws_sqs_queue" "off" {
  count             = 0
  kms_master_key_id = aws_kms_key.main.arn
}`
	expect(t, whatIf(t, build(t, files), "aws_kms_key.main"))
	// A plan that lists it shows that it exists after all.
	report := fromPlan(t, build(t, files), `
 {"address":"aws_kms_key.main","type":"aws_kms_key","change":{"actions":["delete"]}},
 {"address":"aws_sqs_queue.off[0]","type":"aws_sqs_queue","change":{"actions":["no-op"]}}`)
	expect(t, report, "aws_sqs_queue.off")
}

func TestReferencesInACircleEnd(t *testing.T) {
	report := whatIf(t, build(t, `
resource "aws_security_group" "a" {
  ingress { security_groups = [aws_security_group.b.id] }
}
resource "aws_security_group" "b" {
  ingress { security_groups = [aws_security_group.a.id] }
}`), "aws_security_group.a")
	expect(t, report, "aws_security_group.b")
}

func TestUnknownAddressIsAnError(t *testing.T) {
	for _, address := range []string{"aws_vpc.nope", "region:eu-west-2", "aws_vpc.main["} {
		if _, err := WhatIf(build(t, app), []string{address}); err == nil {
			t.Errorf("%s was accepted", address)
		}
	}
}

func TestUnfinishedPlans(t *testing.T) {
	if _, err := plan.ReadDetails(strings.NewReader(`{"errored":true,"resource_changes":[]}`)); err == nil {
		t.Error("an errored plan was accepted")
	}
	details, err := plan.ReadDetails(strings.NewReader(`{"complete":false,"resource_changes":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if report, err := FromPlan(build(t, app), details); err != nil || report.Complete {
		t.Errorf("a partial plan passed for a complete one: %+v %v", report, err)
	}
}
