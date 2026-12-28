// Package render emits deterministic D2 and self-contained SVG diagrams.
package render

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/d2lang/d2/d2ast"
	"github.com/d2lang/d2/d2format"
)

type Options struct {
	Title  string
	Icons  map[string]string
	Colors map[string]string
	Legend string
	// Direction is the way dependencies flow: down (the default) or right.
	Direction string
}

func Emit(g *graph.Graph, options Options) (string, error) {
	var out strings.Builder
	direction := options.Direction
	if direction == "" {
		direction = "down"
	}
	fmt.Fprintf(&out, "direction: %s\n", direction)
	if options.Title != "" {
		fmt.Fprintf(&out, "title: %s { shape: text; near: top-center; style.font-size: 24; style.bold: true }\n", quote(options.Title))
	}
	paths := map[string]string{}
	var path func(string, map[string]bool) (string, error)
	path = func(id string, seen map[string]bool) (string, error) {
		if value, ok := paths[id]; ok {
			return value, nil
		}
		if seen[id] {
			return "", fmt.Errorf("containment cycle at %s", id)
		}
		seen[id] = true
		n := g.Nodes[id]
		if n == nil {
			return "", fmt.Errorf("missing container %s", id)
		}
		sum := sha256.Sum256([]byte(id))
		value := fmt.Sprintf("n%x", sum[:8])
		if n.Container != "" {
			parent, err := path(n.Container, seen)
			if err != nil {
				return "", err
			}
			value = parent + "." + value
		}
		paths[id] = value
		return value, nil
	}
	for _, id := range g.IDs() {
		if _, err := path(id, map[string]bool{}); err != nil {
			return "", err
		}
	}
	for _, id := range g.IDs() {
		n := g.Nodes[id]
		text := label(n)
		fmt.Fprintf(&out, "%s: %s {\n", paths[id], quote(text))
		if n.Group {
			look := appearance(n)
			fmt.Fprintf(&out, "  label.near: top-left\n  style.fill: %s\n  style.stroke: %s\n  style.font-color: %s\n  style.font-size: 18\n  style.border-radius: 6\n", quote(look.fill), quote(look.stroke), quote(look.text))
			if look.dash > 0 {
				fmt.Fprintf(&out, "  style.stroke-dash: %d\n", look.dash)
			}
		} else {
			out.WriteString("  style.border-radius: 8\n  style.fill: \"#FFFFFF\"\n  style.stroke: \"#94A3B8\"\n  style.stroke-width: 1\n  style.font-color: \"#0F172A\"\n  style.font-size: 16\n")
		}
		if color := options.Colors[id]; color != "" {
			fmt.Fprintf(&out, "  style.stroke: %s\n  style.stroke-width: 3\n", quote(color))
		}
		if icon := options.Icons[n.Type]; icon != "" && !n.Group {
			// The icon sits beside the text; the size is explicit because D2 would
			// otherwise reserve a band above and below it.
			lines := strings.Split(text, "\n")
			widest := 0
			for _, line := range lines {
				widest = max(widest, utf8.RuneCountInString(line))
			}
			fmt.Fprintf(&out, "  icon: %s\n  icon.near: center-left\n  label.near: center-center\n  width: %d\n  height: %d\n", quote(icon), widest*9+140, max(72, len(lines)*18+30))
		}
		out.WriteString("}\n")
	}
	pairs := map[[2]string]bool{}
	for _, edge := range g.Edges {
		pairs[[2]string{edge.From, edge.To}] = true
	}
	for _, edge := range g.Edges {
		if paths[edge.From] == "" || paths[edge.To] == "" {
			return "", fmt.Errorf("edge has missing endpoint")
		}
		arrow := "->"
		if pairs[[2]string{edge.To, edge.From}] {
			// Two resources that refer to each other share one line.
			if edge.From > edge.To {
				continue
			}
			arrow = "<->"
		}
		fmt.Fprintf(&out, "%s %s %s { style.stroke: \"#64748B\"; style.stroke-width: 1 }\n", paths[edge.From], arrow, paths[edge.To])
	}
	legend := "Arrows: consumer → dependency; nesting replaces child → parent edges."
	if folds(g) {
		legend += "\n+n wiring: attachments, rules and settings drawn as part of their owner."
	}
	if options.Legend != "" {
		legend = wrap(legend, legendWidth) + "\n" + wrap(options.Legend, legendWidth)
	} else {
		legend = wrap(legend, legendWidth)
	}
	fmt.Fprintf(&out, "legend: %s { shape: text; near: bottom-center }\n", quote(legend))
	return out.String(), nil
}

