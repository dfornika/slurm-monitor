package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Text layout helpers, as in fleur's TUI (github.com/fleur-cwl/fleur,
// tui/internal/ui, MIT licence).

// truncANSI cuts styled text to n visible cells.
func truncANSI(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	return ansi.Truncate(s, max(0, n-1), "…")
}

// padR fits styled text to exactly w cells, left-aligned.
func padR(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = truncANSI(s, w)
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// padL fits styled text to exactly w cells, right-aligned.
func padL(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = truncANSI(s, w)
	return strings.Repeat(" ", max(0, w-lipgloss.Width(s))) + s
}

// fit makes a pane body exactly n lines of at most w cells, so panes keep
// their size whatever they show (and long lines never wrap).
func fit(s string, n, w int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	for i, l := range lines {
		lines[i] = truncANSI(l, w)
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

// blanks look alike and are one cell wide each: space, no-break space, en
// space, figure space.
var blanks = [4]string{" ", "\u00a0", "\u2002", "\u2007"}

// rowPadding is the blank cell inside each border of a pane's row i, a
// different pair for each of 16 rows. When lines move up or down, Bubble Tea
// recognises them by their text and has the terminal scroll part of the
// screen, which leaves blank or misplaced rows in some terminals; lines that
// differ by row are redrawn instead.
func rowPadding(i int) (left, right string) {
	return blanks[i%4], blanks[i/4%4]
}

// pane draws a rounded box w cells wide around n lines, with ttl set into
// the top border.
func pane(ttl, body string, w, n int) string {
	inner := w - 4
	ttl = truncANSI(ttl, inner-2)
	b := borderSty.Render
	var out strings.Builder
	out.WriteString(b("╭─") + " " + ttl + " " +
		b(strings.Repeat("─", max(0, w-5-lipgloss.Width(ttl)))+"╮") + "\n")
	for i, l := range strings.Split(fit(body, n, inner), "\n") {
		left, right := rowPadding(i)
		out.WriteString(b("│") + left + padR(l, inner) + right + b("│") + "\n")
	}
	out.WriteString(b("╰" + strings.Repeat("─", max(0, w-2)) + "╯"))
	return out.String()
}

// scrollNote is a pane title's "rows 1–20 of 140" when not everything fits.
func scrollNote(start, end, n int) string {
	if end-start >= n {
		return ""
	}
	return dim.Render(fmt.Sprintf(" · %d–%d of %d", start+1, end, n))
}

// window is the rows [start, end) of n to show in h lines, keeping row sel
// in view and moving as little as possible from top.
func window(top, sel, n, h int) (start, end int) {
	if h <= 0 || n == 0 {
		return 0, 0
	}
	start = min(top, max(0, n-h))
	if sel < start {
		start = sel
	}
	if sel >= start+h {
		start = sel - h + 1
	}
	start = max(0, start)
	return start, min(n, start+h)
}

// column is one column of a table: its heading, width, right alignment,
// and its rank (columns with a higher rank go first when space is short).
type column struct {
	name  string
	w     int
	right bool
	rank  int
	flex  bool // takes the room left over
}

// layoutColumns fits cols into width (one space between columns): it drops
// the lowest-ranked fixed columns until the rest fit, then shares what is
// left among the flexible ones.
func layoutColumns(cols []column, width int) []column {
	out := append([]column(nil), cols...)
	need := func(cs []column) int {
		n := len(cs) - 1
		for _, c := range cs {
			n += c.w
		}
		return n
	}
	for need(out) > width {
		drop, rank := -1, 1<<30
		for i, c := range out {
			if !c.flex && c.rank < rank {
				drop, rank = i, c.rank
			}
		}
		if drop < 0 {
			break
		}
		out = append(out[:drop], out[drop+1:]...)
	}
	spare := width - need(out)
	var flex []int
	for i, c := range out {
		if c.flex {
			flex = append(flex, i)
		}
	}
	for k, i := range flex {
		share := spare / (len(flex) - k)
		out[i].w += max(0, share)
		spare -= share
	}
	return out
}

// cells joins one row's cells (by column name) into a line.
func cells(cols []column, vals map[string]string) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		if c.right {
			parts[i] = padL(vals[c.name], c.w)
		} else {
			parts[i] = padR(vals[c.name], c.w)
		}
	}
	return strings.Join(parts, " ")
}

// headings is the column header line.
func headings(cols []column) string {
	vals := map[string]string{}
	for _, c := range cols {
		vals[c.name] = c.name
	}
	return head.Render(cells(cols, vals))
}
