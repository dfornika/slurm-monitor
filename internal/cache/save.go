package cache

import (
	"io/fs"
	"strings"
	"time"

	"github.com/dfornika/slurm-monitor/internal/nftrace"
	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// WriterWait is how long Save waits for another writer (slurm-monitor
// collect, say) to finish writing.
var WriterWait = 30 * time.Second

// Save puts tasks (and the runs they came from) in the cache at path as
// the one writer, waiting up to wait for another writer, and records
// source (if not "") as imported.
func Save(path string, tasks []Task, source string, wait time.Duration, runs ...Run) (Added, error) {
	c, err := Open(path)
	if err != nil {
		return Added{}, err
	}
	defer c.Close()
	unlock, err := c.LockWait(wait)
	if err != nil {
		return Added{}, err
	}
	defer unlock()
	a, err := c.Put(tasks)
	if err == nil && len(runs) > 0 {
		err = c.PutRuns(runs)
	}
	if err == nil && source != "" {
		err = c.AddSource(source, len(tasks))
	}
	return a, err
}

// FromHist is a finished job's sacct usage as a task, or false when sacct
// recorded none (clusters with JobAcctGatherType=jobacct_gather/none).
func FromHist(j slurm.HistJob) (Task, bool) {
	if !j.Finished() || j.MaxRSS < 0 && j.TotalCPU == 0 {
		return Task{}, false
	}
	pct := -1.0
	if j.Elapsed > 0 {
		pct = 100 * j.TotalCPU.Seconds() / j.Elapsed.Seconds()
	}
	return Task{Key: "job:" + j.ID, Source: "sacct", JobID: j.ID, Process: nftrace.Process(j.Name),
		Name: j.Name, WorkDir: j.WorkDir, Status: j.BaseState(), Exit: j.ExitCode, Submit: j.Submit,
		Realtime: j.Elapsed, CPUPct: pct, PeakRSS: j.MaxRSS, ReqCPUs: j.CPUs, ReqMem: j.ReqMemBytes()}, true
}

// TracesOf reads the Nextflow trace in the work dir of each finished job
// that has one and that have does not list (the jobs the cache holds), in
// files (the file system from /). It says how many dirs had a trace and
// how many did not.
func TracesOf(files fs.FS, jobs []slurm.HistJob, have map[string]bool) (tasks []Task, read, missing int) {
	for _, j := range jobs {
		if !j.Finished() || j.WorkDir == "" || have[j.ID] {
			continue
		}
		t, err := nftrace.ReadTaskDir(files, strings.TrimPrefix(j.WorkDir, "/"))
		if err != nil {
			missing++
			continue
		}
		read++
		t.JobID = j.ID
		if t.Name == "" {
			t.Name = j.Name
		}
		if t.Submit.IsZero() {
			t.Submit = j.Submit
		}
		if t.Status == "" {
			t.Status = j.BaseState()
		}
		if t.ReqCPUs < 0 {
			t.ReqCPUs = j.CPUs
		}
		if t.ReqMem < 0 {
			t.ReqMem = j.ReqMemBytes()
		}
		tasks = append(tasks, FromTrace(t))
	}
	return tasks, read, missing
}
