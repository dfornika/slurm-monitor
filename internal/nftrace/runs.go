package nftrace

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Runs: which Nextflow run executed each task. A launch dir (where
// `nextflow run` was started) keeps .nextflow/history, one line per run,
// and .nextflow.log (and the older .nextflow.log.1 to .9), one per run.
// Both formats were checked against Nextflow's source (master):
// nextflow/util/HistoryFile.groovy, Session.groovy, TaskProcessor.groovy,
// TaskRun.getHashLog.

// Run is a line of .nextflow/history.
type Run struct {
	LaunchDir string
	Name      string // the run's name (stupefied_celsius): one per run
	Session   string // the session UUID, shared by a run and its -resume runs
	Start     time.Time
	Duration  time.Duration // -1: still running, or ended without saying
	Status    string        // OK, ERR, or "" while running
	Revision  string        // the script's or the project's revision hash
	Command   string
	Pipeline  string // the project or script the command runs
}

// How a task was linked to its run.
const (
	LinkLog   = "log"   // the run's .nextflow.log says it submitted the task
	LinkTrace = "trace" // the run's trace report (named for its start) lists it
	LinkTime  = "time"  // inferred: it was submitted while the run ran
)

// ParseHistory reads .nextflow/history: tab-separated timestamp
// (yyyy-MM-dd HH:mm:ss, local time), duration ("-" while running), run
// name, status (OK, ERR, "-"), revision, session UUID and command.
func ParseHistory(b []byte, launchDir string) ([]Run, error) {
	var runs []Run
	bad := 0
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 7 {
			bad++
			continue
		}
		start, err := time.ParseInLocation("2006-01-02 15:04:05", f[0], time.Local)
		if err != nil {
			bad++
			continue
		}
		r := Run{LaunchDir: launchDir, Name: f[2], Session: f[5], Start: start, Duration: -1,
			Revision: dash(f[4]), Command: f[6], Pipeline: Pipeline(f[6])}
		if d := dash(f[1]); d != "" {
			if r.Duration = ParseDuration(d); r.Duration < 0 {
				r.Duration = -1
			}
		}
		r.Status = dash(f[3])
		runs = append(runs, r)
	}
	if len(runs) == 0 && bad > 0 {
		return nil, fmt.Errorf("not a Nextflow history file (%d lines not read)", bad)
	}
	return runs, nil
}

func dash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// optsWithValue are `nextflow run` options that take a value, to step over
// when looking for the project in a command line.
var optsWithValue = map[string]bool{"-c": true, "-config": true, "-C": true, "-profile": true, "-r": true,
	"-revision": true, "-w": true, "-work-dir": true, "-params-file": true, "-name": true, "-log": true,
	"-hub": true, "-user": true}

// Pipeline is the project (a path, or org/repo) that a `nextflow run`
// command line runs, or "".
func Pipeline(command string) string {
	f := strings.Fields(command)
	for i, w := range f {
		if w != "run" {
			continue
		}
		for j := i + 1; j < len(f); j++ {
			a := f[j]
			if strings.HasPrefix(a, "-") {
				if optsWithValue[a] {
					j++
				}
				continue
			}
			return a
		}
	}
	return ""
}

// PipelineName is a project's short name: the last part of its path or
// org/repo.
func PipelineName(p string) string {
	p = strings.TrimSuffix(strings.TrimSuffix(p, "/"), ".nf")
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, ".") || strings.HasPrefix(p, "~") {
		return path.Base(p) // a path; else org/repo, kept whole
	}
	return p
}

// logLine finds a task in .nextflow.log: "[ab/123456] Submitted process >
// NAME", "Re-submitted process" for a retry, "Cached process" for a task
// a -resume took from an earlier run.
var logLine = regexp.MustCompile(`\[([0-9a-f]{2}/[0-9a-f]{6})\] (Submitted|Re-submitted|Cached) process > `)

// now is the time, for a run still going (a variable for tests).
var now = time.Now

// LogRun is what a .nextflow.log says: the run, and the tasks it ran.
type LogRun struct {
	Name, Session string
	Submitted     []string // task hashes (ab/123456)
	Cached        []string
}

