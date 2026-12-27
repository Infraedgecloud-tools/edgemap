package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

func expression(t *testing.T, text string) hcl.Expression {
	t.Helper()
	expr, diags := hclsyntax.ParseExpression([]byte(text), "test.tf", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("%s: %v", text, diags)
	}
	return expr
}

func module(t *testing.T, variables, locals map[string]string, inputs map[string]cty.Value) *Module {
	t.Helper()
	vars, exprs := map[string]Variable{}, map[string]hcl.Expression{}
	for name, text := range variables {
		kind, value, found := strings.Cut(text, ":=")
		v := Variable{Type: expression(t, kind)}
		if found {
			v.Default = expression(t, value)
		}
		vars[name] = v
	}
	for name, text := range locals {
		exprs[name] = expression(t, text)
	}
	return NewModule(vars, exprs, inputs)
}

func TestCounts(t *testing.T) {
	m := module(t, map[string]string{
		"on": "bool:=true", "off": "bool:=false", "unset": "bool", "subnets": "list(string):=[]",
		"settings": "object({ enabled = optional(bool, true), size = number }):={ size = 2 }",
		"given":    "list(string):=[]",
	}, map[string]string{
		"azs":   `slice(data.aws_availability_zones.available.names, 0, 3)`,
		"cidrs": `[for k, v in local.azs : cidrsubnet("10.0.0.0/16", 8, k)]`,
		"cycle": `local.cycle`, "many": `max(length(var.subnets), length(var.given))`,
	}, map[string]cty.Value{"given": cty.ListVal([]cty.Value{cty.StringVal("a"), cty.UnknownVal(cty.String)})})
	for _, tc := range []struct {
		text  string
		want  int
		known bool
	}{
		{`2`, 2, true},
		{`"2"`, 2, true},
		{`var.on ? 1 : 0`, 1, true},
		{`var.off ? 1 : 0`, 0, true},
		{`var.unset ? 1 : 0`, 0, false},
		{`var.off && var.unset ? 1 : 0`, 0, true},
		{`var.on && length(var.subnets) > 0 ? 1 : 0`, 0, true},
		{`var.settings.enabled ? var.settings.size : 0`, 2, true},
		{`length(local.cidrs)`, 3, true},
		{`local.many`, 2, true},
		{`local.cycle`, 0, false},
		{`length(aws_subnet.a)`, 0, false},
		{`module.other.count`, 0, false},
		{`var.undeclared`, 0, false},
		{`local.undeclared`, 0, false},
		{`try(var.settings.missing, 4)`, 4, true},
		{`lookup({ a = 1 }, "b", 5)`, 5, true},
		{`alltrue([var.on, var.off]) ? 1 : 0`, 0, true},
		{`startswith("prod-a", "prod") ? 1 : 0`, 1, true},
		{`file("/etc/passwd") == "" ? 1 : 0`, 0, false},
		{`-1`, 0, false},
		{`1.5`, 0, false},
		{`null`, 0, false},
	} {
		got, known := Count(m.Value(expression(t, tc.text)))
		if got != tc.want || known != tc.known {
			t.Errorf("%s = %d, %t; want %d, %t", tc.text, got, known, tc.want, tc.known)
		}
	}
}

func TestForEach(t *testing.T) {
	m := module(t, map[string]string{"off": "bool:=false", "names": "set(string)"}, nil, nil)
	for _, tc := range []struct {
		text  string
		want  int
		known bool
	}{
		{`{ a = aws_x.y.id, b = 1 }`, 2, true},
		{`toset(["a", "b", "a"])`, 2, true},
		{`toset(["a", aws_x.y.id])`, 0, false},
		{`{ for k, v in { a = 1, b = 2 } : k => v if var.off }`, 0, true},
		{`var.names`, 0, false},
		{`{}`, 0, true},
	} {
		got, known := ForEach(m.Value(expression(t, tc.text)))
		if got != tc.want || known != tc.known {
			t.Errorf("%s = %d, %t; want %d, %t", tc.text, got, known, tc.want, tc.known)
		}
	}
}

func TestNullInputs(t *testing.T) {
	inputs := map[string]cty.Value{"a": cty.NullVal(cty.DynamicPseudoType), "b": cty.NullVal(cty.DynamicPseudoType)}
	m := NewModule(map[string]Variable{
		"a": {Default: expression(t, `3`)},
		"b": {Default: expression(t, `3`), Nullable: expression(t, `false`)},
	}, nil, inputs)
	if _, known := Count(m.Value(expression(t, `var.a`))); known {
		t.Error("a null input fell back to the default of a nullable variable")
	}
	if n, _ := Count(m.Value(expression(t, `var.b`))); n != 3 {
		t.Error("a null input did not fall back to the default of a non-nullable variable")
	}
}

// Hostile configurations must end as unknown values, quickly.
func TestHostileExpressionsStayBounded(t *testing.T) {
	locals := map[string]string{"s0": `"` + strings.Repeat("x", 1000) + `"`, "l": "range(1000)"}
	for i := 1; i < 60; i++ {
		previous := "local.s" + string(rune('0'+(i-1)/10)) + string(rune('0'+(i-1)%10))
		if i == 1 {
			previous = "local.s0"
		}
		locals["s"+string(rune('0'+i/10))+string(rune('0'+i%10))] = `"${` + previous + `}${` + previous + `}"`
	}
	m := module(t, nil, locals, nil)
	start := time.Now()
	for _, text := range []string{
		`length(local.s59)`,
		`length([for a in local.l : [for b in local.l : [for c in local.l : [for d in local.l : d]]]])`,
		`length(format("%999999999d", 1))`,
		`length(format("%*d", 999999999, 1))`,
	} {
		if value := m.Value(expression(t, text)); value.IsKnown() {
			t.Errorf("%s was worked out: %#v", text, value)
		}
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %s", elapsed)
	}
}

func TestVarFiles(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"terraform.tfvars": "a = 1\nb = 1\nc = 1\nd = 1", "x.auto.tfvars": "b = 2\nc = 2\nd = 2",
		"y.auto.tfvars.json": `{"c": 3, "d": 3}`, "ignored.tfvars": "a = 9", "extra.vars": "d = 4",
		"broken.auto.tfvars": `password = "DO_NOT_LEAK`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	values, warnings, err := VarFiles(dir, []string{filepath.Join(dir, "extra.vars")})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"a": 1, "b": 2, "c": 3, "d": 4} {
		if got, _ := Count(values[name]); got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
	if len(warnings) != 1 || strings.Contains(warnings[0], "DO_NOT_LEAK") {
		t.Errorf("warnings = %q", warnings)
	}
	if _, _, err := VarFiles(dir, []string{filepath.Join(dir, "missing.tfvars")}); err == nil {
		t.Error("a missing --var-file was accepted")
	}
}
