package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// detailOf is the model with job id's details open, the job and its work
// dir read.
func detailOf(t *testing.T, o Options, id string) Model {
	t.Helper()
	if o.Runner == nil {
		o.Runner = slurm.Demo()
	}
	m := New(o)
	m.width, m.height, m.sized = 140, 50, true
	next, _ := m.Update(m.fetch(queueTab)())
	m = next.(Model)
	m.selKey[queueTab] = id // the panel follows the selection
	m, _ = mustUpdate(m.openDetail(id))
	next, _ = m.Update(m.fetchJob(id)())
	m = next.(Model)
	if m.detail.rec == nil {
		t.Fatalf("job %s not read", id)
	}
	next, _ = m.Update(m.fetchWork()())
	return next.(Model)
}

func readLog(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.Update(m.fetchLog()())
	return next.(Model)
}

const nfJob = "48114" // the demo's Nextflow task

func TestNextflowTaskDetails(t *testing.T) {
	m := detailOf(t, Options{}, nfJob)
	d := m.detail
	if !d.work.nf || len(d.subs()) != 5 || d.work.name != "QC:SPADES (S07)" || d.work.reqCPUs != 8 {
		t.Fatalf("work: %+v", d.work)
	}
	s := screen(m)
	for _, want := range []string{"Nextflow task", "Script", "QC:SPADES", "S07", "not yet (.exitcode", "spades:3.15.5"} {
		if !strings.Contains(s, want) {
			t.Errorf("Info should show %q:\n%s", want, s)
		}
	}
	// Script: .command.sh, from the top
	m = readLog(t, send(m, "c"))
	if s := screen(m); m.detail.sub != subScript || !strings.Contains(s, "spades.py \\") || !strings.Contains(s, ".command.sh") {
		t.Errorf("script:\n%s", s)
	}
	// Out and Err: .command.out and .command.err, not Slurm's .command.log
	m = readLog(t, send(m, "l"))
	if s := screen(m); !strings.Contains(s, ".command.out") || !strings.Contains(s, "SPAdes version") {
		t.Errorf("out:\n%s", s)
	}
	m = readLog(t, send(m, "right"))
	if s := screen(m); m.detail.sub != subErr || !strings.Contains(s, "--careful is deprecated") {
		t.Errorf("err:\n%s", s)
	}
	// Files: the listing, staged inputs marked, a dir opens and closes
	m = send(m, "w")
	s = screen(m)
	if !strings.Contains(s, "S07_R1.fastq.gz → /data/runs/2026-12-20/S07_R1.fastq.gz (staged input)") ||
		!strings.Contains(s, ".command.sh") || !strings.Contains(s, "spades/") {
		t.Errorf("files:\n%s", s)
	}
	for i, e := range m.detail.work.entries {
		if e.Name == "spades" {
			m.detail.fileCur = i
		}
	}
	next, cmd := m.Update(press("enter"))
	if m = next.(Model); m.detail.filesSub != "spades" || cmd == nil {
		t.Fatalf("enter on spades/: %q", m.detail.filesSub)
	}
	next, _ = m.Update(m.fetchWork()())
	if m = next.(Model); !strings.Contains(screen(m), "params.txt") {
		t.Errorf("in spades/:\n%s", screen(m))
	}
	m = send(m, "backspace")
	if m.detail.filesSub != "" || !m.detail.open {
		t.Errorf("backspace: %q", m.detail.filesSub)
	}
	// d closes the panel; enter would open a file here
	if m = send(m, "d"); m.detail.open {
		t.Error("d should close the details")
	}
}

func TestPlainJobDetails(t *testing.T) {
	m := detailOf(t, Options{}, "48112") // alice's: stdout and stderr in one file
	if m.detail.work.nf || len(m.detail.subs()) != 4 {
		t.Fatalf("a plain job: %+v", m.detail.work)
	}
	m = send(m, "c") // no Script: Info
	if m.detail.sub != subInfo {
		t.Errorf("c on a plain job: sub %d", m.detail.sub)
	}
	m = readLog(t, send(m, "e"))
	if s := screen(m); !strings.Contains(s, "StdErr goes to the same file as StdOut") {
		t.Errorf("err:\n%s", s)
	}
}

func TestNextflowOff(t *testing.T) {
	m := detailOf(t, Options{Nextflow: "off"}, nfJob)
	if m.detail.work.nf {
		t.Fatal("nextflow = off")
	}
	m = readLog(t, send(m, "l"))
	if s := screen(m); !strings.Contains(s, ".command.log") || !strings.Contains(s, "Assembling: K33") {
		t.Errorf("off: Slurm's StdOut:\n%s", s)
	}
	if m := detailOf(t, Options{Nextflow: "on"}, "48107"); !m.detail.work.nf {
		t.Error("nextflow = on: every job's details are a task's")
	}
}

func openView(t *testing.T, m Model, name string) Model {
	t.Helper()
	if m.detail.sub != subFiles {
		m = send(m, "w")
	}
	for i, e := range m.detail.work.entries {
		if e.Name == name {
			m.detail.fileCur = i
		}
	}
	next, cmd := m.Update(press("enter"))
	m = next.(Model)
	if !m.viewer.open || cmd == nil {
		t.Fatalf("the viewer should open on %s", name)
	}
	next, _ = m.Update(cmd())
	return next.(Model)
}

