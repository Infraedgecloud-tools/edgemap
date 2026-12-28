// Package impact works out what a change reaches: the resources that depend on
// what changes, directly or through others.
package impact

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/plan"
)

// SchemaVersion changes its first number when a reader could misread the report.
const SchemaVersion = "1.0"

// What a change can do to the things that depend on it.
const (
	Behaviour = "behaviour" // may change how dependants work
	Labels    = "labels"    // only tags change
	StateOnly = "state"     // Terraform forgets it; the infrastructure stays
)

type Report struct {
	SchemaVersion string `json:"schema_version"`
	Tool          string `json:"tool"`
	ToolVersion   string `json:"tool_version"`
	// Basis is "plan", or "what-if" when the caller named the resources.
	Basis   string  `json:"basis"`
	Summary Summary `json:"summary"`
	// Complete is false when something listed in Gaps could hide an effect.
	Complete bool       `json:"complete"`
	Gaps     []string   `json:"gaps"`
	Changed  []Changed  `json:"changed"`
	Affected []Affected `json:"affected"`
}

type Summary struct {
	// Changes counts planned instances by action, as Terraform's own summary does
	// except that a replacement counts once.
	Changes  map[string]int `json:"changes"`
	Changed  int            `json:"changed_resources"`
	Affected int            `json:"affected_resources"`
	// Unplanned counts the affected resources that the plan leaves alone.
	Unplanned int `json:"affected_not_in_plan"`
}

// Changed is one configuration resource with a planned change.
type Changed struct {
	Address string `json:"address"`
	Type    string `json:"type"`
	// Action is the most disruptive one among the instances.
	Action     string   `json:"action"`
	Instances  int      `json:"instances"`
	Effect     string   `json:"effect"`
	Attributes []string `json:"attributes,omitempty"`
	// DrawnAs is the collapsed module that stands for this resource, if any.
	DrawnAs string `json:"drawn_as,omitempty"`
	// Found is false when no configuration that was read declares the resource.
	Found bool `json:"found"`
	// Reaches counts the affected resources that depend on this one.
	Reaches int `json:"reaches"`
	node    string
}

// Affected is a resource that stays and depends on something that changes.
type Affected struct {
	Address string `json:"address"`
	Type    string `json:"type"`
	// Distance is the number of steps from the nearest change.
	Distance int `json:"distance"`
	// Path is one shortest chain, from the change to this resource.
	Path []string `json:"path"`
	// Causes counts the changes that reach this resource.
	Causes int `json:"causes"`
	// Worst is the most disruptive action among them.
	Worst string `json:"worst_cause"`
	// Changing means that the plan also updates or replaces the resource itself.
	Changing bool `json:"changing"`
}

// rank orders actions by how much they disturb.
var rank = map[string]int{"forget": 1, "create": 2, "update": 3, "replace": 4, "delete": 5}

// actionOf names what a plan does to an instance; empty means nothing.
func actionOf(actions []string) string {
	switch strings.Join(actions, ",") {
	case "delete,create", "create,delete":
		return "replace"
	case "create,forget":
		return "create"
	case "no-op", "read":
		return ""
	}
	return actions[0]
}

// Merge adds what only an earlier configuration declares or refers to, so that
// a removed resource can still be traced to what depended on it.
func Merge(g, before *graph.Graph) {
	for id, node := range before.Nodes {
		if g.Nodes[id] == nil {
			g.Nodes[id] = node
			continue
		}
		for _, target := range node.Affects {
			if !slices.Contains(g.Nodes[id].Affects, target) {
				g.Nodes[id].Affects = append(g.Nodes[id].Affects, target)
			}
		}
		g.Nodes[id].Disabled = g.Nodes[id].Disabled && node.Disabled
	}
	g.Edges = union(g.Edges, before.Edges)
	g.Nested = union(g.Nested, before.Nested)
	for _, warning := range before.Warnings {
		if !slices.Contains(g.Warnings, warning) {
			g.Warnings = append(g.Warnings, warning)
		}
	}
}

func union(a, b []graph.Edge) []graph.Edge {
	seen := map[[2]string]bool{}
	for _, e := range a {
		seen[[2]string{e.From, e.To}] = true
	}
	for _, e := range b {
		if !seen[[2]string{e.From, e.To}] {
			a = append(a, e)
		}
	}
	return a
}

