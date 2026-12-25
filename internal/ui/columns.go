package ui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/cache"
)

// column is one column of a table: its heading, width, right alignment,
// and its rank (columns with a higher rank stay when space is short).
type column struct {
	name  string
	w     int
	right bool
	rank  int
	flex  bool // takes the room left over (the job name)
	mid   bool // cut in the middle, keeping the start and the end
}

// minW is the narrowest a column can be made.
func (c column) minW() int { return max(3, min(len(c.name), 5)) }

// need is the cells cols take, with a space between columns.
func need(cs []column) int {
	n := len(cs) - 1
	for _, c := range cs {
		n += c.w
	}
	return n
}

// layoutColumns fits cols into width. Widths the user set (set, by column
// name) are kept, and those columns stay; otherwise the lowest-ranked
// fixed columns go until the rest fit. What is left goes to the flexible
// columns the user has not sized, or else to the last column. When the
// user's widths cannot fit, they are set aside.
func layoutColumns(cols []column, width int, set map[string]int) []column {
	out := make([]column, 0, len(cols))
	for _, c := range cols {
		if w := set[c.name]; w > 0 {
			c.w, c.flex, c.rank = w, false, 1<<20
		}
		out = append(out, c)
	}
	for need(out) > width {
		drop, rank := -1, 1<<20
		for i, c := range out {
			if !c.flex && c.rank < rank {
				drop, rank = i, c.rank
			}
		}
		if drop < 0 {
			if len(set) > 0 {
				return layoutColumns(cols, width, nil)
			}
			break
		}
		out = append(out[:drop], out[drop+1:]...)
	}
	spare := max(0, width-need(out))
	var flex []int
	for i, c := range out {
		if c.flex {
			flex = append(flex, i)
		}
	}
	if len(flex) == 0 && len(out) > 0 {
		flex = []int{len(out) - 1}
	}
	for k, i := range flex {
		share := spare / (len(flex) - k)
		out[i].w += share
		spare -= share
	}
	return out
}

// midTrunc cuts plain text to w cells in the middle: nf-THRESHOLD_R…(BC26-S0412).
func midTrunc(s string, w int) string {
	if ansi.StringWidth(s) <= w || w < 5 {
		return s
	}
	r := []rune(s)
	head := (w - 1) / 2
	tail := w - 1 - head
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

// cells joins one row's cells (by column name) into a line.
func cells(cols []column, vals map[string]string) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		v := vals[c.name]
		if c.mid {
			v = midTrunc(v, c.w)
		}
		if c.right {
			parts[i] = padL(v, c.w)
		} else {
			parts[i] = padR(v, c.w)
		}
	}
	return strings.Join(parts, " ")
}

// headings is the column header line, with the column under the column
// cursor (cur, -1 for none) marked.
func headings(cols []column, cur int) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		h := padR(c.name, c.w)
		if c.right {
			h = padL(c.name, c.w)
		}
		if i == cur {
			parts[i] = tabOn.Render(h)
		} else {
			parts[i] = head.Render(h)
		}
	}
	return strings.Join(parts, head.Render(" "))
}

// colDefs are tab t's columns. History leaves out CPU TIME and MAXRSS
// where the cluster records no usage.
func (m Model) colDefs(t tab) []column {
	switch t {
	case queueTab:
		return queueColumns
	case nodesTab:
		if !m.loadMeter {
			return nodeColumns
		}
		cols := slices.Clone(nodeColumns)
		for i := range cols {
			if cols[i].name == "LOAD" {
				cols[i].w = loadMeterW + 6
			}
		}
		return cols
	case historyTab:
		if m.usage == usageNone {
			var out []column
			for _, c := range histColumns {
				if c.name != "CPU TIME" && c.name != "MAXRSS" {
					out = append(out, c)
				}
			}
			return out
		}
		return histColumns
	case effTab:
		if m.effProc != "" {
			return effTaskColumns
		}
		return effColumns
	}
	return prioColumns
}

// tableWidth is the width of a table: the pane less its borders.
func (m Model) tableWidth() int { return m.width - 4 }

// columns are tab t's columns as laid out now.
func (m Model) columns(t tab) []column {
	return layoutColumns(m.colDefs(t), m.tableWidth(), m.colW[t])
}

