// Package filter removes display noise without changing the source graph.
package filter

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
)

type Options struct {
	ShowIAM, ShowData, ShowSG, ShowDisabled, ShowWiring, ShowRepeats bool
	// Only, when set, limits the drawing to these nodes and what contains them.
	Only map[string]bool
}

func Apply(input *graph.Graph, options Options) *graph.Graph {
	result := &graph.Graph{Nodes: map[string]*graph.Node{}, Warnings: append([]string(nil), input.Warnings...)}
	hidden := map[string]bool{}
	for id, node := range input.Nodes {
		off := node.Disabled && !options.ShowDisabled
		if off && !node.Data {
			result.Omitted++
		}
		// A data-source VPC is still the real container of the resources placed in it;
		// it is hidden only when nothing visible remains inside (pruned below).
		hidden[id] = off || ((node.Data && !node.Group || helper(node)) && !options.ShowData) || (iam(node.Type) && !options.ShowIAM) || (sg(node.Type) && !options.ShowSG) || (options.Only != nil && !node.Group && !options.Only[id])
	}
	folded := map[string]string{}
	if !options.ShowWiring {
		folded = fold(input, hidden)
	}
	parts := map[string][]string{}
	for _, id := range input.IDs() {
		if owner := folded[id]; owner != "" {
			parts[owner] = append(parts[owner], id)
		}
	}
	outgoing := map[string][]string{}
	for _, edge := range input.Edges {
		outgoing[edge.From] = append(outgoing[edge.From], edge.To)
	}
	for _, id := range input.IDs() {
		if hidden[id] || folded[id] != "" {
			continue
		}
		original := input.Nodes[id]
		node := *original
		node.Badge = append([]string(nil), original.Badge...)
		for hidden[node.Container] {
			parent := input.Nodes[node.Container]
			if parent == nil {
				node.Container = ""
				break
			}
			node.Container = parent.Container
		}
		if !node.Group {
			node.Badge = append(node.Badge, access(input, hidden, outgoing, append([]string{id}, parts[id]...))...)
		}
		node.Folded = parts[id]
		changed := 0
		for _, part := range parts[id] {
			if input.Nodes[part].Change != "" {
				changed++
			}
		}
		if changed > 0 {
			node.Badge = append(node.Badge, fmt.Sprintf("wiring: change %d", changed))
			if node.Change == "" {
				node.Change = "update"
			}
		} else if len(parts[id]) > 0 && !node.Group {
			node.Badge = append(node.Badge, fmt.Sprintf("+%d wiring", len(parts[id])))
		}
		result.Nodes[id] = &node
	}
	result.Edges = edges(input, result, hidden, folded)
	prune(result, options)
	kept := result.Edges[:0]
	for _, e := range result.Edges {
		if result.Nodes[e.From] != nil && result.Nodes[e.To] != nil {
			kept = append(kept, e)
		}
	}
	result.Edges = kept
	name(result)
	if !options.ShowRepeats {
		repeats(result)
	}
	return result
}

// fold maps each piece of wiring to the visible resource it becomes part of.
// Wiring with no visible owner stays drawn.
func fold(input *graph.Graph, hidden map[string]bool) map[string]string {
	var owner func(string, map[string]bool) string
	owner = func(id string, seen map[string]bool) string {
		n := input.Nodes[id]
		if n == nil || seen[id] || hidden[id] {
			return ""
		}
		// A planned removal must never disappear into something else.
		if len(n.Owners) == 0 || n.Change == "destroy" || n.Change == "forget" || n.Container == "plan-only" {
			return id
		}
		seen[id] = true
		for _, candidate := range n.Owners {
			if found := owner(candidate, seen); found != "" {
				return found
			}
		}
		delete(seen, id)
		return id
	}
	folded := map[string]string{}
	for _, id := range input.IDs() {
		if hidden[id] || len(input.Nodes[id].Owners) == 0 {
			continue
		}
		if target := owner(id, map[string]bool{}); target != id && target != "" {
			folded[id] = target
		}
	}
	// Wiring that names each other in a circle would vanish; draw it instead.
	for _, id := range input.IDs() {
		if folded[folded[id]] != "" {
			delete(folded, folded[id])
		}
	}
	return folded
}

// edges moves the arrows of folded wiring onto its owner, so that a load balancer
// points at the target group its listener forwards to.
func edges(input, result *graph.Graph, hidden map[string]bool, folded map[string]string) []graph.Edge {
	counts := map[[2]string]int{}
	for _, edge := range input.Edges {
		if hidden[edge.From] || hidden[edge.To] {
			continue
		}
		from, to := edge.From, edge.To
		if owner := folded[from]; owner != "" {
			if input.Nodes[from].Silent {
				continue
			}
			from = owner
		}
		if owner := folded[to]; owner != "" {
			if input.Nodes[to].Silent {
				continue
			}
			to = owner
		}
		if from == to || result.Ancestor(from, to) || result.Ancestor(to, from) {
			continue
		}
		counts[[2]string{from, to}] += edge.Count
	}
	kept := make([]graph.Edge, 0, len(counts))
	for key, count := range counts {
		if !placed(result, counts, key[0], key[1]) {
			kept = append(kept, graph.Edge{From: key[0], To: key[1], Count: count})
		}
	}
	return order(kept)
}

func sorted(counts map[[2]string]int) []graph.Edge {
	edges := make([]graph.Edge, 0, len(counts))
	for key, count := range counts {
		edges = append(edges, graph.Edge{From: key[0], To: key[1], Count: count})
	}
	return order(edges)
}

