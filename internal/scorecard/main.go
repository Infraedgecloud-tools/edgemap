// Command scorecard renders a pinned corpus of public Terraform projects and
// measures how readable the diagrams are. It is a development tool, not part of
// the released binary. See docs/quality-loop.md.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Infraedgecloud-tools/edgemap/internal/catalog"
	"github.com/Infraedgecloud-tools/edgemap/internal/filter"
	"github.com/Infraedgecloud-tools/edgemap/internal/graph"
	"github.com/Infraedgecloud-tools/edgemap/internal/parse"
	"github.com/Infraedgecloud-tools/edgemap/internal/render"
)

//go:embed corpus.json
var corpusJSON []byte

type project struct {
	Name    string `json:"name"`
	Repo    string `json:"repo"`
	Commit  string `json:"commit"`
	Dir     string `json:"dir"`
	Holdout bool   `json:"holdout"`
}

// Row is the measurement of one diagram.
type Row struct {
	Name    string `json:"name"`
	Holdout bool   `json:"holdout,omitempty"`
	// Declared counts configuration nodes before display filtering, data sources excluded.
	Declared int `json:"declared"`
	Boxes    int `json:"boxes"`
	Arrows   int `json:"arrows"`
	Width    int `json:"width"`
	Height   int `json:"height"`
	// TextPx is the size of a 16px label once the diagram is fitted to a 1600x1000 screen.
	TextPx float64 `json:"text_px"`
	// Ambiguous counts boxes whose whole label is shared with another box.
	Ambiguous int `json:"ambiguous"`
	// Unknown counts boxes of AWS types that the catalog does not describe.
	Unknown int     `json:"unknown"`
	Score   float64 `json:"score"`
}

func main() {
	cache := flag.String("cache", filepath.Join(os.TempDir(), "edgemap-corpus"), "Directory for the corpus checkouts")
	out := flag.String("out", "", "Write each SVG and an index.html contact sheet to this directory")
	baseline := flag.String("baseline", "docs/scorecard.json", "Committed results to compare with")
	write := flag.Bool("write", false, "Replace the committed results")
	icons := flag.Bool("icons", false, "Fetch icons, as a default render does")
	flag.Parse()
	if err := run(*cache, *out, *baseline, *write, *icons); err != nil {
		fmt.Fprintln(os.Stderr, "scorecard:", err)
		os.Exit(1)
	}
}

func run(cache, out, baseline string, write, icons bool) error {
	var projects []project
	if err := json.Unmarshal(corpusJSON, &projects); err != nil {
		return err
	}
	previous := map[string]Row{}
	if data, err := os.ReadFile(baseline); err == nil { // #nosec G304 -- developer-chosen path.
		var rows []Row
		if err := json.Unmarshal(data, &rows); err != nil {
			return fmt.Errorf("read baseline: %w", err)
		}
		for _, row := range rows {
			previous[row.Name] = row
		}
	} else if !write {
		return fmt.Errorf("read baseline: %w", err)
	}
	var rows []Row
	var sheet strings.Builder
	sheet.WriteString("<!doctype html><meta charset=utf-8><title>EdgeMap corpus</title><style>body{font:16px system-ui;margin:2rem}img{max-width:100%;max-height:90vh;border:1px solid #ccd}</style>")
	for _, p := range projects {
		root, err := checkout(cache, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		row, svg, err := measure(filepath.Join(root, p.Dir), icons)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		row.Name, row.Holdout = p.Name, p.Holdout
		rows = append(rows, row)
		if out != "" {
			if err := os.MkdirAll(out, 0o750); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(out, p.Name+".svg"), svg, 0o600); err != nil {
				return err
			}
			fmt.Fprintf(&sheet, "<h2>%s · %.0f</h2><a href=%q><img src=%q loading=lazy></a>\n", p.Name, row.Score, p.Name+".svg", p.Name+".svg")
		}
	}
	if out != "" {
		if err := os.WriteFile(filepath.Join(out, "index.html"), []byte(sheet.String()), 0o600); err != nil {
			return err
		}
	}
	regressed := report(rows, previous)
	if icons {
		if write {
			return fmt.Errorf("the committed results are measured without -icons")
		}
		return nil // icons take space, so these scores do not compare
	}
	if write {
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(baseline, append(data, '\n'), 0o600)
	}
	if len(regressed) > 0 {
		return fmt.Errorf("score fell on %s; fix it, or explain it and run with -write", strings.Join(regressed, ", "))
	}
	return nil
}

