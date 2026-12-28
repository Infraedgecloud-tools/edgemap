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

// Each case is a dependant that an earlier version missed while calling the
// report complete.
func TestNothingIsMissed(t *testing.T) {
	const replaced = `{"address":"aws_security_group.s","type":"aws_security_group","change":{"actions":["delete","create"]}}`
	const user = `
resource "aws_security_group" "s" {}
resource "aws_instance" "i" { vpc_security_group_ids = [aws_security_group.s.id] }`
	for _, tc := range []struct {
		name  string
		files map[string]string
		// plan is used when set, otherwise change.
		plan, change string
		want         []string
	}{
		{"a module called data", map[string]string{
			"main.tf":      `module "data" { source = "./data" }` + "\n" + `resource "aws_instance" "i" { vpc_security_group_ids = [module.data.sg] }`,
			"data/main.tf": `resource "aws_security_group" "s" {}` + "\n" + `output "sg" { value = aws_security_group.s.id }`,
		}, strings.Replace(replaced, "aws_security_group.s", "module.data.aws_security_group.s", 1), "", []string{"aws_instance.i"}},
		{"another instance is added", map[string]string{"main.tf": user}, replaced + `,
 {"address":"aws_instance.i[0]","type":"aws_instance","change":{"actions":["no-op"]}},
 {"address":"aws_instance.i[1]","type":"aws_instance","change":{"actions":["create"]}}`, "", []string{"aws_instance.i"}},
		{"a leftover object is removed", map[string]string{"main.tf": user}, replaced + `,
 {"address":"aws_instance.i","type":"aws_instance","change":{"actions":["no-op"]}},
 {"address":"aws_instance.i","deposed":"00000000","type":"aws_instance","change":{"actions":["delete"]}}`, "", []string{"aws_instance.i"}},
		{"what refers to a part", map[string]string{"main.tf": `
resource "aws_lb" "l" {}
resource "aws_lb_listener" "l" { load_balancer_arn = aws_lb.l.arn }
resource "aws_ecs_service" "e" { depends_on = [aws_lb_listener.l] }`}, "", "aws_lb.l", []string{"aws_ecs_service.e"}},
		{"each.value of a module", map[string]string{
			"main.tf": `resource "aws_security_group" "s" {}
locals { apps = { web = { sg = aws_security_group.s.id } } }
module "app" {
  source   = "./app"
  for_each = local.apps
  sg       = each.value.sg
}`,
			"app/main.tf": `variable "sg" {}` + "\n" + `resource "aws_instance" "i" { vpc_security_group_ids = [var.sg] }`,
		}, replaced, "", []string{"module.app.aws_instance.i"}},
		{"a policy written as a data source", map[string]string{"main.tf": `
resource "aws_iam_role" "r" {}
data "aws_iam_policy_document" "d" {
  statement { resources = [aws_iam_role.r.arn] }
}
resource "aws_s3_bucket" "b" {}
resource "aws_s3_bucket_policy" "p" {
  bucket = aws_s3_bucket.b.id
  policy = data.aws_iam_policy_document.d.json
}`}, "", "aws_iam_role.r", []string{"aws_s3_bucket_policy.p"}},
		{"a detail of a detail", map[string]string{"main.tf": `
resource "aws_vpc" "v" {}
resource "aws_subnet" "s" { vpc_id = aws_vpc.v.id }
resource "aws_network_acl" "n" { subnet_ids = [aws_subnet.s.id] }
resource "aws_network_acl_rule" "r" { network_acl_id = aws_network_acl.n.id }`}, "", "aws_network_acl_rule.r", []string{"aws_network_acl.n", "aws_subnet.s"}},
		{"an override file", map[string]string{"main.tf": user, "main_override.tf": `resource "aws_instance" "i" { instance_type = "t3.micro" }`}, replaced, "", []string{"aws_instance.i"}},
		{"an OpenTofu file", map[string]string{
			"main.tf":  `resource "aws_security_group" "s" {}`,
			"app.tf":   `resource "aws_instance" "old" { vpc_security_group_ids = [aws_security_group.s.id] }`,
			"app.tofu": `resource "aws_instance" "i" { vpc_security_group_ids = [aws_security_group.s.id] }`,
		}, replaced, "", []string{"aws_instance.i"}},
		{
			"network tags on Google Cloud",
			map[string]string{"main.tf": `
resource "google_compute_instance" "c" {}
resource "google_compute_instance_group" "g" { instances = [google_compute_instance.c.id] }`},
			`{"address":"google_compute_instance.c","type":"google_compute_instance","change":{"actions":["update"],"before":{"tags":["a"]},"after":{"tags":["b"]}}}`, "",
			[]string{"google_compute_instance_group.g"},
		},
		{"a data source the plan reads", map[string]string{"main.tf": `
variable "on" { default = false }
resource "aws_security_group" "s" {}
data "aws_security_group" "d" {
  count = var.on ? 1 : 0
  id    = aws_security_group.s.id
}
resource "aws_instance" "i" { vpc_security_group_ids = data.aws_security_group.d[*].id }`}, replaced, "", []string{"aws_instance.i"}},
		{"a provider set up from a cluster", map[string]string{"main.tf": `
resource "aws_eks_cluster" "k" {}
provider "kubernetes" { host = aws_eks_cluster.k.endpoint }
module "app" { source = "./app" }`, "app/main.tf": `resource "kubernetes_deployment" "d" {}`}, "", "aws_eks_cluster.k", []string{"module.app.kubernetes_deployment.d"}},
		{"an attachment type nobody listed", map[string]string{"main.tf": `
resource "aws_example" "e" {}
resource "aws_example_attachment" "a" {
  example = aws_example.e.id
}
resource "aws_instance" "i" { user_data = aws_example.e.id }`}, "", "aws_example_attachment.a", []string{"aws_example.e", "aws_instance.i"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range tc.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			g, err := graph.BuildWith(context.Background(), parse.Terraform{}, dir, graph.Options{KeepDisabled: true})
			if err != nil {
				t.Fatal(err)
			}
			var report *Report
			if tc.plan != "" {
				report = fromPlan(t, g, tc.plan)
			} else {
				report = whatIf(t, g, tc.change)
			}
			if !report.Complete {
				t.Errorf("gaps %v", report.Gaps)
			}
			expect(t, report, tc.want...)
		})
	}
}

