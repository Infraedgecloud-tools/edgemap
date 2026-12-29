package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/filter"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/parse"
	"github.com/Infraedgecloud-tools/edgemap/internal/plan"
	"github.com/Infraedgecloud-tools/edgemap/internal/render"
	"github.com/Infraedgecloud-tools/edgemap/internal/source"
	"github.com/spf13/cobra"
)

func renderCommand() *cobra.Command {
	var out, format, layout, direction, title, planPath string
	var noIcons bool
	var varFiles []string
	var filters filter.Options
	cmd := &cobra.Command{Use: "render [dir]", Short: "Render static Terraform architecture", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if format != "svg" && format != "d2" {
			return fmt.Errorf("format must be svg or d2")
		}
		if layout != "elk" && layout != "dagre" {
			return fmt.Errorf("layout must be elk or dagre")
		}
		if direction != "auto" && direction != "down" && direction != "right" {
			return fmt.Errorf("direction must be auto, down or right")
		}
		if out == "" {
			out = "diagram." + format
		}
		if filepath.Ext(out) != "."+format {
			return fmt.Errorf("output extension must match --format %s", format)
		}
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}
		if planPath == "" { // a plan can remove everything that a directory held
			if err := parse.Check(dir); err != nil {
				return err
			}
		}
		g, err := graph.BuildWith(cmd.Context(), parse.Terraform{}, dir, graph.Options{VarFiles: varFiles, KeepDisabled: planPath != "" || filters.ShowDisabled})
		if err != nil {
			return err
		}
		options := render.Options{Title: title, Direction: direction}
		if planPath != "" {
			data, err := source.ReadRegularFile(planPath)
			if err != nil {
				return fmt.Errorf("read plan: %w", err)
			}
			changes, err := plan.Read(bytes.NewReader(data))
			if err != nil {
				return err
			}
			if len(changes) == 0 {
				cmd.PrintErrln("warning: plan lists no resource changes; is this terraform show -json output of a plan, not of state?")
			}
			if _, err = plan.Apply(g, changes); err != nil {
				return err
			}
			options.Legend = plan.Legend
		}
		g, note := visible(g, filters)
		if note != "" {
			cmd.PrintErrln("warning:", note)
		}
		options.Colors = plan.Colors(g)
		options.Keys = keys(options.Colors)
		// The SVG compile reads cached local files; the .d2 file people keep or share
		// refers to the public icon URLs instead, so it holds no machine paths.
		portable := options
		if !noIcons {
			portable.Icons = render.IconURLs(g)
		}
		if format == "d2" {
			if direction == "auto" {
				portable.Direction = "down" // nothing is laid out, so there is nothing to compare
			}
			d2, err := render.Emit(g, portable)
			if err != nil {
				return err
			}
			return writeOutputs(cmd, nil, g, output{out, []byte(d2)})
		}
		svg, chosen, warnings, err := drawSVG(cmd.Context(), g, &options, layout, noIcons)
		if err != nil {
			return err
		}
		// Keep the sidecar's icons consistent with what the SVG actually shows.
		for icon := range portable.Icons {
			if options.Icons[icon] == "" {
				delete(portable.Icons, icon)
			}
		}
		portable.Direction = chosen
		sidecar, err := render.Emit(g, portable)
		if err != nil {
			return err
		}
		return writeOutputs(cmd, warnings, g, output{out, svg}, output{strings.TrimSuffix(out, ".svg") + ".d2", []byte(sidecar)})
	}}
	flags := cmd.Flags()
	flags.StringVar(&planPath, "plan", "", "Local terraform show -json plan (never uploaded)")
	flags.StringVar(&out, "out", "", "Output path (default diagram.svg or diagram.d2)")
	flags.StringVar(&format, "format", "svg", "Output format: svg or d2")
	flags.StringVar(&layout, "layout", "elk", "Layout engine: elk or dagre")
	flags.StringVar(&direction, "direction", "auto", "Flow of dependencies: down, right, or auto for whichever is easier to read")
	flags.StringVar(&title, "title", "Terraform architecture", "Diagram title")
	flags.BoolVar(&noIcons, "no-icons", false, "Disable all icon network access")
	flags.BoolVar(&filters.ShowIAM, "show-iam", false, "Draw IAM resources")
	flags.BoolVar(&filters.ShowData, "show-data", false, "Draw data sources")
	flags.BoolVar(&filters.ShowSG, "show-sg", false, "Draw security groups and rules")
	flags.BoolVar(&filters.ShowWiring, "show-wiring", false, "Draw attachments, rules and settings instead of folding them into their owner")
	flags.BoolVar(&filters.ShowRepeats, "show-repeats", false, "Draw identical regions and interchangeable siblings one by one")
	flags.BoolVar(&filters.ShowDisabled, "show-disabled", false, "Draw resources whose count or for_each makes none")
	flags.StringArrayVar(&varFiles, "var-file", nil, "Variable file to apply, as terraform plan -var-file (repeatable)")
	return cmd
}

