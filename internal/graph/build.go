package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/eval"
	"github.com/Infraedgecloud-tools/edgemap/internal/source"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

type builder struct {
	expansions map[string][]string
	moduleDeps map[string][]string
	// providerRefs holds what the provider of each resource is configured from.
	providerRefs map[string][]string
	// eachInputs holds what each.value may stand for in a module input. It is the
	// whole of for_each, too loose to draw, so it only counts when wide is set.
	eachInputs map[string][]string
	wide       bool
	graph      *Graph
	source     source.Source
	outputs    map[string][]string
	inputs     map[string][]string
	modules    map[string]string
	active     map[string]bool
	order      []string
	loads      int
	options    Options
}

// Options adjusts how a configuration is read.
type Options struct {
	// VarFiles are extra variable files, applied after the ones Terraform loads itself.
	VarFiles []string
	// KeepDisabled retains references to switched-off resources, for callers with
	// better evidence, such as a plan, about what exists.
	KeepDisabled bool
}

// scope is what a module inherits from its caller.
type scope struct {
	prefix  string
	regions map[string]string
	// providers holds what each provider configuration refers to.
	providers map[string][]string
	inputs    map[string]cty.Value
	disabled  bool
	depth     int
}

// Static limits keep hostile or generated configuration from exhausting memory or time.
const (
	maxDepth       = 32
	maxNodes       = 10000
	maxModuleLoads = 10000
)

// errLimit marks a configuration that exceeds a static limit. Unlike other module
// errors it aborts the whole build instead of becoming a warning.
var errLimit = errors.New("static analysis limit exceeded")

func Build(ctx context.Context, input source.Source, dir string) (*Graph, error) {
	return BuildWith(ctx, input, dir, Options{})
}

func BuildWith(ctx context.Context, input source.Source, dir string, options Options) (*Graph, error) {
	b := builder{options: options, expansions: map[string][]string{}, moduleDeps: map[string][]string{}, providerRefs: map[string][]string{}, eachInputs: map[string][]string{}, graph: &Graph{Nodes: map[string]*Node{}}, source: input, outputs: map[string][]string{}, inputs: map[string][]string{}, modules: map[string]string{}, active: map[string]bool{}}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// Installed modules are optional; never fetch or initialise them.
	path := filepath.Join(root, ".terraform/modules/modules.json")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		path = ""
	}
	data, err := source.ReadRegularFile(path)
	if err == nil {
		var manifest struct{ Modules []struct{ Key, Dir string } }
		if err = json.Unmarshal(data, &manifest); err != nil {
			b.graph.Warnings = append(b.graph.Warnings, "invalid installed-module manifest")
		} else {
			for _, m := range manifest.Modules {
				if m.Key != "" {
					p := m.Dir
					if !filepath.IsAbs(p) {
						p = filepath.Join(root, p)
					}
					// Not a sandbox (docs/architecture.md), but say so when the
					// manifest sends a module outside the root being rendered.
					if rel, err := filepath.Rel(root, p); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
						b.graph.Warnings = append(b.graph.Warnings, fmt.Sprintf("module %s: installed-module directory is outside the configuration root", m.Key))
					}
					b.modules[m.Key] = p
				}
			}
		}
	} else if path != "" {
		b.graph.Warnings = append(b.graph.Warnings, "cannot read installed-module manifest")
	}
	inputs, warnings, err := eval.VarFiles(root, options.VarFiles)
	if err != nil {
		return nil, err
	}
	b.graph.Warnings = append(b.graph.Warnings, warnings...)
	if err := b.load(ctx, root, scope{regions: map[string]string{"aws": "unknown"}, inputs: inputs}); err != nil {
		return nil, err
	}
	b.containment()
	b.edges()
	b.wiring()
	b.prune()
	sort.Strings(b.graph.Warnings)
	b.graph.Warnings = slices.Compact(b.graph.Warnings)
	return b.graph, nil
}

