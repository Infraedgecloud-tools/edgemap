package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/source"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/zclconf/go-cty/cty"
)

// VarFiles reads the variable files Terraform would load for a root module:
// terraform.tfvars, terraform.tfvars.json, *.auto.tfvars and *.auto.tfvars.json,
// then the extra files in order. Later files win. Values stay in memory; errors
// name the file and never its content.
func VarFiles(dir string, extra []string) (map[string]cty.Value, []string, error) {
	values := map[string]cty.Value{}
	var warnings []string
	for _, path := range automatic(dir) {
		if err := readVarFile(path, values); err != nil {
			warnings = append(warnings, filepath.Base(path)+": "+err.Error())
		}
	}
	for _, path := range extra {
		if err := readVarFile(path, values); err != nil {
			return nil, nil, fmt.Errorf("variable file %s: %w", path, err)
		}
	}
	return values, warnings, nil
}

func automatic(dir string) []string {
	var paths []string
	for _, name := range []string{"terraform.tfvars", "terraform.tfvars.json"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	entries, err := os.ReadDir(dir) // sorted by name, which is the order Terraform uses
	if err != nil {
		return paths
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && slices.ContainsFunc([]string{".auto.tfvars", ".auto.tfvars.json"}, func(s string) bool { return strings.HasSuffix(name, s) }) {
			paths = append(paths, filepath.Join(dir, name))
		}
	}
	return paths
}

func readVarFile(path string, values map[string]cty.Value) error {
	data, err := source.ReadRegularFile(path)
	if err != nil {
		return err
	}
	var file *hcl.File
	var diags hcl.Diagnostics
	if strings.HasSuffix(path, ".json") {
		file, diags = hclparse.NewParser().ParseJSON(data, path)
	} else {
		file, diags = hclparse.NewParser().ParseHCL(data, path)
	}
	if diags.HasErrors() || file == nil {
		return fmt.Errorf("cannot be parsed")
	}
	attrs, _ := file.Body.JustAttributes()
	for name, attr := range attrs {
		if value, diags := attr.Expr.Value(nil); !diags.HasErrors() {
			values[name] = bounded(value)
		}
	}
	return nil
}