func report(rows []Row, previous map[string]Row) []string {
	var regressed []string
	sums := map[bool][3]float64{}
	fmt.Println("| Project | Declared | Boxes | Arrows | Canvas | Text px | Ambiguous | Unknown | Score | Was |")
	fmt.Println("| --- | --: | --: | --: | --: | --: | --: | --: | --: | --: |")
	for _, row := range rows {
		was := "new"
		old, known := previous[row.Name]
		if known {
			was = fmt.Sprintf("%.0f", old.Score)
			// Layout rounding differs slightly by platform; one point is noise.
			if row.Score < old.Score-1 {
				regressed = append(regressed, row.Name)
			}
		} else {
			old.Score = row.Score // a new project does not change the mean
		}
		name := row.Name
		if row.Holdout {
			name += " (held out)"
		}
		fmt.Printf("| %s | %d | %d | %d | %d×%d | %.1f | %d | %d | %.0f | %s |\n", name, row.Declared, row.Boxes, row.Arrows, row.Width, row.Height, row.TextPx, row.Ambiguous, row.Unknown, row.Score, was)
		sum := sums[row.Holdout]
		sum[0] += row.Score
		sum[1] += old.Score
		sum[2]++
		sums[row.Holdout] = sum
	}
	for _, holdout := range []bool{false, true} {
		sum := sums[holdout]
		label := "tuned on"
		if holdout {
			label = "held out"
		}
		fmt.Printf("\nMean, %s: %.1f (was %.1f)\n", label, sum[0]/sum[2], sum[1]/sum[2])
	}
	return regressed
}

// checkout fetches one pinned commit. The files are only ever parsed.
func checkout(cache string, p project) (string, error) {
	dir := filepath.Join(cache, strings.ReplaceAll(p.Repo, "/", "_"))
	git := func(args ...string) error {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.symlinks=false", "-c", "core.hooksPath=/dev/null"}, args...)...) // #nosec G204 -- fixed commands and pinned corpus entries.
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_LFS_SKIP_SMUDGE=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, output)
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); os.IsNotExist(err) {
		if err := git("init", "-q"); err != nil {
			return "", err
		}
	}
	if git("cat-file", "-e", p.Commit+"^{commit}") != nil {
		if err := git("fetch", "-q", "--depth", "1", "https://github.com/"+p.Repo, p.Commit); err != nil {
			return "", err
		}
	}
	return dir, git("checkout", "-q", "--force", "--detach", p.Commit)
}

var (
	viewBox = regexp.MustCompile(`viewBox="0 0 (\d+) (\d+)"`)
	d2Node  = regexp.MustCompile(`(?m)^(n[0-9a-f]+(?:\.n[0-9a-f]+)*): (".*") \{$`)
)

func measure(dir string, icons bool) (Row, []byte, error) {
	ctx := context.Background()
	g, err := graph.Build(ctx, parse.Terraform{}, dir)
	if err != nil {
		return Row{}, nil, err
	}
	row := Row{}
	for _, n := range g.Nodes {
		if !n.Data && !graph.Synthetic(n.Type) {
			row.Declared++
		}
	}
	drawn := filter.Apply(g, filter.Options{})
	// The score must never improve because something quietly vanished.
	if lost := filter.Lost(g, drawn); len(lost) > 0 {
		return Row{}, nil, fmt.Errorf("the diagram loses %s", strings.Join(lost, ", "))
	}
	options := render.Options{Title: "Terraform architecture", Direction: "auto"}
	iconDir := ""
	if icons {
		set, _ := render.Icons(ctx, drawn)
		options.Icons, iconDir = set.Files, set.Dir
	}
	svg, direction, err := render.Best(ctx, drawn, options, "elk", iconDir)
	if err != nil {
		return Row{}, nil, err
	}
	options.Direction = direction
	source, err := render.Emit(drawn, options)
	if err != nil {
		return Row{}, nil, err
	}
	row.Arrows = len(drawn.Edges)
	for _, n := range drawn.Nodes {
		if _, known := catalog.Lookup(n.Type); !known && strings.HasPrefix(n.Type, "aws_") && !n.Group {
			row.Unknown++
		}
	}
	size := viewBox.FindSubmatch(svg)
	if size == nil {
		return Row{}, nil, fmt.Errorf("SVG has no viewBox")
	}
	row.Width, _ = strconv.Atoi(string(size[1]))
	row.Height, _ = strconv.Atoi(string(size[2]))
	row.Boxes, row.Ambiguous = labels(source)
	row.TextPx = round(16 * math.Min(1, math.Min(1600/float64(row.Width), 1000/float64(row.Height))))
	row.Score = round(score(row))
	return row, svg, nil
}

// labels counts leaf boxes, and those whose label does not identify them. It
// reads the D2 text so that it judges what a reader sees, not the model.
func labels(source string) (boxes, ambiguous int) {
	nodes := d2Node.FindAllStringSubmatch(source, -1)
	parents := map[string]bool{}
	for _, n := range nodes {
		if i := strings.LastIndex(n[1], "."); i >= 0 {
			parents[n[1][:i]] = true
		}
	}
	seen := map[string]int{}
	for _, n := range nodes {
		if !parents[n[1]] {
			boxes++
			seen[n[2]]++
		}
	}
	for _, count := range seen {
		if count > 1 {
			ambiguous += count
		}
	}
	return boxes, ambiguous
}

// score is out of 100: half for text that can be read when the diagram fits a
// screen (10px and above is full marks), 30 for labels that identify their box,
// 20 for knowing what each resource is.
func score(r Row) float64 {
	share := func(n int) float64 { return 1 - float64(n)/math.Max(1, float64(r.Boxes)) }
	return 50*math.Min(1, r.TextPx/10) + 30*share(r.Ambiguous) + 20*share(r.Unknown)
}

func round(v float64) float64 { return math.Round(v*10) / 10 }
