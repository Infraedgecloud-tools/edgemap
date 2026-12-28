package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Infraedgecloud-tools/edgemap/internal/impact"
)

const (
	impactAfter  = "../../testdata/impact/after"
	impactBefore = "../../testdata/impact/before"
	impactPlan   = "../../testdata/plans/impact-overlay.json"
)

func TestImpactJSON(t *testing.T) {
	stdout, stderr, err := executeRender("impact", impactAfter, "--base", impactBefore, "--plan", impactPlan, "--format", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var report impact.Report
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != "1.0" || report.Tool != "edgemap" || report.ToolVersion == "" || report.Basis != "plan" || !report.Complete {
		t.Errorf("header %+v", report)
	}
	got := map[string]string{}
	for _, a := range report.Affected {
		got[a.Address] = a.Worst
	}
	for address, worst := range map[string]string{
		"aws_lambda_function.worker":  "delete", // its queue goes
		"aws_iam_role.worker":         "update", // its policy changes
		"aws_db_instance.orders":      "replace",
		"aws_security_group.database": "replace",
	} {
		if got[address] != worst {
			t.Errorf("%s: worst cause %q, want %q", address, got[address], worst)
		}
	}
	if strings.Contains(stdout+stderr, "FAKE_VALUE") {
		t.Error("a plan value escaped into the output")
	}
}

// Readers in other languages should never meet null where a list belongs.
func TestImpactJSONHasNoNulls(t *testing.T) {
	stdout, _, err := executeRender("impact", impactAfter, "--change", "aws_lambda_function.worker", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout, "null") {
		t.Errorf("null in %s", stdout)
	}
}

func TestImpactTextSaysWhatItCannotTell(t *testing.T) {
	stdout, _, err := executeRender("impact", impactAfter, "--plan", impactPlan)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Tags only: 1 resource.", "Not certain", "aws_sqs_queue.jobs is not in the configuration", "via aws_iam_policy.read > aws_iam_role_policy_attachment.read"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("%q is missing from:\n%s", want, stdout)
		}
	}
}

func TestImpactDrawsOnlyTheReach(t *testing.T) {
	output := filepath.Join(t.TempDir(), "impact.svg")
	if _, stderr, err := executeRender("impact", impactAfter, "--change", "aws_vpc_security_group_ingress_rule.database", "--svg", output); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	assertSVGFile(t, output)
	data, err := os.ReadFile(output) // #nosec G304 -- test-generated output in t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	svg := string(data)
	for text, want := range map[string]bool{"orders": true, "VPC · app": true, "invoices": false, "aws_lambda_function": false, "private subnets": false} {
		if strings.Contains(svg, text) != want {
			t.Errorf("%q drawn: %v, want %v", text, !want, want)
		}
	}
}

func TestImpactArguments(t *testing.T) {
	for name, args := range map[string][]string{
		"no change":     {"impact", impactAfter},
		"two bases":     {"impact", impactAfter, "--plan", impactPlan, "--change", "aws_vpc.app"},
		"format":        {"impact", impactAfter, "--change", "aws_vpc.app", "--format", "yaml"},
		"svg extension": {"impact", impactAfter, "--change", "aws_vpc.app", "--svg", "x.png"},
		"missing base":  {"impact", impactAfter, "--plan", impactPlan, "--base", "no-such-directory"},
	} {
		if _, _, err := executeRender(args...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
