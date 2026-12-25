package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// userRow counts one user's jobs in the queue.
type userRow struct {
	name                   string
	jobs, running, pending int
}

// users are the users with jobs in the queue, most jobs first.
func (m Model) users() []userRow {
	at := map[string]int{}
	var out []userRow
	for _, j := range m.jobs {
		i, ok := at[j.User]
		if !ok {
			i = len(out)
			at[j.User] = i
			out = append(out, userRow{name: j.User})
		}
		out[i].jobs++
		switch j.State {
		case "RUNNING":
			out[i].running++
		case "PENDING":
			out[i].pending++
		}
	}
	slices.SortStableFunc(out, func(a, b userRow) int {
		return cmp.Or(cmp.Compare(b.jobs, a.jobs), cmp.Compare(a.name, b.name))
	})
	return out
}

// pickEntry is a line of the user picker: who to show ("" = all users).
type pickEntry struct {
	who, label string
}

// pickEntries are the picker's lines for the shown tab: on Queue, all users
// then each user in the queue; on History, me and all users first, then the
// users in the history and the queue.
func (m Model) pickEntries() []pickEntry {
	us := m.users()
	if m.tab == queueTab {
		out := []pickEntry{{"", fmt.Sprintf("%-16s %s", "all users", summary(m.jobs))}}
		for _, u := range us {
			name := u.name
			if name == m.me {
				name += " (me)"
			}
			out = append(out, pickEntry{u.name, fmt.Sprintf("%-16s %s", name, countText(u.jobs, "job", "jobs")+
				dim.Render(fmt.Sprintf(" · %d running, %d pending", u.running, u.pending)))})
		}
		return out
	}
	finished := map[string]int{}
	for _, j := range m.hist {
		if j.Finished() {
			finished[j.User]++
		}
	}
	label := func(name, note string) string {
		if n := finished[name]; n > 0 {
			note += dim.Render(" · " + countText(n, "finished job", "finished jobs") + " shown")
		}
		return fmt.Sprintf("%-16s %s", name, note)
	}
	var out []pickEntry
	seen := map[string]bool{}
	if m.me != "" {
		out = append(out, pickEntry{m.me, label(m.me, dim.Render("(me)"))})
		seen[m.me] = true
	}
	out = append(out, pickEntry{"", fmt.Sprintf("%-16s", "all users")})
	var others []string
	for name := range finished {
		others = append(others, name)
	}
	for _, u := range us {
		others = append(others, u.name)
	}
	slices.Sort(others)
	for _, name := range slices.Compact(others) {
		if !seen[name] {
			out = append(out, pickEntry{name, label(name, "")})
		}
	}
	return out
}

// who is the shown tab's user filter.
func (m Model) who() string {
	if m.tab == historyTab {
		return m.histWho
	}
	return m.queueWho
}

func (m *Model) setWho(who string) {
	if m.tab == historyTab {
		if who != m.histWho {
			m.histWho = who
			m.refetch(historyTab)
		}
	} else {
		m.queueWho = who
	}
	m.selKey[m.tab], m.selIdx[m.tab], m.top[m.tab] = "", 0, 0
}

func (m Model) openPicker() Model {
	m.picking, m.pick = true, 0
	for k, e := range m.pickEntries() {
		if e.who == m.who() {
			m.pick = k
		}
	}
	return m
}

func (m Model) pickerKey(key string) (tea.Model, tea.Cmd) {
	es := m.pickEntries()
	n := len(es)
	switch key {
	case "q", "esc", "u":
		m.picking = false
	case "down", "j":
		m.pick = min(m.pick+1, n-1)
	case "up", "k":
		m.pick = max(m.pick-1, 0)
	case "home", "g":
		m.pick = 0
	case "end", "G":
		m.pick = n - 1
	case "enter", "space":
		m.picking = false
		if m.pick >= 0 && m.pick < n {
			m.setWho(es[m.pick].who)
		}
		cmd := m.poll()
		return m, cmd
	}
	return m, nil
}

func (m Model) pickerView(rows int) (string, string) {
	es := m.pickEntries()
	start, end := window(0, m.pick, len(es), rows)
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		l := "  " + es[i].label
		if i == m.pick {
			l = selSty.Render("▸ " + padR(ansi.Strip(es[i].label), 64))
		}
		out = append(out, l)
	}
	what := "Show the jobs of"
	if m.tab == historyTab {
		what = "Show the finished jobs of"
	}
	return title.Render(what) + scrollNote(start, end, len(es)), strings.Join(out, "\n")
}
