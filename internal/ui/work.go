package ui

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dfornika/slurm-monitor/internal/nftrace"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// A job's work dir: what is in it, and for a Nextflow task (a work dir
// with a .command.run), what Nextflow's files in it say. Only read, never
// written.

// workInfo is what a look at a job's work dir found.
type workInfo struct {
	dir     string // the dir listed: the work dir, or a dir in it
	at      time.Time
	err     string
	entries []slurm.Entry

	nf        bool   // a Nextflow task's work dir (or nextflow = "on")
	name      string // Nextflow's name for the task: PROCESS (tag)
	container string
	exit      string        // .exitcode, "" while running
	trace     *nftrace.Task // .command.trace, written when the task ends
	reqCPUs   int           // from .command.run's #SBATCH lines; -1 unknown
	reqMem    int64
}

type workMsg struct {
	id   string
	info workInfo
}

// maxEntries caps a listing (a plain job's work dir may be a big project dir).
const maxEntries = 2000

func (m Model) fetchWork() tea.Cmd {
	d := m.detail
	id, wd, sub, mode, files := d.id, d.rec.Get("WorkDir"), d.filesSub, m.nextflow, m.jobFiles
	return func() tea.Msg {
		return workMsg{id, readWork(files, wd, sub, mode)}
	}
}

// readWork lists dir wd (or sub, in it), and reads Nextflow's files in wd
// when it is a Nextflow task's (mode "auto": it holds .command.run; "on":
// always; "off": never).
func readWork(files fs.FS, wd, sub, mode string) workInfo {
	w := workInfo{dir: path.Join(wd, sub), at: time.Now(), reqCPUs: -1, reqMem: -1}
	es, err := slurm.ListDir(files, w.dir)
	if err != nil {
		w.err = readError(err)
	}
	slices.SortStableFunc(es, func(a, b slurm.Entry) int { return strings.Compare(a.Name, b.Name) })
	if len(es) > maxEntries {
		es = es[:maxEntries]
	}
	w.entries = es
	switch mode {
	case "on":
		w.nf = true
	case "off":
	default:
		_, err := fs.Stat(files, slurm.FSPath(path.Join(wd, ".command.run")))
		w.nf = err == nil
	}
	if !w.nf {
		return w
	}
	read := func(name string) []byte {
		b, _, err := slurm.TailFS(files, path.Join(wd, name), 1<<20)
		if err != nil {
			return nil
		}
		return b
	}
	if b := read(".command.run"); b != nil {
		r := nftrace.Unknown()
		nftrace.ParseCommandRun(b, &r)
		w.name, w.reqCPUs, w.reqMem = r.Name, r.ReqCPUs, r.ReqMem
		for _, line := range strings.Split(string(b), "\n") {
			if c, ok := strings.CutPrefix(line, "### container: "); ok {
				w.container = strings.Trim(c, "'\"")
			}
		}
	}
	if b := read(".exitcode"); b != nil {
		w.exit = strings.TrimSpace(string(b))
	}
	if b := read(".command.trace"); b != nil {
		t := nftrace.Unknown()
		if err := nftrace.ParseCommandTrace(b, &t); err == nil {
			w.trace = &t
		}
	}
	return w
}

func (m *Model) gotWork(msg workMsg) {
	d := &m.detail
	d.workBusy = false
	if !d.open || msg.id != d.id {
		return
	}
	nfBefore := d.work.nf
	d.work, d.workNext = msg.info, m.now.Add(m.detailEvery)
	d.fileCur = min(d.fileCur, max(0, len(d.work.entries)-1))
	if d.work.nf != nfBefore && d.log != "" { // the stream's path changes with it
		d.logText, d.logAt, d.logNext = "", time.Time{}, m.now
	}
	if !d.work.nf && d.sub == subScript {
		m.setSub(subInfo)
	}
}