func folds(g *graph.Graph) bool {
	for _, n := range g.Nodes {
		if len(n.Folded) > 0 && !n.Group {
			return true
		}
	}
	return false
}

// look is the appearance of a container. The colours follow the convention of
// AWS architecture diagrams: purple VPC, green public and blue private subnets.
type look struct {
	fill, stroke, text string
	dash               int
}

var styles = map[string]look{
	"region":         {"#FFFFFF", "#00A4A6", "#0B6E70", 4},
	"global":         {"#F8FAFC", "#94A3B8", "#475569", 4},
	"plan":           {"#F8FAFC", "#94A3B8", "#475569", 4},
	"aws_vpc":        {"#FCFAFF", "#8C4FFF", "#5B21B6", 0},
	"aws_vpc_module": {"#FCFAFF", "#8C4FFF", "#5B21B6", 0},
	"public":         {"#F2F8E9", "#7AA116", "#3F6212", 0},
	"private":        {"#EAF6FB", "#147EBA", "#075985", 0},
	"tier":           {"#F1F5F9", "#94A3B8", "#475569", 0},
}

func appearance(n *graph.Node) look {
	if n.Type == "tier" {
		if style, ok := styles[n.Label]; ok {
			return style
		}
	}
	if style, ok := styles[n.Type]; ok {
		return style
	}
	return styles["region"]
}

func label(n *graph.Node) string {
	lines := strings.Split(n.Label, "\n")
	switch {
	case n.Type == "aws_vpc" || n.Type == "aws_vpc_module":
		// An unnamed VPC is already called after its type.
		if lines[0] != "VPC" {
			lines = []string{"VPC · " + lines[0]}
		}
		if n.Data {
			lines[0] += " (data source)"
		}
	case n.Type == "tier" && n.Label != "subnets":
		lines = []string{n.Label + " subnets"}
	case n.Type == "region" && n.Label == "unknown":
		lines = []string{"region not set"}
	case n.Type == "module":
		// The registry path without its host-like tail reads best: the version is
		// in the configuration, and inspect shows the full source.
		if len(lines) > 1 {
			source, _, _ := strings.Cut(lines[1], " @ ")
			lines = []string{lines[0], "module " + strings.TrimSuffix(strings.Replace(source, "/aws//modules/", "/", 1), "/aws")}
		}
	case !n.Group:
		lines = append(lines, n.Type)
	}
	// Badges wrap, so that one busy resource does not widen the whole diagram.
	line := ""
	for _, badge := range n.Badge {
		switch {
		case line == "":
			line = badge
		case len(line)+len(badge) > 32:
			lines = append(lines, line)
			line = badge
		default:
			line += " · " + badge
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func quote(value string) string {
	return d2format.Format(&d2ast.DoubleQuotedString{Value: []d2ast.InterpolationBox{{String: &value}}})
}

// legendWidth is in characters: about 300 px at the legend's font size, which
// fits inside the narrowest single-container diagram.
const legendWidth = 44

// wrap breaks text into lines of at most width runes at spaces, keeping any
// word longer than width whole.
func wrap(text string, width int) string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) > width {
			lines = append(lines, line)
			line = word
			continue
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
