package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	tea "charm.land/bubbletea/v2"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

func TestPasted(t *testing.T) {
	for in, want := range map[string]string{
		"/scratch/runs/qc":         "/scratch/runs/qc",
		"/scratch/runs/qc\n":       "/scratch/runs/qc",
		"\r\n/scratch/runs/qc\r\n": "/scratch/runs/qc",
		"/a\tb\x1b[0m":             "/ab[0m",
		"/a\n/b":                   "/a",
	} {
		if got := pasted(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestPasteIntoThePromptAndTheFilter(t *testing.T) {
	m := withCache(t)
	m = send(m, "i")
	next, _ := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	next, _ = next.(Model).Update(tea.PasteMsg{Content: "/scratch/runs/qc-2026\n"})
	if m = next.(Model); m.importText != "/scratch/runs/qc-2026" || !m.importing {
		t.Errorf("import prompt: %q", m.importText)
	}
	m = send(m, "esc", "1", "/")
	next, _ = m.Update(tea.PasteMsg{Content: "kraken"})
	if m = next.(Model); m.query != "kraken" || !m.searching {
		t.Errorf("filter: %q", m.query)
	}
	// a paste with no line being typed does nothing
	m = send(m, "enter")
	next, _ = m.Update(tea.PasteMsg{Content: "q"})
	if m = next.(Model); m.query != "kraken" {
		t.Errorf("filter after: %q", m.query)
	}
}

func TestComplete(t *testing.T) {
	files := fstest.MapFS{
		"runs/qc-2026-12-01/trace.txt": {},
		"runs/qc-2026-12-24/trace.txt": {},
		"runs/amr/trace.txt":           {},
		"runs/.hidden/x":               {},
		"runs/notes.txt":               {},
	}
	for _, c := range []struct {
		in, out string
		hint    []string
	}{
		{"ru", "runs/", nil},
		{"runs/a", "runs/amr/", nil},
		{"runs/q", "runs/qc-2026-12-", nil}, // what they share
		{"runs/qc-2026-12-", "runs/qc-2026-12-", []string{"qc-2026-12-01/", "qc-2026-12-24/"}},
		{"runs/qc-2026-12-2", "runs/qc-2026-12-24/", nil},
		{"runs/n", "runs/notes.txt", nil}, // a file: no slash
		{"runs/x", "runs/x", nil},         // nothing fits
		{"runs/.", "runs/.hidden/", nil},  // dot files only when asked for
	} {
		out, hint := complete(files, c.in)
		if out != c.out || !slices.Equal(hint, c.hint) {
			t.Errorf("%q: %q %v, want %q %v", c.in, out, hint, c.out, c.hint)
		}
	}
	if out, hint := complete(files, "runs/"); out != "runs/" || len(hint) != 4 {
		t.Errorf("runs/: %q %v", out, hint)
	}
}

func TestCompleteOnDiskWithHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, "nextflow-runs", "sarscov2"), 0o755)
	if out, _ := complete(nil, "~/next"); out != "~/nextflow-runs/" {
		t.Errorf("~/next: %q", out)
	}
	if out, _ := complete(nil, home+"/nextflow-runs/s"); out != home+"/nextflow-runs/sarscov2/" {
		t.Errorf("absolute: %q", out)
	}
	if expandHome("~/x") != filepath.Join(home, "x") || expandHome("~x") != "~x" {
		t.Error(expandHome("~/x"))
	}
}

func TestTabInThePrompt(t *testing.T) {
	m := withCache(t)
	m = send(m, "i")
	next, _ := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m = send(next.(Model), "n", "e", "x")
	next, _ = m.Update(press("tab"))
	if m = next.(Model); m.importText != "nextflow/" || m.tab != effTab || !m.importing {
		t.Errorf("tab: %q, tab %d", m.importText, m.tab)
	}
	next, _ = m.Update(press("tab"))
	if m = next.(Model); m.importText != "nextflow/qc-run/" {
		t.Errorf("tab again: %q", m.importText)
	}
	next, _ = m.Update(press("tab")) // several fit: listed
	if m = next.(Model); len(m.importHint) < 2 || !strings.Contains(screen(m), "pipeline_info/") {
		t.Errorf("hint: %v\n%s", m.importHint, screen(m))
	}
}

func TestRecentPathsAndImportingAgain(t *testing.T) {
	m := withCache(t)
	// import a second path: a task dir of the run
	dir := slurm.DemoRun + "/work/" + firstTaskDir(t)
	if _, err := Import(m.cachePath, m.files, dir); err != nil {
		t.Fatal(err)
	}
	next, _ := m.Update(m.loadEff()())
	m = next.(Model)
	if len(m.sources) != 2 || m.sources[0].Path != dir || m.sources[1].Path != slurm.DemoRun {
		t.Fatalf("sources: %+v", m.sources)
	}
	m = send(m, "i")
	if m.importText != dir {
		t.Errorf("prefilled %q", m.importText)
	}
	next, _ = m.Update(press("up"))
	if m = next.(Model); m.importText != slurm.DemoRun {
		t.Errorf("up: %q", m.importText)
	}
	next, _ = m.Update(press("up")) // the oldest stays
	next, _ = next.(Model).Update(press("down"))
	if m = next.(Model); m.importText != dir {
		t.Errorf("down: %q", m.importText)
	}
	m = send(m, "esc")
	next, cmd := m.Update(press("I"))
	if m = next.(Model); cmd == nil || !m.effBusy {
		t.Fatal("I should import both again")
	}
	msg := cmd().(importMsg)
	if msg.err != nil || !strings.Contains(msg.note, "imported 2 paths again") || !strings.Contains(msg.note, "0 new, 50 updated") {
		t.Errorf("%+v", msg)
	}
	if !strings.Contains(m.statusBar(), "r reads it again") {
		t.Errorf("status: %s", m.statusBar())
	}
}

func firstTaskDir(t *testing.T) string {
	t.Helper()
	ds, err := fsReadDir(slurm.DemoRun + "/work")
	if err != nil || len(ds) == 0 {
		t.Fatal(err)
	}
	sub, _ := fsReadDir(slurm.DemoRun + "/work/" + ds[0])
	return ds[0] + "/" + sub[0]
}

func fsReadDir(dir string) ([]string, error) {
	es, err := readDir(slurm.DemoFiles(), dir)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out, err
}