func (b *builder) load(ctx context.Context, dir string, caller scope) error {
	scope := caller.prefix
	if caller.depth > maxDepth {
		return fmt.Errorf("module nesting exceeds %d levels", maxDepth)
	}
	if b.loads++; b.loads > maxModuleLoads {
		return fmt.Errorf("%w: more than %d module calls expanded", errLimit, maxModuleLoads)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve module directory: %w", err)
	}
	if b.active[real] {
		b.graph.Warnings = append(b.graph.Warnings, scope+": module directory cycle")
		return nil
	}
	b.active[real] = true
	defer delete(b.active, real)
	result, err := b.source.Load(ctx, real)
	if err != nil {
		return err
	}
	for _, warning := range result.Warnings {
		b.graph.Warnings = append(b.graph.Warnings, scope+warning)
	}
	regions := map[string]string{}
	for key, value := range caller.regions {
		regions[key] = value
	}
	providers := map[string][]string{}
	for key, refs := range caller.providers {
		providers[key] = refs
	}
	module := evaluator(result.Blocks, caller.inputs)
	for _, block := range result.Blocks {
		if block.Kind != "provider" {
			continue
		}
		key := block.Labels[0]
		if alias := textAttr(block.Attributes, "alias"); alias != "" {
			key += "." + alias
		}
		providers[key] = nil
		for _, attr := range block.Attributes {
			providers[key] = append(providers[key], scopedRefs(scope, attr.References)...)
		}
	}
	for _, block := range result.Blocks {
		if block.Kind == "provider" && block.Labels[0] == "aws" {
			alias := textAttr(block.Attributes, "alias")
			key := "aws"
			if alias != "" {
				key += "." + alias
			}
			attr := settle(module, "region", block.Attributes["region"])
			region, ok := attr.Value.(string)
			if !ok || !attr.Literal {
				region = "unknown"
				if attr.Raw != "" {
					region = "region: " + bareExpression(attr.Raw)
				}
			}
			regions[key] = region
		}
	}
	for _, block := range result.Blocks {
		for name, attr := range block.Attributes {
			block.Attributes[name] = settle(module, name, attr)
		}
		switch block.Kind {
		case "locals":
			for name, attr := range block.Attributes {
				b.forward(scope+"local."+name, scope, attr, nil)
			}
		case "output":
			b.outputs[scope+"output."+block.Labels[0]] = scopedRefs(scope, block.Attributes["value"].References)
		case "resource", "data":
			id := scope + strings.Join(block.Labels, ".")
			if block.Kind == "data" {
				id = scope + "data." + strings.Join(block.Labels, ".")
			}
			provider := block.Attributes["provider"].Raw
			if refs := block.Attributes["provider"].References; len(refs) == 1 {
				provider = refs[0]
			}
			if provider == "" {
				provider = "aws"
			}
			// Regions only drive AWS grouping; other providers stay plain shapes.
			region := ""
			if strings.HasPrefix(block.Labels[0], "aws_") {
				if region = regions[provider]; region == "" {
					region = "unknown"
					b.graph.Warnings = append(b.graph.Warnings, id+": unresolved provider region")
				}
			}
			// The AWS provider accepts a region on each resource since version 6.
			if own := textAttr(block.Attributes, "region"); own != "" && region != "" {
				region = own
			}
			fan := instances(module, block.Attributes)
			n := &Node{ID: id, Type: block.Labels[0], Label: block.Labels[1], Data: block.Kind == "data", Region: region, Scope: scope, Attributes: block.Attributes}
			b.providerRefs[id] = providers[providerOf(block)]
			n.Badge, n.Disabled = fan.badge, fan.none || caller.disabled
			b.warnMultiplicity(id, fan)
			if previous := b.graph.Nodes[id]; previous != nil {
				b.graph.Warnings = append(b.graph.Warnings, id+": declared more than once; using "+filepath.Base(block.File))
			}
			b.add(n)
		case "module":
			name := block.Labels[0]
			id := scope + "module." + name
			src := textAttr(block.Attributes, "source")
			version := textAttr(block.Attributes, "version")
			fan := instances(module, block.Attributes)
			local := strings.HasPrefix(src, "./") || strings.HasPrefix(src, "../")
			installed := b.modules[manifestKey(id)]
			childProviders := map[string]string{"aws": regions["aws"]}
			for key, provider := range block.Attributes["providers"].Bindings {
				region := regions[provider]
				if region == "" {
					region = "unknown"
				}
				childProviders[key] = region
			}
			childRefs := map[string][]string{}
			for key, refs := range providers {
				if !strings.Contains(key, ".") {
					childRefs[key] = refs
				}
			}
			for key, provider := range block.Attributes["providers"].Bindings {
				childRefs[key] = providers[provider]
			}
			if local || installed != "" {
				child := installed
				if local {
					child = filepath.Join(real, src)
				}
				for input, attr := range block.Attributes {
					b.forward(id+".var."+input, scope, attr, block.Attributes["for_each"].References)
				}
				inputs := map[string]cty.Value{}
				for name, attr := range block.Attributes {
					inputs[name] = module.Value(attr.Expr)
				}
				b.warnMultiplicity(id, fan)
				start := len(b.order)
				if err := b.load(ctx, child, callee(id, childProviders, childRefs, inputs, fan.none || caller.disabled, caller.depth+1)); errors.Is(err, errLimit) {
					return err
				} else if err != nil {
					b.graph.Warnings = append(b.graph.Warnings, id+": "+err.Error())
				}
				for _, childID := range b.order[start:] {
					b.expansions[id] = append(b.expansions[id], childID)
					b.moduleDeps[childID] = append(b.moduleDeps[childID], scopedRefs(scope, block.Attributes["depends_on"].References)...)
					for _, badge := range fan.badge {
						b.graph.Nodes[childID].Badge = append(b.graph.Nodes[childID].Badge, "module "+name+" "+badge)
					}
				}
			} else {
				label := name + "\n" + src
				if version != "" {
					label += " @ " + version
				}
				n := &Node{ID: id, Type: "module", Label: label, Scope: scope, Attributes: block.Attributes, Badge: fan.badge, Disabled: fan.none || caller.disabled}
				b.warnMultiplicity(id, fan)
				if awsModule(src) {
					n.Region = childProviders["aws"]
				}
				if vpcModule(src) {
					n.Type = "aws_vpc_module"
					n.Group = true
				}
				b.add(n)
				b.graph.Warnings = append(b.graph.Warnings, id+": module not installed; collapsed")
			}
		}
		if len(b.graph.Nodes) > maxNodes {
			return fmt.Errorf("%w: configuration exceeds %d nodes", errLimit, maxNodes)
		}
	}
	return nil
}