func order(edges []graph.Edge) []graph.Edge {
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		return edges[i].To < edges[j].To
	})
	return edges
}

// placed reports whether an arrow to a subnet repeats what placement says: the
// resource sits in the subnet's tier and uses every subnet drawn there.
func placed(g *graph.Graph, counts map[[2]string]int, from, to string) bool {
	subnet := g.Nodes[to]
	if !catalog.IsSubnet(subnet.Type) || g.Nodes[from].Container != subnet.Container {
		return false
	}
	for id, n := range g.Nodes {
		if catalog.IsSubnet(n.Type) && n.Container == subnet.Container && id != from && counts[[2]string{from, id}] == 0 {
			return false
		}
	}
	return true
}

// access summarises the hidden IAM and security group resources that a resource
// and its wiring use.
func access(input *graph.Graph, hidden map[string]bool, outgoing map[string][]string, ids []string) []string {
	roles, groups := map[string]bool{}, map[string]bool{}
	seen := map[string]bool{}
	var collect func(string)
	collect = func(target string) {
		if seen[target] || !hidden[target] {
			return
		}
		seen[target] = true
		n := input.Nodes[target]
		if n == nil || n.Disabled {
			return
		}
		if n.Type == "aws_iam_role" {
			roles[input.Name(target)] = true
		}
		if n.Type == "aws_security_group" {
			groups[input.Name(target)] = true
		}
		for _, next := range outgoing[target] {
			collect(next)
		}
	}
	for _, id := range ids {
		for _, target := range outgoing[id] {
			collect(target)
		}
	}
	return append(summary("IAM", "roles", roles), summary("SG", "groups", groups)...)
}

func summary(kind, plural string, names map[string]bool) []string {
	if len(names) > 2 {
		return []string{fmt.Sprintf("%s: %d %s", kind, len(names), plural)}
	}
	badges := make([]string, 0, len(names))
	for label := range names {
		badges = append(badges, kind+": "+label)
	}
	sort.Strings(badges)
	return badges
}

// prune hides empty synthetic and data-source containers, but preserves real VPCs.
// A data-source VPC is kept only for what it contains, not for edges to it.
func prune(result *graph.Graph, options Options) {
	for {
		used, contains := map[string]bool{}, map[string]bool{}
		for _, n := range result.Nodes {
			used[n.Container] = true
			contains[n.Container] = true
		}
		for _, e := range result.Edges {
			if result.Nodes[e.From] == nil || result.Nodes[e.To] == nil {
				continue
			}
			used[e.From] = true
			used[e.To] = true
		}
		removed := false
		for id, n := range result.Nodes {
			if n.Group && (graph.Synthetic(n.Type) && !used[id] || n.Data && !options.ShowData && !contains[id] || options.Only != nil && !options.Only[id] && !contains[id]) {
				delete(result.Nodes, id)
				removed = true
			}
		}
		if !removed {
			return
		}
	}
}

// name gives every box a label that identifies it, using as little of the module
// path as that takes.
func name(g *graph.Graph) {
	groups := map[[2]string][]string{}
	for _, id := range g.IDs() {
		n := g.Nodes[id]
		if graph.Synthetic(n.Type) || n.Type == "module" || n.Type == "aws_vpc_module" || n.Container == "plan-only" {
			continue
		}
		n.Label = g.Name(id)
		key := [2]string{n.Type, n.Label}
		groups[key] = append(groups[key], id)
	}
	for _, ids := range groups {
		if len(ids) < 2 {
			continue
		}
		for depth := 1; ; depth++ {
			labels, longest := map[string]bool{}, 0
			for _, id := range ids {
				path := strings.Split(g.Qualified(id), "/")
				longest = max(longest, len(path))
				labels[strings.Join(path[max(0, len(path)-depth):], "/")] = true
			}
			if len(labels) < len(ids) && depth < longest {
				continue
			}
			for _, id := range ids {
				path := strings.Split(g.Qualified(id), "/")
				g.Nodes[id].Label = strings.Join(path[max(0, len(path)-depth):], "/")
			}
			break
		}
	}
}

// Lost lists resources that a filtered graph neither draws nor accounts for. It
// is always empty; the scorecard and the tests check that it stays so.
func Lost(input, result *graph.Graph) []string {
	accounted := map[string]bool{}
	for id, n := range result.Nodes {
		accounted[id] = true
		for _, part := range n.Folded {
			accounted[part] = true
		}
		for _, repeat := range n.Repeats {
			accounted[repeat] = true
		}
	}
	var lost []string
	for _, id := range input.IDs() {
		n := input.Nodes[id]
		if !accounted[id] && !n.Disabled && !n.Data && !helper(n) && !n.Group && !iam(n.Type) && !sg(n.Type) {
			lost = append(lost, id)
		}
	}
	return lost
}

// helper reports whether a node is a module that only works out names, tags or
// address ranges. A planned change shows that it makes something after all.
func helper(n *graph.Node) bool {
	source, _ := n.Attributes["source"].Value.(string)
	return n.Type == "module" && n.Change == "" && catalog.HelperModule(source)
}

func iam(kind string) bool { return strings.HasPrefix(kind, "aws_iam_") }

func sg(kind string) bool {
	return kind == "aws_security_group" || strings.HasPrefix(kind, "aws_security_group_") || strings.HasPrefix(kind, "aws_vpc_security_group_")
}
