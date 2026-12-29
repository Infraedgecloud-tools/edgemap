package render

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"regexp"
	"strconv"

	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/d2lang/d2/d2graph"
	"github.com/d2lang/d2/d2layouts/d2dagrelayout"
	"github.com/d2lang/d2/d2layouts/d2elklayout"
	"github.com/d2lang/d2/d2lib"
	"github.com/d2lang/d2/d2renderers/d2svg"
	"github.com/d2lang/d2/lib/textmeasure"
)

// spacing is closer than D2's own, which leaves so much room around boxes and
// arrows that the text of a large diagram becomes too small to read.
var spacing = func() d2elklayout.Options {
	options := d2elklayout.DefaultOptions()
	options.NodeSpacing = 40
	options.EdgeNodeSpacing = 20
	*options.EdgeEdgeSpacing = 20
	options.Padding = "[top=24,left=24,bottom=24,right=24]"
	return options
}()

// SVG compiles D2 source and inlines icons. Relative icon references are
// resolved against iconDir.
func SVG(ctx context.Context, input, layout, iconDir string) ([]byte, error) {
	if layout != "elk" && layout != "dagre" {
		return nil, fmt.Errorf("layout must be elk or dagre")
	}
	ruler, err := textmeasure.NewRuler()
	if err != nil {
		return nil, err
	}
	resolver := func(engine string) (d2graph.LayoutGraph, error) {
		switch engine {
		case "elk":
			return func(ctx context.Context, g *d2graph.Graph) error {
				return d2elklayout.Layout(ctx, g, &spacing)
			}, nil
		case "dagre":
			return d2dagrelayout.DefaultLayout, nil
		default:
			return nil, fmt.Errorf("unsupported layout %s", engine)
		}
	}
	padding := int64(40)
	opts := &d2svg.RenderOpts{Pad: &padding}
	diagram, _, err := d2lib.Compile(ctx, input, &d2lib.CompileOptions{Layout: &layout, LayoutResolver: resolver, Ruler: ruler})
	if err != nil {
		return nil, fmt.Errorf("compile D2: %w", err)
	}
	svg, err := d2svg.Render(diagram, opts)
	if err != nil {
		return nil, fmt.Errorf("render SVG: %w", err)
	}
	bundled, err := embedIcons(svg, iconDir)
	if err != nil {
		return nil, fmt.Errorf("bundle local icons: %w", err)
	}
	return bundled, nil
}

var iconReference = regexp.MustCompile(`<image href="([^":]+\.svg)"`)

// embedIcons replaces references to icon files in dir with their content.
func embedIcons(svg []byte, dir string) ([]byte, error) {
	if !iconReference.Match(svg) {
		return svg, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	embedded := map[string][]byte{}
	var failed error
	svg = iconReference.ReplaceAllFunc(svg, func(match []byte) []byte {
		name := string(iconReference.FindSubmatch(match)[1])
		if embedded[name] == nil {
			data, err := root.ReadFile(name)
			if err != nil {
				failed = err
				return match
			}
			embedded[name] = []byte(`<image href="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString(data) + `"`)
		}
		return embedded[name]
	})
	return svg, failed
}

var viewBox = regexp.MustCompile(`viewBox="0 0 (\d+) (\d+)"`)

// Fit returns how far a diagram must shrink to be read whole on a 16:10 screen:
// 1 needs no shrinking, and smaller is worse.
func Fit(svg []byte) float64 {
	size := viewBox.FindSubmatch(svg)
	if size == nil {
		return 0
	}
	width, _ := strconv.ParseFloat(string(size[1]), 64)
	height, _ := strconv.ParseFloat(string(size[2]), 64)
	return min(1, 1600/max(width, 1), 1000/max(height, 1))
}

// Best lays the graph out in the requested direction, or for "auto" in whichever
// of the two is easier to read. It returns the SVG and the direction used.
func Best(ctx context.Context, g *graph.Graph, options Options, layout, iconDir string) ([]byte, string, error) {
	directions := []string{options.Direction}
	if options.Direction == "auto" {
		directions = []string{"down", "right"}
	}
	options.layout = layout
	var best []byte
	chosen := ""
	for _, direction := range directions {
		options.Direction = direction
		source, err := Emit(g, options)
		if err != nil {
			return nil, "", err
		}
		svg, err := SVG(ctx, source, layout, iconDir)
		if err != nil {
			return nil, "", err
		}
		// Down is the familiar shape, so right has to be clearly better.
		if best == nil || Fit(svg) > 1.1*Fit(best) {
			best, chosen = svg, direction
		}
	}
	return best, chosen, nil
}