// workLines are the Nextflow lines at the top of Info.
func (w workInfo) lines() []string {
	if !w.nf {
		return nil
	}
	field := func(k, v string) string { return "  " + dim.Render(fmt.Sprintf("%-14s", k)) + " " + v }
	out := []string{head.Render("Nextflow")}
	if w.name != "" {
		proc, tag := w.name, ""
		if i := strings.Index(w.name, " ("); i > 0 {
			proc, tag = w.name[:i], strings.TrimSuffix(w.name[i+2:], ")")
		}
		out = append(out, field("Process", proc))
		if tag != "" {
			out = append(out, field("Tag", tag))
		}
	}
	switch {
	case w.exit == "":
		out = append(out, field("Exit", dim.Render("not yet (.exitcode is written when it ends)")))
	case w.exit == "0":
		out = append(out, field("Exit", colored("ok", "0")))
	default:
		out = append(out, field("Exit", colored("bad", w.exit)))
	}
	if t := w.trace; t != nil {
		peak := "-"
		if t.PeakRSS >= 0 {
			peak = gib(t.PeakRSS)
		}
		use := "-"
		if t.CPUPct >= 0 {
			use = fmt.Sprintf("%.1f CPUs (%%cpu %.0f)", t.CPUPct/100, t.CPUPct)
		}
		out = append(out, field("Peak RSS", peak), field("CPU used", use), field("Took", clock(t.Realtime)))
	} else {
		out = append(out, field("Usage", dim.Render("not yet (.command.trace is written when it ends)")))
	}
	if w.reqCPUs > 0 || w.reqMem > 0 {
		out = append(out, field("Asked for", fmt.Sprintf("%s CPUs, %s", intOrBlank(w.reqCPUs), gib(w.reqMem))))
	}
	if w.container != "" {
		out = append(out, field("Container", w.container))
	}
	return append(out, "")
}

// humanSize is a size in bytes, short: 512B, 3.4K, 12M, 1.2G.
func humanSize(n int64) string {
	switch {
	case n < 0:
		return "-"
	case n < 1024:
		return fmt.Sprintf("%dB", n)
	}
	f, unit := float64(n), ""
	for _, u := range []string{"K", "M", "G", "T"} {
		f, unit = f/1024, u
		if f < 1024 {
			break
		}
	}
	if f < 10 {
		return fmt.Sprintf("%.1f%s", f, unit)
	}
	return fmt.Sprintf("%.0f%s", f, unit)
}

// filesLines are the Files sub-tab: the dir listed, one entry a line.
func (m Model) filesLines(width int) []string {
	d := m.detail
	w := d.work
	if w.at.IsZero() {
		return []string{dim.Render("reading the work dir…")}
	}
	top := dim.Render(truncANSI(w.dir, width))
	if d.filesSub != "" {
		top += dim.Render("  (backspace: up)")
	}
	if w.err != "" {
		return []string{top, colored("bad", "can't list it: "+w.err)}
	}
	lines := []string{top}
	if len(w.entries) == 0 {
		return append(lines, dim.Render("empty"))
	}
	for i, e := range w.entries {
		name := e.Name
		note := ""
		switch {
		case e.Link != "":
			note = dim.Render(" → " + e.Link)
			if w.nf && d.filesSub == "" {
				note += dim.Render(" (staged input)")
			}
		case e.Dir:
			name += "/"
		}
		size := humanSize(e.Size)
		if e.Dir {
			size = ""
		}
		when := ""
		if !e.ModTime.IsZero() {
			when = e.ModTime.Format("Jan 02 15:04")
		}
		left := truncANSI(name+note, max(10, width-22))
		line := padR(left, max(10, width-22)) + fmt.Sprintf(" %7s %13s", size, when)
		if i == d.fileCur && d.sub == subFiles {
			line = selSty.Render(padR(ansi.Strip(line), width))
		} else if e.Dir {
			line = accentSty.Render(ansi.Strip(line))
		}
		lines = append(lines, line)
	}
	return lines
}
