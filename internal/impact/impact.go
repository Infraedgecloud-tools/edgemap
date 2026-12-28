// Package impact works out what a change reaches: the resources that depend on
// what changes, directly or through others.
package impact

import (
	"fmt"
	"maps"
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
	// stays holds the nodes with an instance that outlives the plan.
	stays map[string]bool
}

type Summary struct {
	// Changes counts planned instances by action, as Terraform's own summary does
	// except that a replacement counts once.
	Changes  map[string]int `json:"changes"`
	Changed  int            `json:"changed_resources"`
	Affected int            `json:"affected_resources"`
	// Unplanned counts the affected resources that the plan leaves alone, or only
	// gives new tags.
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
	// Changing means that the plan also updates or replaces the resource itself,
	// in more than its tags.
	Changing bool `json:"changing"`
}

// rank orders actions by how much they disturb.
var rank = map[string]int{"forget": 1, "create": 2, "update": 3, "replace": 4, "delete": 5}

// actionOf names what a plan does to an instance; empty means nothing.
func actionOf(actions []string) string {
	switch strings.Join(actions, ",") {
	case "delete,create", "create,delete", "create,forget":
		return "replace"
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
	for _, n := range g.Nodes {
		if n.Data {
			// A plan does not list the data sources it read, whatever the files say.
			n.Disabled = false
		}
	}
	entries := map[string]*Changed{}
	report.stays = map[string]bool{}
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
		if err := moved(g, detail.Previous, node); err != nil {
			return nil, err
		}
		action := actionOf(detail.Change.Change.Actions)
		if action == "" || action == "update" || action == "replace" {
			report.stays[node] = true
		}
		if action == "" {
			continue
		}
		report.Summary.Changes[action]++
		effect := Behaviour
		if action == "forget" {
			effect = StateOnly
		} else if action == "update" && labelsOnly(detail.Type, detail.Attributes) {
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

// moved lets a new address stand for the one the earlier files used.
func moved(g *graph.Graph, previous, node string) error {
	if previous == "" || node == "" {
		return nil
	}
	old, err := plan.Address(previous)
	if err != nil {
		return err
	}
	if old == node || g.Nodes[old] == nil {
		return nil
	}
	for _, edges := range []*[]graph.Edge{&g.Edges, &g.Nested} {
		for i := range *edges {
			if (*edges)[i].To == old {
				(*edges)[i].To = node
			}
		}
	}
	for _, n := range g.Nodes {
		for i, target := range n.Affects {
			if target == old {
				n.Affects[i] = node
			}
		}
	}
	g.Nodes[old].Disabled = true
	return nil
}

// labelsOnly needs to know that something changed, and that tags are all of it.
// Elsewhere tags can do more: on Google Cloud they select firewall rules.
func labelsOnly(kind string, attributes []string) bool {
	if !strings.HasPrefix(kind, "aws_") && !strings.HasPrefix(kind, "azurerm_") {
		return false
	}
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
			passing[c.node] = !report.stays[c.node]
		}
	}
	reached := map[string]*Affected{}
	cache := map[string][]string{}
	off := map[string]bool{}
	for i := range report.Changed {
		c := &report.Changed[i]
		if !c.Found || c.Effect != Behaviour {
			continue
		}
		ids, known := cache[c.node]
		if !known {
			reach := walk(g, next, c.node)
			for id := range reach.steps {
				if n := g.Nodes[id]; id != c.node && !passing[id] && !n.Data && !graph.Synthetic(n.Type) {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			cache[c.node] = ids
			for _, id := range ids {
				a := reached[id]
				if a == nil {
					a = &Affected{Address: id, Type: g.Nodes[id].Type, Changing: changing[id]}
					reached[id] = a
				}
				if distance := reach.steps[id].distance; a.Path == nil || distance < a.Distance {
					a.Path, a.Distance = reach.path(id), distance
				}
			}
			for id := range reach.off {
				off[id] = true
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
	report.gaps(g, off)
	report.Complete = len(report.Gaps) == 0
	report.Summary.Changed, report.Summary.Affected = len(report.Changed), len(report.Affected)
	// Readers in other languages should never meet null where a list belongs.
	report.Gaps = append([]string{}, report.Gaps...)
	report.Changed = append([]Changed{}, report.Changed...)
	report.Affected = append([]Affected{}, report.Affected...)
}

// links are the steps an effect can take from a resource.
type links struct {
	// users refer to the resource.
	users map[string][]string
	// parts shape the resource: the rules of a security group. They are not
	// affected by it, but whatever refers to them depends on both.
	parts map[string][]string
	// relays are what the resource passes effects on to; shapes are what it
	// changes only when it is itself part of the change.
	relays, shapes map[string][]string
	// off are users that the files switch off.
	off map[string][]string
}

func successors(g *graph.Graph) links {
	next := links{map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string][]string{}, map[string][]string{}}
	live := func(id string) bool { n := g.Nodes[id]; return n != nil && !n.Disabled }
	for _, edges := range [][]graph.Edge{g.Edges, g.Nested} {
		for _, e := range edges {
			to := e.To
			// A tier of a collapsed VPC module stands for that module.
			for n := g.Nodes[to]; n != nil && graph.Synthetic(n.Type) && n.Container != ""; n = g.Nodes[to] {
				to = n.Container
			}
			switch from := g.Nodes[e.From]; {
			case from == nil || !live(to):
			case from.Disabled:
				next.off[to] = append(next.off[to], e.From)
			case slices.Contains(from.Affects, to):
				next.parts[to] = append(next.parts[to], e.From)
			default:
				next.users[to] = append(next.users[to], e.From)
			}
		}
	}
	for _, id := range g.IDs() {
		if !live(id) {
			continue
		}
		into := next.shapes
		if effect, _ := catalog.EffectOf(g.Nodes[id].Type); effect.Relay {
			into = next.relays
		}
		for _, target := range g.Nodes[id].Affects {
			if live(target) {
				into[id] = append(into[id], target)
			}
		}
	}
	for _, targets := range []map[string][]string{next.users, next.parts} {
		for _, ids := range targets {
			sort.Strings(ids)
		}
	}
	return next
}

// state is a resource and how the effect got there, which decides where it goes.
type state struct {
	id string
	// whole means the resource is reached as a part of something that changed, so
	// it is not affected itself and passes nothing on to its other targets.
	whole bool
	// shaping means every step so far was from a detail to what it details, as
	// from a network ACL rule to its ACL. The change is still being located.
	shaping bool
	// near means only data sources lie between the change and this resource.
	near bool
}

type step struct {
	from     state
	distance int
}

type reach struct {
	states map[state]step
	// steps holds the nearest way to each affected resource.
	steps map[string]struct {
		state
		distance int
	}
	off map[string]bool
}

func walk(g *graph.Graph, next links, start string) reach {
	first := state{id: start, shaping: true, near: true}
	r := reach{states: map[state]step{first: {}}, steps: map[string]struct {
		state
		distance int
	}{}, off: map[string]bool{}}
	queue := []state{first}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		distance := r.states[at].distance
		visit := func(to state) {
			if _, seen := r.states[to]; seen || to.id == start {
				return
			}
			r.states[to] = step{at, distance + 1}
			queue = append(queue, to)
			if _, known := r.steps[to.id]; !known && !to.whole {
				r.steps[to.id] = struct {
					state
					distance int
				}{to, distance + 1}
			}
		}
		for _, id := range next.users[at.id] {
			// A bucket policy that names a role notices when the role changes, not
			// when one of the role's own policies does.
			if len(next.shapes[id]) > 0 && !at.near {
				continue
			}
			visit(state{id: id, near: at.near && g.Nodes[id].Data})
		}
		for _, id := range next.parts[at.id] {
			visit(state{id: id, whole: true})
		}
		for _, id := range next.off[at.id] {
			r.off[id] = true
		}
		if at.whole {
			continue
		}
		for _, id := range next.relays[at.id] {
			visit(state{id: id, shaping: at.shaping})
		}
		if at.shaping {
			for _, id := range next.shapes[at.id] {
				visit(state{id: id, shaping: true})
			}
		}
	}
	return r
}

func (r reach) path(id string) []string {
	path := []string{}
	for at := r.steps[id].state; at.id != ""; at = r.states[at].from {
		path = append(path, at.id)
	}
	slices.Reverse(path)
	return path
}

// gaps lists what this analysis cannot see and that could matter.
func (r *Report) gaps(g *graph.Graph, off map[string]bool) {
	if r.Basis == "what-if" && len(off) > 0 {
		names := slices.Sorted(maps.Keys(off))
		r.Gaps = append(r.Gaps, "switched off by the variable values in these files, so left out: "+few(names, 5))
	}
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
