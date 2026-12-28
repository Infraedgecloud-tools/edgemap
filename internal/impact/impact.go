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
	reached := map[int]*Affected{}
	// nearest is the change with the shortest way to each affected resource.
	nearest := map[int]int{}
	off := map[int]bool{}
	// Changes to one collapsed module share a node, and need one walk.
	changes := map[int][]*Changed{}
	var starts []int
	for i := range report.Changed {
		c := &report.Changed[i]
		if !c.Found || c.Effect != Behaviour {
			continue
		}
		start := next.index[c.node]
		if changes[start] == nil {
			starts = append(starts, start)
		}
		changes[start] = append(changes[start], c)
	}
	w := newWalker(g, next)
	for _, start := range starts {
		w.walk(start)
		count := 0
		for _, node := range w.found {
			id := next.ids[node]
			if n := g.Nodes[id]; passing[id] || n.Data || graph.Synthetic(n.Type) {
				continue
			}
			count++
			a, distance := reached[node], w.distance(node)
			if a == nil {
				a = &Affected{Address: id, Type: g.Nodes[id].Type, Changing: changing[id]}
				reached[node] = a
			}
			if _, known := nearest[node]; !known || distance < a.Distance {
				a.Distance, nearest[node] = distance, start
			}
			for _, c := range changes[start] {
				a.Causes++
				if rank[c.Action] > rank[a.Worst] {
					a.Worst = c.Action
				}
			}
		}
		for _, id := range w.off {
			off[id] = true
		}
		for _, c := range changes[start] {
			c.Reaches = count
		}
	}
	// Writing out a chain is the dear part, so it waits until the nearest change
	// is known.
	winners := map[int][]int{}
	for id, start := range nearest {
		winners[start] = append(winners[start], id)
	}
	for start, ids := range winners {
		w.walk(start)
		for _, id := range ids {
			reached[id].Path = w.path(id)
		}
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
	switched := map[string]bool{}
	for id := range off {
		switched[next.ids[id]] = true
	}
	report.gaps(g, switched)
	report.Complete = len(report.Gaps) == 0
	report.Summary.Changed, report.Summary.Affected = len(report.Changed), len(report.Affected)
	// Readers in other languages should never meet null where a list belongs.
	report.Gaps = append([]string{}, report.Gaps...)
	report.Changed = append([]Changed{}, report.Changed...)
	report.Affected = append([]Affected{}, report.Affected...)
}

// links are the steps an effect can take from a resource. Resources are numbered
// in address order.
type links struct {
	ids   []string
	index map[string]int
	// users refer to the resource.
	users [][]int
	// parts shape the resource: the rules of a security group. They are not
	// affected by it, but whatever refers to them depends on both.
	parts [][]int
	// relays are what the resource passes effects on to; shapes are what it
	// changes only when it is itself part of the change.
	relays, shapes [][]int
	// off are users that the files switch off.
	off [][]int
}

func successors(g *graph.Graph) links {
	ids := g.IDs()
	next := links{ids: ids, index: make(map[string]int, len(ids))}
	for i, id := range ids {
		next.index[id] = i
	}
	for _, table := range []*[][]int{&next.users, &next.parts, &next.relays, &next.shapes, &next.off} {
		*table = make([][]int, len(ids))
	}
	add := func(table [][]int, from, to string) {
		i := next.index[from]
		table[i] = append(table[i], next.index[to])
	}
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
				add(next.off, to, e.From)
			case slices.Contains(from.Affects, to):
				add(next.parts, to, e.From)
			default:
				add(next.users, to, e.From)
			}
		}
	}
	for _, id := range ids {
		if !live(id) {
			continue
		}
		into := next.shapes
		if effect, _ := catalog.EffectOf(g.Nodes[id].Type); effect.Relay {
			into = next.relays
		}
		for _, target := range g.Nodes[id].Affects {
			if live(target) {
				add(into, id, target)
			}
		}
	}
	for _, table := range [][][]int{next.users, next.parts} {
		for _, targets := range table {
			slices.Sort(targets)
		}
	}
	return next
}

// state is a resource and how the effect got there, which decides where it
// goes: the number of the resource times kinds, plus the flags below.
type state int

const (
	// whole means the resource is reached as a part of something that changed, so
	// it is not affected itself and passes nothing on to its other targets.
	whole state = 1 << iota
	// shaping means every step so far was from a detail to what it details, as
	// from a network ACL rule to its ACL. The change is still being located.
	shaping
	// near means only data sources lie between the change and this resource.
	near
	// kinds is the number of combinations.
	kinds
)

func (s state) node() int            { return int(s / kinds) }
func (s state) is(flag state) bool   { return s&flag != 0 }
func at(node int, flags state) state { return state(node)*kinds + flags }

// walker finds what a change reaches. It keeps its tables between walks, since
// a plan can ask for thousands, and marks entries with the walk they are from.
type walker struct {
	next links
	data []bool
	run  int
	// By state: how it was reached.
	steps []struct{ run, distance, from int }
	// By node: the nearest way to it as an affected resource.
	first []struct {
		run int
		state
	}
	queue []state
	// found and off are the affected and the switched-off nodes of this walk.
	found, off []int
}

func newWalker(g *graph.Graph, next links) *walker {
	w := &walker{next: next, data: make([]bool, len(next.ids))}
	for i, id := range next.ids {
		w.data[i] = g.Nodes[id].Data
	}
	w.steps = make([]struct{ run, distance, from int }, len(next.ids)*int(kinds))
	w.first = make([]struct {
		run int
		state
	}, len(next.ids))
	return w
}

func (w *walker) walk(start int) {
	w.run++
	w.queue, w.found, w.off = w.queue[:0], w.found[:0], w.off[:0]
	origin := at(start, shaping|near)
	w.steps[origin].run, w.steps[origin].distance, w.steps[origin].from = w.run, 0, -1
	w.queue = append(w.queue, origin)
	for head := 0; head < len(w.queue); head++ {
		from := w.queue[head]
		node := from.node()
		visit := func(to int, flags state) {
			reached := at(to, flags)
			if to == start || w.steps[reached].run == w.run {
				return
			}
			step := &w.steps[reached]
			step.run, step.distance, step.from = w.run, w.steps[from].distance+1, int(from)
			w.queue = append(w.queue, reached)
			if first := &w.first[to]; first.run != w.run && !reached.is(whole) {
				first.run, first.state = w.run, reached
				w.found = append(w.found, to)
			}
		}
		for _, to := range w.next.users[node] {
			// A bucket policy that names a role notices when the role changes, not
			// when one of the role's own policies does.
			if len(w.next.shapes[to]) > 0 && !from.is(near) {
				continue
			}
			if from.is(near) && w.data[to] {
				visit(to, near)
			} else {
				visit(to, 0)
			}
		}
		for _, to := range w.next.parts[node] {
			visit(to, whole)
		}
		w.off = append(w.off, w.next.off[node]...)
		if from.is(whole) {
			continue
		}
		for _, to := range w.next.relays[node] {
			visit(to, from&shaping)
		}
		if from.is(shaping) {
			for _, to := range w.next.shapes[node] {
				visit(to, shaping)
			}
		}
	}
}

// distance is the number of steps to an affected node of the last walk.
func (w *walker) distance(node int) int { return w.steps[w.first[node].state].distance }

// path is the chain that leads to it.
func (w *walker) path(node int) []string {
	path := []string{}
	for from := int(w.first[node].state); from >= 0; from = w.steps[from].from {
		path = append(path, w.next.ids[state(from).node()])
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