func TestMovedResourceKeepsItsDependants(t *testing.T) {
	g := build(t, `resource "aws_kms_key" "new" {}
resource "aws_sqs_queue" "q" {}`)
	Merge(g, build(t, `resource "aws_kms_key" "old" {}
resource "aws_sqs_queue" "q" { kms_master_key_id = aws_kms_key.old.arn }`))
	report := fromPlan(t, g, `{"address":"aws_kms_key.new","previous_address":"aws_kms_key.old","type":"aws_kms_key","change":{"actions":["update"],"before":{"policy":"a"},"after":{"policy":"b"}}}`)
	expect(t, report, "aws_sqs_queue.q")
}

func TestSwitchedOffUserIsAGap(t *testing.T) {
	report := whatIf(t, build(t, `
variable "on" { default = false }
resource "aws_kms_key" "k" {}
resource "aws_sqs_queue" "q" {
  count             = var.on ? 1 : 0
  kms_master_key_id = aws_kms_key.k.arn
}`), "aws_kms_key.k")
	if report.Complete || !strings.Contains(report.Gaps[0], "aws_sqs_queue.q") {
		t.Errorf("gaps %v", report.Gaps)
	}
}

func TestStateIsNotAPlan(t *testing.T) {
	for _, input := range []string{`null`, `{"format_version":"1.0","values":{"root_module":{}}}`} {
		if _, err := plan.ReadDetails(strings.NewReader(input)); err == nil {
			t.Errorf("%s was read as a plan", input)
		}
	}
	// A root module without resources has a plan that lists none.
	if _, err := plan.ReadDetails(strings.NewReader(`{"planned_values":{"root_module":{}}}`)); err != nil {
		t.Error(err)
	}
}

func TestPartsAreNotAffectedByTheWhole(t *testing.T) {
	report := whatIf(t, build(t, app), "aws_security_group.db")
	if slices.Contains(affected(report), "aws_security_group_rule.db_out") {
		t.Errorf("affected %v", affected(report))
	}
}