// visible hides what the filters hide, unless that would leave an empty picture.
func visible(g *graph.Graph, filters filter.Options) (*graph.Graph, string) {
	drawn := filter.Apply(g, filters)
	if len(drawn.Nodes) > 0 {
		return drawn, ""
	}
	filters.ShowIAM, filters.ShowSG = true, true
	if everything := filter.Apply(g, filters); len(everything.Nodes) > 0 {
		return everything, "only IAM and security groups here; drawing them"
	}
	filters.ShowData = true
	if everything := filter.Apply(g, filters); len(everything.Nodes) > 0 {
		return everything, "nothing here creates infrastructure; drawing what it reads"
	}
	return drawn, "no resources to draw"
}

// drawSVG lays out a diagram with icons unless noIcons is set, and falls back to
// plain shapes when they fail. options.Icons is left holding the icons drawn.
func drawSVG(ctx context.Context, g *graph.Graph, options *render.Options, layout string, noIcons bool) ([]byte, string, []string, error) {
	var icons render.IconSet
	var warnings []string
	if !noIcons {
		icons, warnings = render.Icons(ctx, g)
		options.Icons = icons.Files
	}
	svg, chosen, err := render.Best(ctx, g, *options, layout, icons.Dir)
	if err != nil && len(options.Icons) > 0 {
		options.Icons = nil
		warnings = append(warnings, "icon render failed; using plain shapes")
		svg, chosen, err = render.Best(ctx, g, *options, layout, "")
	}
	return svg, chosen, warnings, err
}

// affectedColor outlines what is not changed but depends on something that is.
const affectedColor = "#2563EB"

// keys explains the colours that a diagram uses, and no others.
func keys(colors map[string]string) []render.Key {
	used := map[string]bool{}
	for _, color := range colors {
		used[color] = true
	}
	var out []render.Key
	for _, key := range append(plan.Keys(), render.Key{Color: affectedColor, Text: "affected"}) {
		if used[key.Color] {
			out = append(out, key)
		}
	}
	return out
}

type output struct {
	path string
	data []byte
}

func writeOutputs(cmd *cobra.Command, warnings []string, g *graph.Graph, outputs ...output) error {
	written := make([]string, 0, len(outputs))
	for _, o := range outputs {
		if err := writeOutput(o.path, o.data); err != nil {
			return fmt.Errorf("write %s: %w", o.path, err)
		}
		written = append(written, o.path)
	}
	// The SVG render also replaces the .d2 file beside it; say so on stderr.
	cmd.PrintErrln("wrote", strings.Join(written, " and "))
	for _, warning := range warnings {
		cmd.PrintErrln("warning:", warning)
	}
	if g.Omitted > 0 {
		cmd.PrintErrf("%d switched-off resources left out; --show-disabled draws them\n", g.Omitted)
	}
	if len(g.Warnings) > 0 {
		cmd.PrintErrf("%d static-analysis warnings; run edgemap inspect for details\n", len(g.Warnings))
	}
	return nil
}

// writeOutput replaces path atomically. Errors name the target, not the
// temporary file, and the result is readable like any ordinary output file.
func writeOutput(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".edgemap-*")
	if err != nil {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	// CreateTemp uses 0600; diagrams are meant to be shared, served and committed.
	if err := file.Chmod(0o644); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
