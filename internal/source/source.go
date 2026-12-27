// Package source defines the adapter boundary for infrastructure inputs.
package source

import (
	"context"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
)

// Attribute retains literal values and references as written. internal/eval works
// out the rest from Expr.
type Attribute struct {
	Value      any
	Literal    bool
	Raw        string
	References []string
	Bindings   map[string]string
	// Expr is the parsed expression, for working out values the files settle.
	Expr hcl.Expression
}

// Block is an infrastructure declaration. Attributes include nested block paths.
type Block struct {
	Kind       string
	Labels     []string
	Attributes map[string]Attribute
	File       string
}

// Result contains declarations and recoverable diagnostics.
type Result struct {
	Blocks   []Block
	Warnings []string
}

// Source reads one configuration directory without credentials or execution.
type Source interface {
	Load(context.Context, string) (Result, error)
}

// References lists what an expression refers to, as dotted names without index
// keys, sorted. Repeated references are kept.
func References(expr hcl.Expression) []string {
	var references []string
	for _, traversal := range expr.Variables() {
		var parts []string
		for _, step := range traversal {
			switch step := step.(type) {
			case hcl.TraverseRoot:
				parts = append(parts, step.Name)
			case hcl.TraverseAttr:
				parts = append(parts, step.Name)
			}
		}
		if len(parts) > 0 {
			references = append(references, strings.Join(parts, "."))
		}
	}
	sort.Strings(references)
	return references
}
