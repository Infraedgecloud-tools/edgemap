package graph

import (
	"slices"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
)

// wiring records which resources are details of others. Display filtering decides
// whether to fold them; the graph itself keeps every node and edge.
func (b *builder) wiring() {
	outgoing, incoming := map[string][]string{}, map[string][]string{}
	for _, edge := range b.graph.Edges {
		outgoing[edge.From] = append(outgoing[edge.From], edge.To)
		incoming[edge.To] = append(incoming[edge.To], edge.From)
	}
	for _, id := range b.graph.IDs() {
		n := b.graph.Nodes[id]
		if n.Group || n.Data {
			continue
		}
		if effect, ok := catalog.EffectOf(n.Type); ok {
			n.Affects = slices.Compact(b.references(n, effect.On...))
			n.Affects = slices.DeleteFunc(n.Affects, func(target string) bool { return target == id })
		}
		var owners []string
		wiring, listed := catalog.WiringFor(n.Type)
		if len(wiring.Owner) > 0 {
			owners = append(owners, b.references(n, wiring.Owner...)...)
		}
		// An attribute such as resource_id can mention several things; the one the
		// type is named after is the owner.
		slices.SortStableFunc(owners, func(x, y string) int { return b.kinship(n, y) - b.kinship(n, x) })
		if !listed {
			for _, target := range outgoing[id] {
				if catalog.OwnedBy(n.Type, b.graph.Nodes[target].Type) {
					owners = append(owners, target)
				}
			}
			if len(owners) == 0 && catalog.Joins(n.Type) {
				for _, target := range outgoing[id] {
					// Sharing the service name is the least that says they belong together.
					if b.kinship(n, target) > strings.Index(n.Type[len("aws_"):]+"_", "_")+len("aws_") {
						owners = append(owners, target)
					}
				}
				slices.SortStableFunc(owners, func(x, y string) int { return b.kinship(n, y) - b.kinship(n, x) })
			}
		}
		if wiring.Consumer {
			consumers := incoming[id]
			// Something several resources share is worth seeing, unless it is a utility.
			if utility := catalog.Utility(n.Type); utility || b.consumers(id, incoming) == 1 {
				owners = append(owners, consumers...)
				if utility {
					owners = append(owners, outgoing[id]...)
				}
			}
		}
		// Permissions and policies that name no owner still add nothing on their own.
		if wiring.Silent && len(owners) == 0 {
			owners = append(owners, outgoing[id]...)
			slices.SortStableFunc(owners, func(x, y string) int { return b.kinship(n, y) - b.kinship(n, x) })
		}
		if n.Affects == nil && catalog.Extends(n.Type) {
			// An unlisted attachment or policy still acts on what it is named after.
			for _, target := range owners {
				if target != id && slices.Contains(outgoing[id], target) {
					n.Affects = []string{target}
					break
				}
			}
		}
		n.Owners, n.Silent = slices.DeleteFunc(owners, func(o string) bool { return o == id }), wiring.Silent
	}
}

// kinship is the length of the type name that a resource and its candidate share.
func (b *builder) kinship(n *Node, candidate string) int {
	target := b.graph.Nodes[candidate]
	if target == nil {
		return 0
	}
	i := 0
	for i < len(n.Type) && i < len(target.Type) && n.Type[i] == target.Type[i] {
		i++
	}
	return i
}

// consumers counts the distinct resources that use id, not counting other wiring
// or permissions.
func (b *builder) consumers(id string, incoming map[string][]string) int {
	count := 0
	for _, from := range incoming[id] {
		n := b.graph.Nodes[from]
		if n.Disabled || n.Data || isPermission(n.Type) {
			continue
		}
		count++
	}
	return count
}

func isPermission(kind string) bool { return len(kind) > 8 && kind[:8] == "aws_iam_" }