func callee(id string, regions map[string]string, providers map[string][]string, inputs map[string]cty.Value, disabled bool, depth int) scope {
	return scope{prefix: id + ".", regions: regions, providers: providers, inputs: inputs, disabled: disabled, depth: depth}
}

// evaluator prepares a module's variables and locals.
func evaluator(blocks []source.Block, inputs map[string]cty.Value) *eval.Module {
	variables, locals := map[string]eval.Variable{}, map[string]hcl.Expression{}
	for _, block := range blocks {
		switch block.Kind {
		case "variable":
			variables[block.Labels[0]] = eval.Variable{Type: block.Attributes["type"].Expr, Default: block.Attributes["default"].Expr, Nullable: block.Attributes["nullable"].Expr}
		case "locals":
			for name, attr := range block.Attributes {
				locals[name] = attr.Expr
			}
		}
	}
	return eval.NewModule(variables, locals, inputs)
}

// settled lists the attributes whose values decide placement. Only these are
// worked out, so that other values are never held in the graph.
var settled = map[string]bool{
	"region": true, "map_public_ip_on_launch": true,
	"cidr_block": true, "destination_cidr_block": true, "ipv6_cidr_block": true, "destination_ipv6_cidr_block": true,
}

// settle replaces an attribute's value with the one the files work out to.
func settle(module *eval.Module, name string, attr source.Attribute) source.Attribute {
	if attr.Literal || attr.Expr == nil {
		return attr
	}
	if name == "tags" {
		// Only the Name tag matters, and it can be known when other tags are not.
		if value := module.Value(attr.Expr); value.IsKnown() && !value.IsNull() && value.CanIterateElements() {
			for it := value.ElementIterator(); it.Next(); {
				key, tag := it.Element()
				if key.Type() == cty.String && key.AsString() == "Name" && tag.IsKnown() && !tag.IsNull() && tag.Type() == cty.String {
					attr.Value = map[string]any{"Name": tag.AsString()}
				}
			}
		}
		return attr
	}
	if !settled[name[strings.LastIndex(name, ".")+1:]] {
		return attr
	}
	value := module.Value(attr.Expr)
	if !value.IsWhollyKnown() || value.IsNull() {
		return attr
	}
	data, err := ctyjson.Marshal(value, value.Type())
	if err != nil {
		return attr
	}
	var decoded any
	if json.Unmarshal(data, &decoded) == nil {
		attr.Value, attr.Literal = decoded, true
	}
	return attr
}

