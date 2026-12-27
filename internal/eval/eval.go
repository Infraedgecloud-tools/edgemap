// Package eval works out Terraform expressions as far as the files allow.
//
// Anything it cannot know (a resource attribute, a data source, a variable with
// no value, a function that reads the disk or the clock) is unknown rather than
// guessed, and unknowns propagate. Nothing here performs I/O.
package eval

import (
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/typeexpr"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
)

// Limits keep hostile expressions from consuming memory or time. Exceeding one
// makes the value unknown.
const (
	maxElements   = 1024
	maxBytes      = 64 << 10
	maxTraversals = 2000
	maxLoopDepth  = 2
)

// Module evaluates expressions in one module instance.
type Module struct {
	vars   map[string]cty.Value
	locals map[string]*local
}

type local struct {
	expr    hcl.Expression
	value   cty.Value
	started bool
}

// Variable is a declared input variable.
type Variable struct {
	Type, Default, Nullable hcl.Expression
}

// NewModule prepares a module. Inputs are the values the caller sets.
func NewModule(variables map[string]Variable, locals map[string]hcl.Expression, inputs map[string]cty.Value) *Module {
	m := &Module{vars: map[string]cty.Value{}, locals: map[string]*local{}}
	for name, variable := range variables {
		m.vars[name] = variable.value(inputs[name])
	}
	for name, expr := range locals {
		m.locals[name] = &local{expr: expr}
	}
	return m
}

func (v Variable) value(input cty.Value) (result cty.Value) {
	defer func() {
		if recover() != nil {
			result = cty.DynamicVal
		}
	}()
	static := func(expr hcl.Expression) cty.Value {
		if expr == nil {
			return cty.NilVal
		}
		value, diags := expr.Value(nil)
		if diags.HasErrors() {
			return cty.DynamicVal
		}
		return value
	}
	value := input
	if value == cty.NilVal {
		value = static(v.Default)
	} else if value.IsKnown() && value.IsNull() {
		// A null input falls back to the default only for non-nullable variables.
		if nullable := static(v.Nullable); nullable != cty.NilVal && nullable.IsKnown() && nullable.RawEquals(cty.False) {
			value = static(v.Default)
		}
	}
	if value == cty.NilVal {
		value = cty.DynamicVal
	}
	if v.Type == nil {
		return bounded(value)
	}
	kind, defaults, diags := typeexpr.TypeConstraintWithDefaults(v.Type)
	if diags.HasErrors() {
		return bounded(value)
	}
	if defaults != nil && !value.IsNull() {
		value = defaults.Apply(value)
	}
	converted, err := convert.Convert(value, kind)
	if err != nil {
		return cty.DynamicVal
	}
	return bounded(converted)
}

// Value evaluates an expression, returning an unknown value when it depends on
// anything the files do not settle.
func (m *Module) Value(expr hcl.Expression) (result cty.Value) {
	if expr == nil {
		return cty.DynamicVal
	}
	defer func() {
		if recover() != nil {
			result = cty.DynamicVal
		}
	}()
	traversals := expr.Variables()
	if len(traversals) > maxTraversals || loopDepth(expr) > maxLoopDepth {
		return cty.DynamicVal
	}
	vars, locals := map[string]cty.Value{}, map[string]cty.Value{}
	context := &hcl.EvalContext{Functions: functions, Variables: map[string]cty.Value{}}
	for _, traversal := range traversals {
		root := traversal.RootName()
		name := ""
		if len(traversal) > 1 {
			if attr, ok := traversal[1].(hcl.TraverseAttr); ok {
				name = attr.Name
			}
		}
		switch {
		case root == "var" && name != "":
			value, declared := m.vars[name]
			if !declared {
				value = cty.DynamicVal
			}
			vars[name] = value
		case root == "local" && name != "":
			locals[name] = m.local(name)
		default:
			context.Variables[root] = cty.DynamicVal
		}
	}
	if len(vars) > 0 && context.Variables["var"] == cty.NilVal {
		context.Variables["var"] = cty.ObjectVal(vars)
	}
	if len(locals) > 0 && context.Variables["local"] == cty.NilVal {
		context.Variables["local"] = cty.ObjectVal(locals)
	}
	value, diags := expr.Value(context)
	if diags.HasErrors() {
		return cty.DynamicVal
	}
	return bounded(value)
}

func (m *Module) local(name string) cty.Value {
	l := m.locals[name]
	if l == nil {
		return cty.DynamicVal
	}
	if !l.started {
		// Set first, so that a cycle reads as unknown instead of recursing.
		l.started, l.value = true, cty.DynamicVal
		l.value = m.Value(l.expr)
	}
	return l.value
}

// Count returns how many instances a count expression makes.
func Count(value cty.Value) (int, bool) {
	value, _ = value.UnmarkDeep()
	if !value.IsKnown() || value.IsNull() {
		return 0, false
	}
	number, err := convert.Convert(value, cty.Number)
	if err != nil || number.IsNull() {
		return 0, false
	}
	n, accuracy := number.AsBigFloat().Int64()
	if accuracy != 0 || n < 0 || n > 1<<31-1 {
		return 0, false
	}
	return int(n), true
}

// ForEach returns how many instances a for_each expression makes. The keys must
// be settled; the values need not be.
func ForEach(value cty.Value) (int, bool) {
	value, _ = value.UnmarkDeep()
	if !value.IsKnown() || value.IsNull() || !value.CanIterateElements() {
		return 0, false
	}
	// A set holding unknown elements may still collapse them into one another.
	if value.Type().IsSetType() && !value.IsWhollyKnown() {
		return 0, false
	}
	return value.LengthInt(), true
}

func loopDepth(expr hcl.Expression) int {
	node, ok := expr.(hclsyntax.Node)
	if !ok {
		return 0
	}
	walker := &loops{}
	_ = hclsyntax.Walk(node, walker)
	return walker.deepest
}

type loops struct{ depth, deepest int }

func isLoop(node hclsyntax.Node) bool {
	switch node.(type) {
	case *hclsyntax.ForExpr, *hclsyntax.SplatExpr:
		return true
	}
	return false
}

func (l *loops) Enter(node hclsyntax.Node) hcl.Diagnostics {
	if isLoop(node) {
		l.depth++
		l.deepest = max(l.deepest, l.depth)
	}
	return nil
}

func (l *loops) Exit(node hclsyntax.Node) hcl.Diagnostics {
	if isLoop(node) {
		l.depth--
	}
	return nil
}

// bounded replaces oversized values with unknown, so that repeated doubling
// through locals or module inputs cannot grow without limit.
func bounded(value cty.Value) cty.Value {
	elements, bytes := 0, 0
	var measure func(cty.Value) bool
	measure = func(v cty.Value) bool {
		v, _ = v.Unmark()
		if elements++; elements > maxElements {
			return false
		}
		if !v.IsKnown() || v.IsNull() {
			return true
		}
		if v.Type() == cty.String {
			bytes += len(v.AsString())
			return bytes <= maxBytes
		}
		if v.CanIterateElements() {
			for it := v.ElementIterator(); it.Next(); {
				key, element := it.Element()
				if key.Type() == cty.String && key.IsKnown() {
					bytes += len(key.AsString())
				}
				if !measure(element) {
					return false
				}
			}
		}
		return bytes <= maxBytes
	}
	if value == cty.NilVal || !measure(value) {
		return cty.DynamicVal
	}
	return value
}
