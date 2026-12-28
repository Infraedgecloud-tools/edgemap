// Package graph builds a static, cloud-semantic architecture model.
package graph

import (
	"sort"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
	"github.com/Infraedgecloud-tools/edgemap/internal/source"
)

type Node struct {
	ID        string
	Type      string
	Label     string
	Container string
	Region    string
	Group     bool
	Data      bool
	// Disabled marks a resource whose count or for_each makes no instances.
	Disabled   bool
	Badge      []string
	Attributes map[string]source.Attribute
	Scope      string
	// Owners lists what this resource could fold into, best first. Empty for
	// anything drawn in its own right.
	Owners []string
	// Silent wiring does not pass its references on to its owner.
	Silent bool
	// Affects lists what a change to this resource changes the behaviour of, in
	// addition to whatever refers to it.
	Affects []string
	// Change is the planned action that dominates this node, if any.
	Change string
	// Folded lists the wiring drawn as part of this node.
	Folded []string
	// Repeats lists the other resources that this box also stands for.
	Repeats []string
}

type Edge struct {
	From, To string
	Count    int
}

type Graph struct {
	Nodes map[string]*Node
	Edges []Edge
	// Nested holds the dependencies that diagrams leave out: references that
	// nesting already shows, such as a subnet's to its VPC, what the provider of a
	// resource is configured from, and what each.value may stand for in a module.
	Nested   []Edge
	Warnings []string
	// Omitted counts switched-off resources removed by the display filter.
	Omitted int
}

func (g *Graph) IDs() []string {
	ids := make([]string, 0, len(g.Nodes))
	for id := range g.Nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (g *Graph) Ancestor(child, parent string) bool {
	for remaining := len(g.Nodes); remaining > 0; remaining-- {
		node := g.Nodes[child]
		if node == nil || node.Container == "" {
			return false
		}
		if node.Container == parent {
			return true
		}
		child = node.Container
	}
	return false
}

// Synthetic reports whether a group type is one edgemap invents for layout —
// regions, tiers, the global and other buckets, and the plan-only container —
// rather than one that exists in the configuration. Empty synthetic groups are
// pruned; this is the single list both pruning passes use.
func Synthetic(groupType string) bool {
	switch groupType {
	case "region", "tier", "global", "other", "plan":
		return true
	}
	return false
}

// generic lists resource names that only repeat the type. Terraform style guides
// recommend them inside modules, where the module call carries the meaning.
var generic = map[string]bool{"this": true, "main": true, "default": true, "self": true}

// Name returns the shortest useful name of a resource: its own, or that of its
// module when its own says nothing.
func (g *Graph) Name(id string) string {
	path := g.path(id)
	return path[len(path)-1]
}

// Qualified returns the module path and name, separated by slashes.
func (g *Graph) Qualified(id string) string { return strings.Join(g.path(id), "/") }

func (g *Graph) path(id string) []string {
	n := g.Nodes[id]
	var path []string
	parts := strings.Split(strings.TrimSuffix(n.Scope, "."), ".")
	for i := 1; i < len(parts); i += 2 {
		path = append(path, parts[i])
	}
	switch {
	case !generic[n.Label]:
		path = append(path, n.Label)
	case len(path) == 0:
		// "this" in the root module is best named after what it is.
		if resource, _ := catalog.Lookup(n.Type); resource.Service != "" && resource.Service != n.Type {
			return []string{resource.Service}
		}
		return []string{n.Label}
	}
	return path
}