// bareExpression returns the expression a whole-string template wraps, so
// JSON "${local.region}" and native local.region compare equal.
func bareExpression(raw string) string {
	raw = strings.TrimSpace(raw)
	if unquoted, err := strconv.Unquote(raw); err == nil && strings.HasPrefix(raw, `"`) {
		raw = unquoted
	}
	inner, ok := strings.CutPrefix(raw, "${")
	if inner, ok2 := strings.CutSuffix(inner, "}"); ok && ok2 && !strings.ContainsAny(inner, "${}") {
		return strings.TrimSpace(inner)
	}
	return raw
}

// forward records what a local or a module input stands for. The attributes of a
// written-out object are recorded one by one as well as together. each holds what
// the module's for_each refers to, for inputs that say each.value.
func (b *builder) forward(key, scope string, attr source.Attribute, each []string) {
	record := func(key string, refs []string) {
		b.inputs[key] = scopedRefs(scope, refs)
		if slices.ContainsFunc(refs, func(ref string) bool { return ref == "each" || strings.HasPrefix(ref, "each.") }) {
			b.eachInputs[key] = scopedRefs(scope, each)
		}
	}
	record(key, attr.References)
	if attr.Expr == nil {
		return
	}
	pairs, diags := hcl.ExprMap(attr.Expr)
	if diags.HasErrors() {
		return
	}
	for _, pair := range pairs {
		name, diags := pair.Key.Value(nil)
		if !diags.HasErrors() && name.Type() == cty.String && name.IsKnown() && !name.IsNull() {
			record(key+"."+name.AsString(), source.References(pair.Value))
		}
	}
}

// providerOf names the provider configuration a block uses.
func providerOf(block source.Block) string {
	attr := block.Attributes["provider"]
	if len(attr.References) == 1 {
		return attr.References[0]
	}
	if attr.Raw != "" {
		return bareExpression(attr.Raw)
	}
	name, _, _ := strings.Cut(block.Labels[0], "_")
	return name
}

func (b *builder) add(n *Node) {
	if b.graph.Nodes[n.ID] == nil {
		b.order = append(b.order, n.ID)
	}
	b.graph.Nodes[n.ID] = n
}

// moduleAddress strips a module source down to the part that names the module.
// It removes the query string (a ?ref= or ?depth= argument), sets any URL scheme
// aside so that "//" marks only a subdirectory, and splits that subdirectory off.
//
// remote reports whether a scheme was present, which is what distinguishes a
// registry address from a URL that merely has the same number of segments.
func moduleAddress(src string) (address, subdir string, remote bool) {
	src, _, _ = strings.Cut(src, "?")
	if i := strings.Index(src, "://"); i >= 0 {
		src, remote = src[i+3:], true
	}
	address, subdir, _ = strings.Cut(src, "//")
	return address, subdir, remote
}

// registryParts returns a registry address as namespace, name, provider, with
// any registry hostname already dropped, or nil if the address is not one.
func registryParts(address string, remote bool) []string {
	if remote || strings.Contains(address, ":") {
		return nil
	}
	parts := strings.Split(address, "/")
	switch {
	case len(parts) == 3 && !strings.Contains(parts[0], "."):
		return parts
	case len(parts) == 4 && strings.Contains(parts[0], "."):
		return parts[1:]
	}
	return nil
}

// repoName returns the repository segment of a module address, without the
// .git suffix: the last path segment, or what follows a scp-style colon.
func repoName(address string) string {
	return strings.TrimSuffix(address[strings.LastIndexAny(address, "/:")+1:], ".git")
}

