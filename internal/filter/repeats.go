package filter

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
)

// minTwins is how many interchangeable siblings share one box. Fewer are easier
// to read one by one.
const minTwins = 4

// repeats draws once what the configuration says several times: regions that hold
// the same things, then siblings that differ only in name.
func repeats(g *graph.Graph) {
	regions(g)
	twins(g)
}

// absorb records that kept also stands for id, and removes id.
func absorb(g *graph.Graph, kept, id string) {
	n, dropped := g.Nodes[kept], g.Nodes[id]
	n.Repeats = append(append(n.Repeats, id), dropped.Folded...)
	n.Repeats = append(n.Repeats, dropped.Repeats...)
	delete(g.Nodes, id)
}

// redirect moves edges from removed nodes to the ones that stand for them.
func redirect(g *graph.Graph, moved map[string]string) {
	counts := map[[2]string]int{}
	for _, e := range g.Edges {
		if to := moved[e.From]; to != "" {
			e.From = to
		}
		if to := moved[e.To]; to != "" {
			e.To = to
		}
		if e.From != e.To {
			counts[[2]string{e.From, e.To}] += e.Count
		}
	}
	g.Edges = sorted(counts)
}

// regions merges regions whose contents are the same once the region's own name
// is taken out of module names. Anything that differs, including a planned
// change or an arrow, keeps a region separate.
func regions(g *graph.Graph) {
	members := map[string][]string{}
	home := map[string]string{}
	for _, id := range g.IDs() {
		for at := g.Nodes[id]; at != nil; at = g.Nodes[at.Container] {
			if at.Type == "region" && at.ID != id {
				members[at.ID] = append(members[at.ID], id)
				home[id] = at.ID
				break
			}
		}
	}
	arrows := map[string][]graph.Edge{}
	for _, e := range g.Edges {
		arrows[home[e.From]] = append(arrows[home[e.From]], e)
		if home[e.From] != home[e.To] {
			arrows[home[e.To]] = append(arrows[home[e.To]], e)
		}
	}
	same := map[string][]string{}
	for region, ids := range members {
		local := func(id string) string {
			if home[id] == region || id == region {
				return "here " + neutral(id, g.Nodes[region].Label)
			}
			return id
		}
		var lines []string
		for _, id := range ids {
			n := g.Nodes[id]
			lines = append(lines, fmt.Sprintf("%s|%s|%s|%s|%d", local(id), local(n.Container), strings.Join(n.Badge, ","), n.Change, len(n.Folded)))
		}
		for _, e := range arrows[region] {
			lines = append(lines, local(e.From)+" -> "+local(e.To))
		}
		sort.Strings(lines)
		key := strings.Join(lines, "\n")
		same[key] = append(same[key], region)
	}
	moved := map[string]string{}
	for _, group := range same {
		if len(group) < 2 {
			continue
		}
		slices.Sort(group)
		kept := group[0]
		keptName := g.Nodes[kept].Label
		counterpart := map[string]string{}
		for _, id := range members[kept] {
			counterpart[neutral(id, keptName)] = id
		}
		names := []string{keptName}
		for _, region := range group[1:] {
			name := g.Nodes[region].Label
			names = append(names, name)
			for _, id := range members[region] {
				moved[id] = counterpart[neutral(id, name)]
				absorb(g, moved[id], id)
			}
			moved[region] = kept
			absorb(g, kept, region)
		}
		for _, id := range members[kept] {
			g.Nodes[id].Label = neutral(g.Nodes[id].Label, keptName)
		}
		g.Nodes[kept].Label = fmt.Sprintf("%d identical regions: %s", len(names), few(names, 6))
	}
	redirect(g, moved)
}

// neutral replaces a region's name, however module names spell it, with "*".
func neutral(text, region string) string {
	return strings.NewReplacer(region, "*", strings.ReplaceAll(region, "-", "_"), "*").Replace(text)
}

// twins merges leaf resources of one type that sit in the same place, carry the
// same badges and planned change, and have the same arrows.
func twins(g *graph.Graph) {
	in, out := map[string][]string{}, map[string][]string{}
	for _, e := range g.Edges {
		out[e.From] = append(out[e.From], e.To)
		in[e.To] = append(in[e.To], e.From)
	}
	same := map[string][]string{}
	for _, id := range g.IDs() {
		n := g.Nodes[id]
		if n.Group || n.Type == "module" || catalog.IsSubnet(n.Type) {
			continue
		}
		slices.Sort(in[id])
		slices.Sort(out[id])
		key := fmt.Sprintf("%q", []any{n.Type, n.Container, n.Badge, n.Change, in[id], out[id]})
		same[key] = append(same[key], id)
	}
	moved := map[string]string{}
	for _, ids := range same {
		if len(ids) < minTwins {
			continue
		}
		var names []string
		for _, id := range ids {
			names = append(names, g.Nodes[id].Label)
		}
		for _, id := range ids[1:] {
			moved[id] = ids[0]
			absorb(g, ids[0], id)
		}
		n := g.Nodes[ids[0]]
		n.Label = strings.ReplaceAll(few(names, 3), ", ", "\n")
		n.Badge = append([]string{fmt.Sprintf("%d alike", len(ids))}, n.Badge...)
	}
	redirect(g, moved)
}

// few lists the first names and counts the rest.
func few(names []string, limit int) string {
	if len(names) <= limit+1 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s, and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
}
