// Package plan reads only resource addresses, types and action lists.
package plan

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/render"
)

type Change struct {
	Address string `json:"address"`
	Type    string `json:"type"`
	Change  struct {
		Actions []string `json:"actions"`
	} `json:"change"`
}

func Read(reader io.Reader) ([]Change, error) {
	// Unknown fields, including before/after, are skipped by encoding/json.
	// No generic map or RawMessage can retain their values.
	var document struct {
		Changes []Change `json:"resource_changes"`
	}
	if err := decode(reader, &document); err != nil {
		return nil, err
	}
	if err := validate(document.Changes); err != nil {
		return nil, err
	}
	return document.Changes, nil
}

func decode(reader io.Reader, document any) error {
	limited := &io.LimitedReader{R: reader, N: 16<<20 + 1}
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(document); err != nil {
		return fmt.Errorf("invalid plan JSON")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("plan contains trailing data")
	}
	if limited.N == 0 {
		return fmt.Errorf("plan exceeds 16 MiB limit")
	}
	return nil
}

func validate(changes []Change) error {
	for _, change := range changes {
		if change.Address == "" || change.Type == "" {
			return fmt.Errorf("plan change missing address or type")
		}
		if len(change.Change.Actions) == 0 {
			return fmt.Errorf("plan change missing actions")
		}
		for _, action := range change.Change.Actions {
			if strings.Contains(action, ",") {
				return fmt.Errorf("unsupported plan action")
			}
		}
		switch strings.Join(change.Change.Actions, ",") {
		case "create", "update", "delete", "no-op", "read", "forget", "delete,create", "create,delete", "create,forget":
		default:
			return fmt.Errorf("unsupported plan action sequence")
		}
	}
	return nil
}

// Address removes instance keys while respecting escaped quoted strings.
func Address(input string) (string, error) {
	var out strings.Builder
	depth := 0
	quoted := false
	escaped := false
	for _, r := range input {
		if depth > 0 {
			if quoted {
				if escaped {
					escaped = false
				} else if r == '\\' {
					escaped = true
				} else if r == '"' {
					quoted = false
				}
				continue
			}
			switch r {
			case '"':
				quoted = true
			case '[':
				depth++
			case ']':
				depth--
			}
			continue
		}
		if r == '[' {
			depth++
			continue
		}
		if r == ']' {
			return "", fmt.Errorf("invalid plan address")
		}
		out.WriteRune(r)
	}
	if depth != 0 || quoted {
		return "", fmt.Errorf("invalid plan address")
	}
	return out.String(), nil
}

// Locate returns the node that draws an address without instance keys: the
// resource, or the collapsed module that contains it. It is empty when the
// configuration has neither.
func Locate(g *graph.Graph, id string) string {
	if g.Nodes[id] != nil {
		return id
	}
	for candidate := id; strings.Contains(candidate, "."); {
		candidate = candidate[:strings.LastIndex(candidate, ".")]
		if node := g.Nodes[candidate]; node != nil && (node.Type == "module" || node.Type == "aws_vpc_module") {
			return candidate
		}
	}
	return ""
}

type counts struct{ total, after, create, update, delete, unchanged, forget int }

// Apply adds action badges and tombstones for resources absent from configuration.
func Apply(g *graph.Graph, changes []Change) (map[string]string, error) {
	grouped := map[string]*counts{}
	for _, change := range changes {
		id, err := Address(change.Address)
		if err != nil {
			return nil, err
		}
		target := Locate(g, id)
		if target == "" {
			target = id
		}
		if g.Nodes[target] == nil {
			if g.Nodes["plan-only"] == nil {
				g.Nodes["plan-only"] = &graph.Node{ID: "plan-only", Type: "plan", Label: "Plan-only · placement unknown", Group: true}
			}
			g.Nodes[target] = &graph.Node{ID: target, Type: change.Type, Label: target, Container: "plan-only", Data: !catalog.Managed(target)}
		}
		if len(g.Nodes) > 10000 {
			return nil, fmt.Errorf("plan exceeds 10000 graph nodes")
		}
		g.Nodes[target].Disabled = false // the plan knows better than the files
		c := grouped[target]
		if c == nil {
			c = &counts{}
			grouped[target] = c
		}
		c.total++
		removedOnly := len(change.Change.Actions) == 1 && (change.Change.Actions[0] == "delete" || change.Change.Actions[0] == "forget")
		if !removedOnly {
			c.after++
		}
		for _, action := range change.Change.Actions {
			switch action {
			case "create":
				c.create++
			case "update":
				c.update++
			case "delete":
				c.delete++
			case "forget":
				c.forget++
			case "no-op", "read":
				c.unchanged++
			}
		}
	}
	ids := make([]string, 0, len(grouped))
	for id := range grouped {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := grouped[id]
		n := g.Nodes[id]
		kept := n.Badge[:0]
		for _, badge := range n.Badge {
			if !strings.HasPrefix(badge, "×") {
				kept = append(kept, badge)
			}
		}
		n.Badge = kept
		countLabel := fmt.Sprintf("×%d after plan", c.after)
		if n.Type == "module" || n.Type == "aws_vpc_module" {
			countLabel = fmt.Sprintf("%d plan resources", c.total)
		}
		n.Badge = append(n.Badge, summary(countLabel, c))
		if c.forget > 0 {
			n.Badge = append(n.Badge, fmt.Sprintf("forget %d (leave infrastructure)", c.forget))
		}
		switch {
		case c.delete > 0:
			n.Change = "destroy"
		case c.update > 0:
			n.Change = "update"
		case c.create > 0:
			n.Change = "create"
		case c.forget > 0:
			n.Change = "forget"
		}
	}
	return Colors(g), nil
}

var palette = map[string]string{"destroy": "#C0392B", "update": "#B76E00", "create": "#16803C", "forget": "#64748B"}

// Colors returns the outline colour of each node with a planned change.
func Colors(g *graph.Graph) map[string]string {
	colors := map[string]string{}
	for id, n := range g.Nodes {
		if color := palette[n.Change]; color != "" {
			colors[id] = color
		}
	}
	return colors
}

// summary lists only the actions that occur. An all-unchanged resource shows
// just its count, so the changes stand out. A resource with one instance needs
// no counting.
func summary(countLabel string, c *counts) string {
	if c.total == 1 {
		switch {
		case c.create > 0 && c.delete > 0:
			return "will be replaced"
		case c.delete > 0:
			return "will be destroyed"
		case c.create > 0 && c.forget == 0:
			return "will be created"
		case c.update > 0:
			return "will change"
		}
	}
	parts := []string{countLabel}
	for _, action := range []struct {
		name  string
		count int
	}{{"create", c.create}, {"change", c.update}, {"destroy", c.delete}} {
		if action.count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", action.name, action.count))
		}
	}
	if c.unchanged > 0 && len(parts) > 1 {
		parts = append(parts, fmt.Sprintf("unchanged %d", c.unchanged))
	}
	return strings.Join(parts, " · ")
}

// Keys lists the outline colours and what they mean, by priority.
func Keys() []render.Key {
	return []render.Key{
		{Color: palette["destroy"], Text: "destroy or replace"},
		{Color: palette["update"], Text: "change"},
		{Color: palette["create"], Text: "create"},
		{Color: palette["forget"], Text: "forget (leave infrastructure)"},
	}
}

const Legend = "A box takes the colour of its most serious action (priority: destroy > change > create). Counts include replacements in both create and destroy."
