package nftrace

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Found is what Find read under a path.
type Found struct {
	Tasks       []Task
	TraceFiles  int // trace.txt reports read
	TaskDirs    int // task work dirs with a .command.trace read
	Unreadable  int // files that could not be read or were not traces
	FirstReason string

	LaunchDir string // where the runs were launched, when found
	Runs      []Run  // its .nextflow/history
}

// Find reads the Nextflow tasks under p (in fsys, without a leading /): a
// trace.txt report, a task's work dir or its .command.trace, or a run's
// launch dir or work dir, where it reads trace reports (*trace*.txt, also
// in pipeline_info/) and each work/xx/yyyy.../.command.trace. A task seen
// both ways is one task, each source filling in what the other lacks.
func Find(fsys fs.FS, p string) (Found, error) {
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if p == "" {
		p = "."
	}
	st, err := fs.Stat(fsys, p)
	if errors.Is(err, fs.ErrNotExist) {
		return Found{}, fmt.Errorf("/%s: no such file or directory", strings.TrimPrefix(p, "/"))
	}
	if err != nil {
		return Found{}, err
	}
	var f Found
	byHash := map[string]int{}
	add := func(t Task) {
		if t.Hash != "" {
			if i, ok := byHash[t.Hash]; ok {
				f.Tasks[i] = merge(f.Tasks[i], t)
				return
			}
			byHash[t.Hash] = len(f.Tasks)
		}
		f.Tasks = append(f.Tasks, t)
	}
	bad := func(err error) {
		f.Unreadable++
		if f.FirstReason == "" {
			f.FirstReason = err.Error()
		}
	}
	readTrace := func(file string) {
		b, err := fs.ReadFile(fsys, file)
		if err == nil {
			var ts []Task
			if ts, err = ParseTraceTxt(b); err == nil {
				f.TraceFiles++
				for _, t := range ts {
					add(t)
				}
				return
			}
		}
		bad(fmt.Errorf("%s: %w", "/"+file, err))
	}
	readDir := func(dir string) {
		t, err := ReadTaskDir(fsys, dir)
		if err != nil {
			bad(err)
			return
		}
		f.TaskDirs++
		add(t)
	}

	switch {
	case !st.IsDir() && path.Base(p) == ".command.trace":
		readDir(path.Dir(p))
	case !st.IsDir():
		readTrace(p)
	case exists(fsys, path.Join(p, ".command.trace")):
		readDir(p)
	default:
		for _, pat := range []string{"*trace*.txt", "pipeline_info/*trace*.txt"} {
			files, _ := fs.Glob(fsys, path.Join(p, pat))
			for _, file := range files {
				readTrace(file)
			}
		}
		for _, pat := range []string{"work/*/*/.command.trace", "*/*/.command.trace"} {
			files, _ := fs.Glob(fsys, path.Join(p, pat))
			for _, file := range files {
				readDir(path.Dir(file))
			}
		}
	}
	if dir := LaunchDir(fsys, p); dir != "" {
		linkRuns(fsys, dir, &f)
	}
	if len(f.Tasks) == 0 {
		if f.FirstReason != "" {
			return f, errors.New(f.FirstReason)
		}
		return f, fmt.Errorf("no Nextflow trace found in /%s (a trace.txt, a run dir or a task's work dir)", p)
	}
	return f, nil
}

func exists(fsys fs.FS, p string) bool {
	_, err := fs.Stat(fsys, p)
	return err == nil
}

// merge fills what a lacks from b.
func merge(a, b Task) Task {
	str := func(x, y string) string {
		if x == "" {
			return y
		}
		return x
	}
	a.WorkDir, a.JobID, a.Name = str(a.WorkDir, b.WorkDir), str(a.JobID, b.JobID), str(a.Name, b.Name)
	if a.Status == "CACHED" { // a -resume's line for it: the run that ran it says more
		a.Status = ""
	}
	a.Status, a.Exit = str(a.Status, b.Status), str(a.Exit, b.Exit)
	if a.Submit.IsZero() {
		a.Submit = b.Submit
	}
	if a.Realtime < 0 {
		a.Realtime = b.Realtime
	}
	if a.CPUPct < 0 {
		a.CPUPct = b.CPUPct
	}
	if a.PeakRSS < 0 {
		a.PeakRSS = b.PeakRSS
	}
	if a.PeakVMem < 0 {
		a.PeakVMem = b.PeakVMem
	}
	if a.ReqCPUs < 0 {
		a.ReqCPUs = b.ReqCPUs
	}
	if a.ReqMem < 0 {
		a.ReqMem = b.ReqMem
	}
	return a
}
