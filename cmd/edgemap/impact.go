package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/filter"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/impact"
	"github.com/Infraedgecloud-tools/edgemap/internal/parse"
	"github.com/Infraedgecloud-tools/edgemap/internal/plan"
	"github.com/Infraedgecloud-tools/edgemap/internal/render"
	"github.com/Infraedgecloud-tools/edgemap/internal/source"
	"github.com/spf13/cobra"
)

func impactCommand() *cobra.Command {
	var planPath, base, format, out, title string
	var changes, varFiles []string
	cmd := &cobra.Command{Use: "impact [dir]", Short: "Show what depends on a change", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if format != "text" && format != "json" {
			return fmt.Errorf("format must be text or json")
		}
		if (planPath == "") == (len(changes) == 0) {
			return fmt.Errorf("give either --plan or --change")
		}
		if out != "" && filepath.Ext(out) != ".svg" {
			return fmt.Errorf("--svg must name an .svg file")
		}
		dir := "."
		if len(args) > 0 {
			dir = args[0]
		}
		options := graph.Options{VarFiles: varFiles, KeepDisabled: true}
		g, err := graph.BuildWith(cmd.Context(), parse.Terraform{}, dir, options)
		if err != nil {
			return err
		}
		if base != "" {
			before, err := graph.BuildWith(cmd.Context(), parse.Terraform{}, base, options)
			if err != nil {
				return fmt.Errorf("read --base: %w", err)
			}
			impact.Merge(g, before)
		}
		var report *impact.Report
		var planned []plan.Change
		if planPath != "" {
			data, err := source.ReadRegularFile(planPath)
			if err != nil {
				return fmt.Errorf("read plan: %w", err)
			}
			details, err := plan.ReadDetails(bytes.NewReader(data))
			if err != nil {
				return err
			}
			if len(details.Changes) == 0 {
				cmd.PrintErrln("warning: plan lists no resource changes; is this terraform show -json output of a plan, not of state?")
			}
			for _, detail := range details.Changes {
				planned = append(planned, detail.Change)
			}
			report, err = impact.FromPlan(g, details)
			if err != nil {
				return err
			}
		} else if report, err = impact.WhatIf(g, changes); err != nil {
			return err
		}
		info, ok := debug.ReadBuildInfo()
		report.SchemaVersion, report.Tool, report.ToolVersion = impact.SchemaVersion, "edgemap", buildVersion(version, info, ok)
		if out != "" {
			if err := drawImpact(cmd, g, report, planned, title, out); err != nil {
				return err
			}
		}
		if format == "json" {
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetEscapeHTML(false)
			encoder.SetIndent("", "  ")
			return encoder.Encode(report)
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), report.Text())
		return err
	}}
	flags := cmd.Flags()
	flags.StringVar(&planPath, "plan", "", "Local terraform show -json plan (never uploaded)")
	flags.StringArrayVar(&changes, "change", nil, "Resource address to suppose changed, instead of a plan (repeatable)")
	flags.StringVar(&base, "base", "", "Directory with the configuration before the change, to trace what a removed resource was used by")
	flags.StringVar(&format, "format", "text", "Output format: text or json")
	flags.StringVar(&out, "svg", "", "Also draw the change and what it reaches to this file")
	flags.StringVar(&title, "title", "Change impact", "Diagram title")
	flags.StringArrayVar(&varFiles, "var-file", nil, "Variable file to apply, as terraform plan -var-file (repeatable)")
	return cmd
}

const (
	affectedColor = "#2563EB"
	impactLegend  = "Red: destroy or replace · amber: change · green: create · blue: not changed, but depends on something that is. Resources outside the change's reach are left out."
)

// drawImpact draws the changed resources and what they reach, and nothing else.
func drawImpact(cmd *cobra.Command, g *graph.Graph, report *impact.Report, planned []plan.Change, title, out string) error {
	shown := report.Shown()
	if len(shown) == 0 {
		cmd.PrintErrln("nothing to draw: no change reaches anything in the configuration;", out, "was not written")
		return nil
	}
	if len(planned) > 0 {
		if _, err := plan.Apply(g, planned); err != nil {
			return err
		}
	} else {
		for _, c := range report.Changed {
			if n := g.Nodes[c.Node()]; n != nil {
				n.Change = "update"
			}
		}
	}
	for _, c := range report.Changed {
		if n := g.Nodes[c.Node()]; n != nil && c.Effect == impact.Labels {
			n.Change = "" // new tags are not what the reader is looking for
		}
	}
	for _, a := range report.Affected {
		if a.Changing {
			continue
		}
		n := g.Nodes[a.Address]
		n.Change = ""
		n.Badge = append(n.Badge, "affected")
	}
	drawn := filter.Apply(g, filter.Options{ShowIAM: true, ShowSG: true, ShowData: true, Only: shown})
	options := render.Options{Title: title, Legend: impactLegend, Colors: plan.Colors(drawn), Direction: "auto"}
	affected := map[string]bool{}
	for _, a := range report.Affected {
		affected[a.Address] = !a.Changing
	}
	for id, n := range drawn.Nodes {
		if options.Colors[id] == "" && (affected[id] || anyOf(n.Folded, affected)) {
			options.Colors[id] = affectedColor
		}
	}
	svg, _, err := render.Best(cmd.Context(), drawn, options, "elk", "")
	if err != nil {
		return err
	}
	if err := writeOutput(out, svg); err != nil {
		return fmt.Errorf("write %s: %w", out, err)
	}
	cmd.PrintErrln(strings.Join([]string{"wrote", out}, " "))
	return nil
}

func anyOf(ids []string, set map[string]bool) bool {
	for _, id := range ids {
		if set[id] {
			return true
		}
	}
	return false
}
