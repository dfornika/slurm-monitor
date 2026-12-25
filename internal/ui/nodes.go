package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// natural compares names with their numbers as numbers: node2 < node10.
func natural(a, b string) int {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da > 0 && db > 0 {
			na, _ := strconv.ParseUint(a[:da], 10, 64)
			nb, _ := strconv.ParseUint(b[:db], 10, 64)
			if c := cmp.Compare(na, nb); c != 0 {
				return c
			}
			a, b = a[da:], b[db:]
			continue
		}
		if c := cmp.Compare(a[0], b[0]); c != 0 {
			return c
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Compare(len(a), len(b))
}

func digits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// nodeStateOrder ranks node states for the state sort: trouble first.
func nodeStateOrder(base string) int {
	switch nodeKind(base) {
	case "bad":
		return 0
	case "warn":
		return 1
	case "full":
		return 2
	case "busy":
		return 3
	case "ok":
		return 4
	}
	return 5
}

func cpuUse(n slurm.Node) float64 {
	if n.CPUsTotal == 0 {
		return 0
	}
	return float64(n.CPUsAlloc) / float64(n.CPUsTotal)
}

var nodeSorts = []struct {
	name string
	cmp  func(a, b slurm.Node) int
}{
	{"name", func(a, b slurm.Node) int { return natural(a.Name, b.Name) }},
	{"state", func(a, b slurm.Node) int {
		return cmp.Or(cmp.Compare(nodeStateOrder(a.BaseState()), nodeStateOrder(b.BaseState())), natural(a.Name, b.Name))
	}},
	{"CPUs in use", func(a, b slurm.Node) int {
		return cmp.Or(cmp.Compare(cpuUse(b), cpuUse(a)), natural(a.Name, b.Name))
	}},
	{"load", func(a, b slurm.Node) int { return cmp.Or(cmp.Compare(b.Load, a.Load), natural(a.Name, b.Name)) }},
}

func (m Model) computeNodes() []slurm.Node {
	var out []slurm.Node
	for _, n := range m.nodes {
		if matches(m.query, n.Name, n.State, strings.Join(n.Partitions, ","), n.Gres, n.Features, n.Reason) {
			out = append(out, n)
		}
	}
	slices.SortStableFunc(out, nodeSorts[m.sorts[nodesTab]].cmp)
	return out
}

// nodeSummary counts nodes by state (in the state sort's order) and CPUs in
// use over all of them.
func nodeSummary(nodes []slurm.Node) string {
	count := map[string]int{}
	var states []string
	alloc, total := 0, 0
	for _, n := range nodes {
		b := n.BaseState()
		if count[b] == 0 {
			states = append(states, b)
		}
		count[b]++
		alloc += n.CPUsAlloc
		total += n.CPUsTotal
	}
	slices.SortStableFunc(states, func(a, b string) int {
		return cmp.Or(cmp.Compare(nodeStateOrder(a), nodeStateOrder(b)), cmp.Compare(a, b))
	})
	parts := make([]string, len(states))
	for i, s := range states {
		parts[i] = colored(nodeKind(s), fmt.Sprintf("%d %s", count[s], s))
	}
	out := countText(len(nodes), "node", "nodes")
	if len(parts) > 0 {
		out += " (" + strings.Join(parts, ", ") + ")"
	}
	if total > 0 {
		out += dim.Render(fmt.Sprintf(" · CPUs %d/%d in use", alloc, total))
	}
	return out
}

// mem is a size in MB as 500M, 251G or 1.9T.
func mem(mb int64) string {
	switch {
	case mb < 0:
		return "?"
	case mb < 1024:
		return fmt.Sprintf("%dM", mb)
	case mb < 1024*1024:
		return fmt.Sprintf("%dG", mb/1024)
	}
	return fmt.Sprintf("%.1fT", float64(mb)/(1024*1024))
}

// meter is a bar w cells wide, filled for used/total.
func meter(used, total, w int, kind string) string {
	if total <= 0 || w <= 0 {
		return trackSty.Render(strings.Repeat("─", max(0, w)))
	}
	n := min(w, (used*w+total-1)/total) // a little use still shows
	return colored(kind, strings.Repeat("━", n)) + trackSty.Render(strings.Repeat("─", w-n))
}

// nodeVals are a node's cells, as plain text (the CPU meter aside).
func nodeVals(n slurm.Node) map[string]string {
	load := "-"
	if n.Load >= 0 {
		load = fmt.Sprintf("%.1f", n.Load)
	}
	memory := mem(n.MemoryMB)
	if n.AllocMemMB > 0 {
		memory = mem(n.AllocMemMB) + "/" + memory
	}
	return map[string]string{
		"NODE": n.Name, "STATE": n.State, "CPUS": fmt.Sprintf("%d/%d", n.CPUsAlloc, n.CPUsTotal),
		"LOAD": load, "MEMORY": memory, "PARTITIONS": strings.Join(n.Partitions, ","),
		"GRES": n.Gres, "REASON": n.Reason,
	}
}

// meterPlain is meter without colours, for the selected row.
func meterPlain(used, total, w int) string {
	n := 0
	if total > 0 {
		n = min(w, (used*w+total-1)/total)
	}
	return strings.Repeat("━", n) + strings.Repeat("─", w-n)
}

var nodeColumns = []column{
	{name: "NODE", w: 12, rank: 100},
	{name: "STATE", w: 11, rank: 95},
	{name: "CPUS", w: 9, right: true, rank: 90},
	{name: "", w: 10, rank: 50}, // the CPU meter
	{name: "LOAD", w: 6, right: true, rank: 80},
	{name: "MEMORY", w: 11, right: true, rank: 70},
	{name: "PARTITIONS", w: 14, rank: 60},
	{name: "GRES", w: 12, rank: 40},
	{name: "REASON", w: 12, flex: true},
}

func (m Model) nodesView(width, rows int) (string, string) {
	nodes := m.shownNodes()
	ttl := title.Render("Nodes") + "  " + nodeSummary(nodes) + dim.Render(" · sort: "+nodeSorts[m.sorts[nodesTab]].name)
	if m.query != "" {
		ttl += dim.Render(" · filter: ") + accentSty.Render(m.query)
	}
	cols := m.columns(nodesTab)
	sel := m.cursor()
	start, end := window(m.top[nodesTab], sel, len(nodes), rows)
	ttl += scrollNote(start, end, len(nodes))

	lines := []string{headings(cols, m.curCol(nodesTab))}
	for i := start; i < end; i++ {
		n := nodes[i]
		kind := nodeKind(n.BaseState())
		vals := nodeVals(n)
		if i == sel {
			vals[""] = meterPlain(n.CPUsAlloc, n.CPUsTotal, 10)
			lines = append(lines, selSty.Render(padR(cells(cols, vals), width)))
			continue
		}
		vals["STATE"] = colored(kind, n.State)
		vals[""] = meter(n.CPUsAlloc, n.CPUsTotal, 10, "busy")
		vals["REASON"] = dim.Render(n.Reason)
		lines = append(lines, cells(cols, vals))
	}
	if len(nodes) == 0 {
		lines = append(lines, dim.Render(m.emptyNote(nodesTab)))
	}
	return ttl, strings.Join(lines, "\n")
}