// ParseLog reads a .nextflow.log.
func ParseLog(b []byte) LogRun {
	var r LogRun
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Text()
		if r.Name == "" {
			if _, v, ok := strings.Cut(line, " - Run name: "); ok {
				r.Name = strings.TrimSpace(v)
				continue
			}
		}
		if r.Session == "" {
			if _, v, ok := strings.Cut(line, " - Session UUID: "); ok {
				r.Session = strings.TrimSpace(v)
				continue
			}
		}
		if m := logLine.FindStringSubmatch(line); m != nil {
			if m[2] == "Cached" {
				r.Cached = append(r.Cached, m[1])
			} else {
				r.Submitted = append(r.Submitted, m[1])
			}
		}
	}
	return r
}

// LaunchDir is the launch dir at p or above it (p being a launch dir, a
// trace report in one, or a dir in its work dir), or "".
func LaunchDir(fsys fs.FS, p string) string {
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if p == "" {
		p = "."
	}
	if st, err := fs.Stat(fsys, p); err == nil && !st.IsDir() {
		p = path.Dir(p)
	}
	for i := 0; i < 5; i++ {
		if exists(fsys, path.Join(p, ".nextflow", "history")) {
			return p
		}
		if p == "." || p == "/" {
			break
		}
		p = path.Dir(p)
	}
	return ""
}

// traceStamp is the start time in a trace report's name, as nf-core and
// many configs name it: execution_trace_2026-12-25_10-25-41.txt.
var traceStamp = regexp.MustCompile(`(\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2})`)

// linkRuns reads the runs of the launch dir and links tasks to them: by
// the runs' logs, then by trace reports named for a run's start, then by
// when each task was submitted. Tasks a -resume took from an earlier run
// stay with the run that executed them.
func linkRuns(fsys fs.FS, dir string, f *Found) {
	b, err := fs.ReadFile(fsys, path.Join(dir, ".nextflow", "history"))
	if err != nil {
		return
	}
	runs, err := ParseHistory(b, "/"+strings.TrimPrefix(dir, "/"))
	if err != nil || len(runs) == 0 {
		return
	}
	f.Runs, f.LaunchDir = runs, "/"+strings.TrimPrefix(dir, "/")
	type link struct{ run, how string }
	byHash := map[string]link{}
	logs, _ := fs.Glob(fsys, path.Join(dir, ".nextflow.log*"))
	for _, l := range logs {
		b, err := fs.ReadFile(fsys, l)
		if err != nil {
			continue
		}
		lr := ParseLog(b)
		if lr.Name == "" {
			continue
		}
		for _, h := range lr.Submitted {
			byHash[h] = link{lr.Name, LinkLog}
		}
	}
	// trace reports named for a run's start
	for _, pat := range []string{"*trace*.txt", "pipeline_info/*trace*.txt"} {
		files, _ := fs.Glob(fsys, path.Join(dir, pat))
		for _, file := range files {
			m := traceStamp.FindString(path.Base(file))
			if m == "" {
				continue
			}
			at, err := time.ParseInLocation("2006-01-02_15-04-05", m, time.Local)
			if err != nil {
				continue
			}
			run := ""
			for _, r := range runs {
				if d := r.Start.Sub(at); d > -2*time.Minute && d < 2*time.Minute {
					run = r.Name
				}
			}
			if run == "" {
				continue
			}
			b, err := fs.ReadFile(fsys, file)
			if err != nil {
				continue
			}
			ts, _ := ParseTraceTxt(b)
			for _, t := range ts {
				if _, ok := byHash[t.Hash]; !ok && t.Hash != "" && t.Status != "CACHED" {
					byHash[t.Hash] = link{run, LinkTrace}
				}
			}
		}
	}
	sorted := append([]Run(nil), runs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start.Before(sorted[j].Start) })
	for i := range f.Tasks {
		t := &f.Tasks[i]
		if l, ok := byHash[t.Hash]; ok {
			t.Run, t.RunHow = l.run, l.how
			continue
		}
		if t.Status == "CACHED" || t.Submit.IsZero() {
			continue
		}
		// the run that was running then: the latest started before it
		for k, r := range sorted {
			end := r.Start.Add(r.Duration)
			if r.Duration < 0 {
				end = now()
				if k+1 < len(sorted) {
					end = sorted[k+1].Start
				}
			}
			if !t.Submit.Before(r.Start.Add(-time.Minute)) && !t.Submit.After(end.Add(time.Minute)) {
				t.Run, t.RunHow = r.Name, LinkTime
			}
		}
	}
}