// awsModule reports whether a collapsed module source is evidently AWS: a
// registry address whose provider segment is aws (namespace/name/aws, optionally
// behind a registry hostname), or a repository named terraform-aws-*.
func awsModule(src string) bool {
	address, _, remote := moduleAddress(src)
	if parts := registryParts(address, remote); parts != nil && parts[2] == "aws" {
		return true
	}
	return strings.HasPrefix(repoName(address), "terraform-aws-")
}

// vpcModule reports whether a collapsed module source is a published AWS VPC
// module itself, which is drawn as the VPC its siblings are placed inside.
//
// The match has to be exact. Testing for the substring "/terraform-aws-vpc"
// also caught every sibling repository — terraform-aws-vpc-endpoints,
// -vpc-peering, -vpc-flow-logs and the rest — and drew each of them as a VPC
// that does not exist in the configuration, with synthetic subnet tiers
// underneath it.
//
// A subdirectory disqualifies the source for the same reason: the endpoints
// module is published as terraform-aws-modules/vpc/aws//modules/vpc-endpoints,
// and that is an endpoint set, not a second VPC.
func vpcModule(src string) bool {
	address, subdir, remote := moduleAddress(src)
	if subdir != "" {
		return false
	}
	if parts := registryParts(address, remote); parts != nil {
		return parts[1] == "vpc" && parts[2] == "aws"
	}
	return repoName(address) == "terraform-aws-vpc"
}

// manifestKey converts module.a.module.b into the modules.json key a.b.
// Module names may themselves contain "module", so split rather than replace.
func manifestKey(id string) string {
	parts := strings.Split(id, ".")
	names := make([]string, 0, len(parts)/2)
	for i := 1; i < len(parts); i += 2 {
		names = append(names, parts[i])
	}
	return strings.Join(names, ".")
}

func scopedRefs(scope string, refs []string) []string {
	result := make([]string, 0, len(refs))
	for _, r := range refs {
		result = append(result, scope+r)
	}
	return result
}

func textAttr(attrs map[string]source.Attribute, key string) string {
	attr := attrs[key]
	if !attr.Literal {
		return ""
	}
	s, _ := attr.Value.(string)
	return s
}

func (b *builder) resolve(ref string, seen map[string]bool) []string {
	if seen[ref] {
		return nil
	}
	seen[ref] = true
	if ids, ok := b.expansions[ref]; ok {
		return ids
	}
	// The longest match wins, so one attribute of an object does not stand for all of it.
	for key := ref; key != ""; key = key[:max(0, strings.LastIndex(key, "."))] {
		if refs, ok := b.inputs[key]; ok {
			if b.wide {
				refs = append(slices.Clone(refs), b.eachInputs[key]...)
			}
			return b.resolveAll(refs, seen)
		}
	}
	// Expanded modules expose only declared outputs.
	parts := strings.Split(ref, ".")
	for i := len(parts) - 1; i >= 2; i-- {
		// An output can share its name with a resource type inside the module.
		if parts[i-2] == "module" && !b.declared(parts, i) {
			key := strings.Join(parts[:i], ".") + ".output." + parts[i]
			if refs, ok := b.outputs[key]; ok {
				return b.resolveAll(refs, seen)
			}
		}
	}
	for candidate := ref; candidate != ""; {
		if n := b.graph.Nodes[candidate]; n != nil {
			if n.Type == "aws_vpc_module" {
				// Only the subnet ID outputs place resources; private_subnets_cidr_blocks
				// and similar outputs are ordinary references to the module.
				output, _, _ := strings.Cut(strings.TrimPrefix(ref, candidate+"."), ".")
				switch output {
				case "private_subnets", "intra_subnets":
					return []string{candidate + ".tier.private"}
				case "public_subnets":
					return []string{candidate + ".tier.public"}
				}
			}
			return []string{candidate}
		}
		i := strings.LastIndex(candidate, ".")
		if i < 0 {
			break
		}
		candidate = candidate[:i]
	}
	return nil
}

// declared reports whether a resource or data source address starts at parts[i].
func (b *builder) declared(parts []string, i int) bool {
	end := i + 2
	if parts[i] == "data" {
		end++
	}
	return end <= len(parts) && b.graph.Nodes[strings.Join(parts[:end], ".")] != nil
}

func (b *builder) resolveAll(refs []string, seen map[string]bool) []string {
	var ids []string
	for _, ref := range refs {
		ids = append(ids, b.resolve(ref, seen)...)
	}
	return ids
}