// curCol is the column cursor's index among the shown columns, or -1.
func (m Model) curCol(t tab) int {
	if !m.colMode || t != m.tab {
		return -1
	}
	return min(m.colCur[t], len(m.columns(t))-1)
}

// resize makes column `name` of tab t d cells wider (narrower for d < 0),
// keeping the table's width: room is taken from the unsized flexible
// column, then from the columns to its right (rightmost first), then from
// those to its left; room given back goes to the flexible column, or the
// last one. Widths are kept by column name, as set by the user.
func (m *Model) resize(t tab, name string, d int) {
	cols := m.columns(t)
	at := -1
	for i, c := range cols {
		if c.name == name {
			at = i
		}
	}
	if at < 0 || d == 0 {
		return
	}
	set := map[string]int{}
	for k, v := range m.colW[t] {
		set[k] = v
	}
	if d < 0 {
		set[name] = max(cols[at].minW(), cols[at].w+d)
		m.colW[t], m.fit[t] = set, false
		return
	}
	order := []int{}
	for i, c := range cols {
		if c.flex && i != at {
			order = append(order, i)
		}
	}
	for i := len(cols) - 1; i > at; i-- {
		if !cols[i].flex {
			order = append(order, i)
		}
	}
	for i := at - 1; i >= 0; i-- {
		if !cols[i].flex {
			order = append(order, i)
		}
	}
	got := 0
	for _, i := range order {
		if got == d {
			break
		}
		give := min(d-got, cols[i].w-cols[i].minW())
		if give <= 0 {
			continue
		}
		set[cols[i].name] = cols[i].w - give
		got += give
	}
	if got == 0 {
		return
	}
	set[name] = cols[at].w + got
	m.colW[t], m.fit[t] = set, false
}

// autoFit sizes tab t's columns to what they hold now (headings included,
// at most 60 cells), the flexible column taking what is left; columns that
// still do not fit keep their usual width.
func (m *Model) autoFit(t tab) {
	defs := m.colDefs(t)
	natural := map[string]int{}
	for _, c := range defs {
		natural[c.name] = len(c.name)
	}
	for _, vals := range m.rowValues(t) {
		for k, v := range vals {
			natural[k] = min(60, max(natural[k], ansi.StringWidth(v)))
		}
	}
	set := map[string]int{}
	for _, c := range defs {
		if !c.flex {
			set[c.name] = max(c.minW(), natural[c.name])
		}
	}
	width := m.tableWidth()
	// what the flexible columns would be left with
	left := func() int {
		cols := layoutColumns(defs, width, set)
		n := 0
		for _, c := range cols {
			if c.flex {
				n += c.w
			}
		}
		return n
	}
	// keep the job name readable: give back the widest columns' room
	for _, c := range defs {
		if c.flex && natural[c.name] > 0 {
			for left() < min(natural[c.name], 24) {
				widest, w := "", 0
				for k, v := range set {
					if def := defWidth(defs, k); v > def && v-def > w {
						widest, w = k, v-def
					}
				}
				if widest == "" {
					break
				}
				set[widest] = defWidth(defs, widest)
			}
		}
	}
	m.colW[t], m.fit[t] = set, true
}

func defWidth(defs []column, name string) int {
	for _, c := range defs {
		if c.name == name {
			return c.w
		}
	}
	return 0
}

// rowValues are the plain text of the shown rows of tab t, by column.
func (m Model) rowValues(t tab) []map[string]string {
	var out []map[string]string
	switch t {
	case queueTab:
		for _, j := range m.shownJobs() {
			out = append(out, jobVals(j))
		}
	case nodesTab:
		for _, n := range m.shownNodes() {
			out = append(out, m.nodeVals(n))
		}
	case historyTab:
		for _, j := range m.shownHist() {
			out = append(out, histVals(j))
		}
	case effTab:
		switch rows := m.memo(effTab).rows.(type) {
		case []procStat:
			for _, p := range rows {
				out = append(out, effVals(p))
			}
		case []cache.Task:
			for _, t := range rows {
				out = append(out, effTaskVals(t))
			}
		}
	case priorityTab:
		byID := m.jobByID()
		for _, p := range m.shownPrios() {
			out = append(out, prioVals(p, byID[p.ID]))
		}
	}
	return out
}
