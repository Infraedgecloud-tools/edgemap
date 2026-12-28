package impact

import (
	"fmt"
	"strings"
)

// Node returns the graph node that stands for a changed resource, if any.
func (c Changed) Node() string { return c.node }

// Text renders the report for a terminal.
func (r *Report) Text() string {
	var out strings.Builder
	verb := "change"
	if r.Summary.Changed == 1 {
		verb = "changes"
	}
	if r.Basis == "what-if" {
		verb = "would change"
	}
	fmt.Fprintf(&out, "%s %s.", quantity(r.Summary.Changed, "resource"), verb)
	switch n, unplanned := r.Summary.Affected, r.Summary.Unplanned; {
	case n == 0:
		out.WriteString(" No other resource was found to depend on that.\n")
	case unplanned == n:
		fmt.Fprintf(&out, " %s not in the change but depend%s on it.\n", quantity(n, "more")+is(n), s(n))
	default:
		fmt.Fprintf(&out, " %s on what changes, %d of them not in the change.\n", quantity(n, "resource")+" depend"+s(n), unplanned)
	}
	labels := 0
	for _, c := range r.Changed {
		if c.Effect == Labels {
			labels++
		}
	}
	if len(r.Changed) > labels {
		out.WriteString("\nChanged\n")
	}
	for _, c := range r.Changed {
		if c.Effect == Labels {
			continue
		}
		detail := ""
		if c.Effect == StateOnly {
			detail = " (infrastructure stays)"
		} else if len(c.Attributes) > 0 {
			detail = " (" + few(c.Attributes, 5) + ")"
			if c.Action == "replace" {
				detail = " (forced by " + few(c.Attributes, 5) + ")"
			}
		}
		reach := "nothing that stays depends on it"
		switch {
		case !c.Found:
			reach = "reach unknown"
		case c.Effect == StateOnly:
			reach = "no effect on others"
		case c.Reaches > 0:
			reach = fmt.Sprintf("reaches %d", c.Reaches)
		}
		fmt.Fprintf(&out, "  %-8s %s%s: %s\n", c.Action, c.Address, detail, reach)
	}
	if labels > 0 {
		fmt.Fprintf(&out, "\nTags only: %s. Tags are taken to have no effect on others; anything that finds resources by tag is not checked.\n", quantity(labels, "resource"))
	}
	if len(r.Affected) > 0 {
		out.WriteString("\nAffected, nearest first\n")
	}
	for _, a := range r.Affected {
		note := ""
		if a.Changing {
			note = " (also changes itself)"
		}
		fmt.Fprintf(&out, "  %s%s\n      via %s\n", a.Address, note, strings.Join(a.Path[:len(a.Path)-1], " > "))
	}
	if len(r.Gaps) > 0 {
		out.WriteString("\nNot certain\n")
	}
	for _, gap := range r.Gaps {
		fmt.Fprintf(&out, "  %s\n", gap)
	}
	return out.String()
}

func quantity(n int, noun string) string {
	if n != 1 && noun != "more" {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func is(n int) string {
	if n == 1 {
		return " is"
	}
	return " are"
}

func s(n int) string {
	if n == 1 {
		return "s"
	}
	return ""
}

func few(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:limit], ", "), len(names)-limit)
}