func (b *builder) references(n *Node, keys ...string) []string {
	var refs []string
	for path, attr := range n.Attributes {
		match := len(keys) == 0
		for _, key := range keys {
			if path == key || strings.HasSuffix(path, "."+key) {
				match = true
			}
		}
		if match {
			for _, ref := range attr.References {
				for _, target := range b.resolve(n.Scope+ref, map[string]bool{}) {
					if node := b.graph.Nodes[target]; node == nil || !node.Disabled || n.Disabled || b.options.KeepDisabled {
						refs = append(refs, target)
					}
				}
			}
		}
	}
	sort.Strings(refs)
	return refs
}

func (b *builder) edges() {
	counts, nested := map[[2]string]int{}, map[[2]string]int{}
	for _, id := range b.graph.IDs() {
		n := b.graph.Nodes[id]
		refs := b.references(n)
		refs = append(refs, b.resolveAll(b.moduleDeps[id], map[string]bool{})...)
		for _, ref := range refs {
			switch {
			case ref == id:
			case b.graph.Ancestor(id, ref):
				nested[[2]string{id, ref}]++
			default:
				counts[[2]string{id, ref}]++
			}
		}
		// Dependencies that are real but would clutter a diagram.
		b.wide = true
		loose := append(b.references(n), b.resolveAll(b.providerRefs[id], map[string]bool{})...)
		b.wide = false
		for _, ref := range loose {
			if ref != id && counts[[2]string{id, ref}] == 0 {
				nested[[2]string{id, ref}]++
			}
		}
	}
	b.graph.Edges, b.graph.Nested = sortedEdges(counts), sortedEdges(nested)
}

func sortedEdges(counts map[[2]string]int) []Edge {
	keys := make([][2]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][0] != keys[j][0] {
			return keys[i][0] < keys[j][0]
		}
		return keys[i][1] < keys[j][1]
	})
	var edges []Edge
	for _, key := range keys {
		edges = append(edges, Edge{From: key[0], To: key[1], Count: counts[key]})
	}
	return edges
}

// fanOut is what count or for_each says about the number of instances.
type fanOut struct {
	badge []string
	none  bool
	// unsettled names the argument the files do not settle, if any.
	unsettled string
}

func instances(module *eval.Module, attrs map[string]source.Attribute) fanOut {
	key, attr, count := "count", attrs["count"], 0
	known := false
	if attr.Expr != nil {
		count, known = eval.Count(module.Value(attr.Expr))
	} else if attr = attrs["for_each"]; attr.Expr != nil {
		key = "for_each"
		count, known = eval.ForEach(module.Value(attr.Expr))
	} else {
		return fanOut{}
	}
	switch {
	case known && count == 0:
		return fanOut{none: true}
	case known && count == 1:
		return fanOut{}
	case known:
		return fanOut{badge: []string{fmt.Sprintf("×%d", count)}}
	case key == "count" && onOff(attr.Expr):
		return fanOut{badge: []string{"optional"}, unsettled: key}
	}
	return fanOut{badge: []string{"×?"}, unsettled: key}
}

// onOff recognises the "condition ? 1 : 0" idiom, in either order.
func onOff(expr hcl.Expression) bool {
	for {
		parens, ok := expr.(*hclsyntax.ParenthesesExpr)
		if !ok {
			break
		}
		expr = parens.Expression
	}
	condition, ok := expr.(*hclsyntax.ConditionalExpr)
	if !ok {
		return false
	}
	number := func(e hcl.Expression) int {
		value, diags := e.Value(nil)
		if n, known := eval.Count(value); known && !diags.HasErrors() {
			return n
		}
		return -1
	}
	a, b := number(condition.TrueResult), number(condition.FalseResult)
	return a == 1 && b == 0 || a == 0 && b == 1
}

// warnMultiplicity records count or for_each arguments the files do not settle.
func (b *builder) warnMultiplicity(id string, fan fanOut) {
	if fan.unsettled != "" {
		b.graph.Warnings = append(b.graph.Warnings, fmt.Sprintf("%s: %s cannot be worked out from the files; shown as %s", id, fan.unsettled, fan.badge[0]))
	}
}