func TestViewer(t *testing.T) {
	m := openView(t, detailOf(t, Options{}, nfJob), ".command.out")
	s := screen(m)
	if !strings.Contains(s, ".command.out") || !strings.Contains(s, "Reads corrected") || !strings.Contains(s, "f follow") {
		t.Fatalf("viewer:\n%s", s)
	}
	// search: / K33, then n wraps round to it again
	m = send(m, "/", "K", "3", "3", "enter")
	if m.viewer.match < 0 || !strings.Contains(m.viewer.lines[m.viewer.match], "K33") {
		t.Errorf("search: match %d", m.viewer.match)
	}
	first := m.viewer.match
	m = send(m, "n")
	if m.viewer.match != first {
		t.Errorf("n with one match: %d, then %d", first, m.viewer.match)
	}
	// f follows: it reads again, and every followEvery after
	next, cmd := m.Update(press("f"))
	if m = next.(Model); !m.viewer.follow || cmd == nil {
		t.Fatal("f should follow")
	}
	next, cmd = m.Update(cmd())
	if m = next.(Model); cmd == nil {
		t.Error("following should read again later")
	}
	// esc clears the search, then closes; the details are still open
	m = send(m, "esc", "esc")
	if m.viewer.open || !m.detail.open {
		t.Errorf("esc: viewer %v, details %v", m.viewer.open, m.detail.open)
	}
}

func TestViewerSkipsBinaryAndTakesTheEnd(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".command.run"), []byte("#!/bin/bash\n### name: 'P (s1)'\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "x.bin"), []byte("\x1f\x8b\x08\x00 binary"), 0o644)
	var big strings.Builder
	for i := 0; big.Len() < 3<<20; i++ {
		big.WriteString(strings.Repeat("x", 100) + " line " + itoa(i) + "\n")
	}
	os.WriteFile(filepath.Join(dir, "big.log"), []byte(big.String()), 0o644)
	os.Symlink(filepath.Join(dir, "big.log"), filepath.Join(dir, "input.log"))
	m := New(Options{Runner: slurm.Demo(), JobFiles: os.DirFS("/"), ViewMaxMB: 1})
	m.width, m.height, m.sized = 140, 40, true
	m.detail = detailState{open: true, id: "1", rec: slurm.Record{{Key: "JobId", Value: "1"}, {Key: "WorkDir", Value: dir}}}
	next, _ := m.Update(m.fetchWork()())
	m = next.(Model)
	if !m.detail.work.nf {
		t.Fatal("a work dir with .command.run is a task's")
	}
	var link *slurm.Entry
	for i, e := range m.detail.work.entries {
		if e.Name == "input.log" {
			link = &m.detail.work.entries[i]
		}
	}
	if link == nil || link.Link != filepath.Join(dir, "big.log") || link.Size != int64(big.Len()) {
		t.Errorf("a link: %+v", link)
	}
	m = openView(t, m, "x.bin")
	if !m.viewer.binary || !strings.Contains(screen(m), "binary file") {
		t.Errorf("binary:\n%s", screen(m))
	}
	m = send(m, "esc")
	m = openView(t, m, "big.log")
	v := m.viewer
	if v.read != 1<<20 || v.size != int64(big.Len()) || !strings.HasSuffix(v.lines[len(v.lines)-1], "line "+itoa(strings.Count(big.String(), "\n")-1)) {
		t.Errorf("read %d of %d; last line %q", v.read, v.size, v.lines[len(v.lines)-1])
	}
	if strings.Contains(v.lines[0], " line ") && !strings.HasPrefix(v.lines[0], "xxxx") {
		t.Errorf("the first, cut line should be dropped: %q", v.lines[0])
	}
	if v.top != len(v.lines)-m.viewRows() {
		t.Errorf("a big file opens on its end: top %d of %d", v.top, len(v.lines))
	}
	if s := screen(m); !strings.Contains(s, "its last 1.0M") {
		t.Errorf("title:\n%s", s)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestPagerNeedsRealFiles(t *testing.T) {
	m := detailOf(t, Options{}, nfJob)
	m = send(m, "l")
	next, cmd := m.Update(press("o"))
	if m = next.(Model); cmd != nil || !strings.Contains(m.note, "$PAGER needs a file on this machine") {
		t.Errorf("o in the demo: %q", m.note)
	}
}

func TestClickASubTab(t *testing.T) {
	m := detailOf(t, Options{}, nfJob)
	if !m.split() {
		t.Fatal("a panel")
	}
	y := m.detailTop()
	x := 2 + len(" Info  ") + len(" Script  ") // the third label, Files
	next, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x + 1, Y: y})
	if m = next.(Model); m.detail.sub != subFiles {
		t.Errorf("click on Files: sub %d", m.detail.sub)
	}
}

func TestPagerOnThisMachine(t *testing.T) {
	t.Setenv("PAGER", "cat -n")
	m := New(Options{Runner: slurm.NoSlurm{}})
	if !m.realFiles {
		t.Fatal("no fake runner: this machine's files")
	}
	if cmd := m.pager("/etc/hostname"); cmd == nil || m.note != "" {
		t.Errorf("pager: %v %q", cmd != nil, m.note)
	}
	t.Setenv("PAGER", "no-such-pager-here")
	if cmd := m.pager("/etc/hostname"); cmd != nil || !strings.Contains(m.note, "not on PATH") {
		t.Errorf("a missing pager: %q", m.note)
	}
}