// FromPlan reports what a plan reaches.
func FromPlan(g *graph.Graph, details plan.Details) (*Report, error) {
	report := &Report{Basis: "plan", Summary: Summary{Changes: map[string]int{}}}
	if details.Partial {
		report.Gaps = append(report.Gaps, "Terraform says the plan is not complete, so there are changes it does not list")
	}
	entries := map[string]*Changed{}
	for _, detail := range details.Changes {
		address, err := plan.Address(detail.Address)
		if err != nil {
			return nil, err
		}
		if !catalog.Managed(address) {
			continue
		}
		node := plan.Locate(g, address)
		if n := g.Nodes[node]; n != nil {
			n.Disabled = false // the plan knows better than the files
		}
		action := actionOf(detail.Change.Change.Actions)
		if action == "" {
			continue
		}
		report.Summary.Changes[action]++
		effect := Behaviour
		if action == "forget" {
			effect = StateOnly
		} else if action == "update" && labelsOnly(detail.Attributes) {
			effect = Labels
		}
		entry := entries[address]
		if entry == nil {
			entry = &Changed{Address: address, Type: detail.Type, Action: action, Effect: effect, Found: node != "", node: node}
			if node != "" && node != address {
				entry.DrawnAs = node
			}
			entries[address] = entry
		}
		entry.Instances++
		if rank[action] > rank[entry.Action] {
			entry.Action = action
		}
		if effect == Behaviour {
			entry.Effect = effect
		}
		if action == "update" || action == "replace" {
			for _, name := range detail.Attributes {
				if !slices.Contains(entry.Attributes, name) {
					entry.Attributes = append(entry.Attributes, name)
				}
			}
			sort.Strings(entry.Attributes)
		}
	}
	for _, entry := range entries {
		report.Changed = append(report.Changed, *entry)
	}
	trace(g, report)
	return report, nil
}

// labelsOnly needs to know that something changed, and that tags are all of it.
func labelsOnly(attributes []string) bool {
	for _, name := range attributes {
		if name != "tags" && name != "tags_all" {
			return false
		}
	}
	return len(attributes) > 0
}

// WhatIf reports what a change to the named resources would reach.
func WhatIf(g *graph.Graph, addresses []string) (*Report, error) {
	report := &Report{Basis: "what-if", Summary: Summary{Changes: map[string]int{}}}
	seen := map[string]bool{}
	for _, input := range addresses {
		address, err := plan.Address(input)
		if err != nil {
			return nil, fmt.Errorf("invalid address %q", input)
		}
		node := plan.Locate(g, address)
		if node == "" || graph.Synthetic(g.Nodes[node].Type) {
			return nil, fmt.Errorf("the configuration has no %s; edgemap inspect lists what it has", address)
		}
		if seen[address] {
			continue
		}
		seen[address] = true
		g.Nodes[node].Disabled = false
		entry := Changed{Address: address, Type: g.Nodes[node].Type, Action: "update", Instances: 1, Effect: Behaviour, Found: true, node: node}
		if node != address {
			entry.DrawnAs = node
		}
		report.Changed = append(report.Changed, entry)
		report.Summary.Changes["update"]++
	}
	trace(g, report)
	return report, nil
}

