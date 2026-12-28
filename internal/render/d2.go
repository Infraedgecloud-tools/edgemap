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
	"github.com/d2lang/d2/d2renderers/d2fonts"
	"github.com/d2lang/d2/d2target"
	d2label "github.com/d2lang/d2/lib/label"
	"github.com/d2lang/d2/lib/textmeasure"
)

type Options struct {
	Title string
	// Icons maps catalog icon paths to the references written for them.
	Icons  map[string]string
	Colors map[string]string
	Legend string
	// Keys explains the outline colours, in the order given.
	Keys []Key
	// Direction is the way dependencies flow: down (the default) or right.
	Direction string
	// layout is the engine about to run, when there is one.
	layout string
}

// Key is one colour in the legend.
type Key struct{ Color, Text string }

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
	var ruler *textmeasure.Ruler
	filled := map[string]bool{}
	for _, n := range g.Nodes {
		filled[n.Container] = true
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
			if !n.Group {
				fmt.Fprintf(&out, "  style.fill: %s\n", quote(tint(color)))
			}
		}
		icon := options.Icons[iconPath(n)]
		switch {
		case icon != "" && n.Group:
			fmt.Fprintf(&out, "  icon: %s\n  icon.near: top-right\n", quote(icon))
			if !filled[id] {
				// Nothing inside holds an empty container open, so make room for both.
				out.WriteString("  height: 100\n")
				fmt.Fprintf(&out, "  width: %d\n", utf8.RuneCountInString(strings.Split(text, "\n")[0])*11+90)
			}
		case icon != "":
			// The icon sits beside the text; the size is explicit because D2 would
			// otherwise reserve a band above and below it.
			if ruler == nil {
				var err error
				if ruler, err = textmeasure.NewRuler(); err != nil {
					return "", err
				}
			}
			textWidth, textHeight := ruler.Measure(labelFont, text)
			height := max(84, textHeight+24)
			// D2 draws the icon at half the height of its box, up to a limit. The
			// label is centred, so what the icon needs is left free on both sides.
			iconSize := min(d2target.MAX_ICON_SIZE, height/2)
			width := textWidth + 2*(iconSize+14)
			if options.layout == "elk" {
				height -= textHeight + d2label.PADDING // D2 adds this back before ELK runs
			}
			fmt.Fprintf(&out, "  icon: %s\n  icon.near: center-left\n  label.near: center-center\n  width: %d\n  height: %d\n", quote(icon), width, max(1, height))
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
	if len(options.Keys) == 0 {
		fmt.Fprintf(&out, "legend: %s { shape: text; near: bottom-center }\n", quote(legend))
		return out.String(), nil
	}
	// One column holds a row of colour chips above the text.
	out.WriteString("legend: \"\" {\n  near: bottom-center\n  grid-columns: 1\n  grid-gap: 12\n  style.fill: transparent\n  style.stroke: transparent\n")
	fmt.Fprintf(&out, "  keys: \"\" {\n    grid-rows: 1\n    grid-gap: 12\n    style.fill: transparent\n    style.stroke: transparent\n")
	for i, key := range options.Keys {
		fmt.Fprintf(&out, "    k%d: %s { style.fill: %s; style.stroke: %s; style.stroke-width: 2; style.border-radius: 6; style.font-size: 14; style.font-color: \"#0F172A\" }\n", i, quote(key.Text), quote(tint(key.Color)), quote(key.Color))
	}
	fmt.Fprintf(&out, "  }\n  text: %s { style.fill: transparent; style.stroke: transparent; style.bold: false; style.font-size: 16; style.font-color: \"#0F172A\" }\n}\n", quote(legend))
	return out.String(), nil
}

// labelFont is the font of a resource label, as D2 draws it.
var labelFont = d2fonts.SourceSansPro.Font(16, d2fonts.FONT_STYLE_BOLD)

// tint is a pale version of a #RRGGBB colour, for a fill that dark text stays
// readable on.
func tint(color string) string {
	var r, g, b int
	if _, err := fmt.Sscanf(color, "#%02X%02X%02X", &r, &g, &b); err != nil {
		return "#FFFFFF"
	}
	pale := func(c int) int { return 255 - (255-c)/10 }
	return fmt.Sprintf("#%02X%02X%02X", pale(r), pale(g), pale(b))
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
	"region":          {"#FFFFFF", "#00A4A6", "#0B6E70", 4},
	"global":          {"#F8FAFC", "#94A3B8", "#475569", 4},
	"plan":            {"#F8FAFC", "#94A3B8", "#475569", 4},
	"aws_vpc":         {"#FCFAFF", "#8C4FFF", "#5B21B6", 0},
	"aws_default_vpc": {"#FCFAFF", "#8C4FFF", "#5B21B6", 0},
	"aws_vpc_module":  {"#FCFAFF", "#8C4FFF", "#5B21B6", 0},
	"public":          {"#F2F8E9", "#7AA116", "#3F6212", 0},
	"private":         {"#EAF6FB", "#147EBA", "#075985", 0},
	"tier":            {"#F1F5F9", "#94A3B8", "#475569", 0},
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
	case n.Type == "aws_default_vpc":
		if lines[0] == "default" || lines[0] == "Default VPC" {
			lines = []string{"Default VPC"}
		} else {
			lines = []string{"Default VPC · " + lines[0]}
		}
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