// trace fills in what the changes reach.
func trace(g *graph.Graph, report *Report) {
	sort.Slice(report.Changed, func(i, j int) bool { return report.Changed[i].Address < report.Changed[j].Address })
	next := successors(g)
	// What is only created or only removed has nothing to lose from other changes.
	passing, changing := map[string]bool{}, map[string]bool{}
	for _, c := range report.Changed {
		switch {
		case !c.Found || c.DrawnAs != "":
		case c.Action == "update" || c.Action == "replace":
			changing[c.node] = c.Effect == Behaviour
		default:
			passing[c.node] = true
		}
	}
	reached := map[string]*Affected{}
	cache := map[string][]string{}
	for i := range report.Changed {
		c := &report.Changed[i]
		if !c.Found || c.Effect != Behaviour {
			continue
		}
		ids, known := cache[c.node]
		if !known {
			from := walk(next, c.node)
			for id := range from {
				if n := g.Nodes[id]; id != c.node && !passing[id] && !n.Data && !graph.Synthetic(n.Type) {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			cache[c.node] = ids
			for _, id := range ids {
				path := pathTo(from, id)
				a := reached[id]
				if a == nil {
					a = &Affected{Address: id, Type: g.Nodes[id].Type, Changing: changing[id]}
					reached[id] = a
				}
				if a.Path == nil || len(path)-1 < a.Distance {
					a.Path, a.Distance = path, len(path)-1
				}
			}
		}
		for _, id := range ids {
			reached[id].Causes++
			if rank[c.Action] > rank[reached[id].Worst] {
				reached[id].Worst = c.Action
			}
		}
		c.Reaches = len(ids)
	}
	for _, a := range reached {
		report.Affected = append(report.Affected, *a)
		if !a.Changing {
			report.Summary.Unplanned++
		}
	}
	sort.Slice(report.Affected, func(i, j int) bool {
		a, b := report.Affected[i], report.Affected[j]
		if a.Distance != b.Distance {
			return a.Distance < b.Distance
		}
		return a.Address < b.Address
	})
	report.gaps(g)
	report.Complete = len(report.Gaps) == 0
	report.Summary.Changed, report.Summary.Affected = len(report.Changed), len(report.Affected)
	// Readers in other languages should never meet null where a list belongs.
	report.Gaps = append([]string{}, report.Gaps...)
	report.Changed = append([]Changed{}, report.Changed...)
	report.Affected = append([]Affected{}, report.Affected...)
}

// links are the steps an effect can take from a resource. first are the extra
// steps open only to the resource that changes. ends holds the resources that an
// effect only reaches in one step: a bucket policy that names a role notices when
// the role changes, not when one of the role's own policies does.
type links struct {
	always, first map[string][]string
	ends          map[string]bool
}

func successors(g *graph.Graph) links {
	next := links{always: map[string][]string{}, first: map[string][]string{}, ends: map[string]bool{}}
	live := func(id string) bool { n := g.Nodes[id]; return n != nil && !n.Disabled }
	add := func(edges []graph.Edge) {
		for _, e := range edges {
			to := e.To
			// A tier of a collapsed VPC module stands for that module.
			for n := g.Nodes[to]; n != nil && graph.Synthetic(n.Type) && n.Container != ""; n = g.Nodes[to] {
				to = n.Container
			}
			// A rule does not depend on the group it shapes: it is part of it.
			if live(e.From) && live(to) && !slices.Contains(g.Nodes[e.From].Affects, to) {
				next.always[to] = append(next.always[to], e.From)
			}
		}
	}
	add(g.Edges)
	add(g.Nested)
	for _, id := range g.IDs() {
		if !live(id) {
			continue
		}
		effect, shapes := catalog.EffectOf(g.Nodes[id].Type)
		next.ends[id] = shapes && !effect.Relay
		for _, target := range g.Nodes[id].Affects {
			switch {
			case !live(target):
			case effect.Relay:
				next.always[id] = append(next.always[id], target)
			default:
				next.first[id] = append(next.first[id], target)
			}
		}
	}
	for _, targets := range next.always {
		sort.Strings(targets)
	}
	return next
}

// walk returns the node that each reached node was first reached from.
func walk(next links, start string) map[string]string {
	from := map[string]string{start: ""}
	queue := []string{start}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		targets := next.always[id]
		if id == start {
			targets = append(slices.Clone(targets), next.first[id]...)
		}
		for _, target := range targets {
			if _, seen := from[target]; !seen && (id == start || !next.ends[target]) {
				from[target] = id
				queue = append(queue, target)
			}
		}
	}
	delete(from, "")
	return from
}

func pathTo(from map[string]string, id string) []string {
	path := []string{id}
	for from[id] != "" {
		id = from[id]
		path = append(path, id)
	}
	slices.Reverse(path)
	return path
}

// gaps lists what this analysis cannot see and that could matter.
func (r *Report) gaps(g *graph.Graph) {
	for _, c := range r.Changed {
		switch {
		case !c.Found:
			r.Gaps = append(r.Gaps, c.Address+" is not in the configuration that was read, so what depends on it is unknown")
		case c.DrawnAs != "":
			r.Gaps = append(r.Gaps, c.Address+" is inside "+c.DrawnAs+", which is not installed, so its effect is traced from the module as a whole")
		}
	}
	for _, warning := range g.Warnings {
		r.Gaps = append(r.Gaps, "reading the files: "+warning)
	}
}

// Shown returns the nodes worth drawing: what changes, what that reaches, and
// the steps in between.
func (r *Report) Shown() map[string]bool {
	shown := map[string]bool{}
	for _, c := range r.Changed {
		if c.Found && c.Effect != Labels {
			shown[c.node] = true
		}
	}
	for _, a := range r.Affected {
		for _, id := range a.Path {
			shown[id] = true
		}
	}
	return shown
}
