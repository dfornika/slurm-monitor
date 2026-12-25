// Package collect writes snapshots of a Slurm cluster's state to a
// directory, as JSON files that slurm-monitor views (--from DIR) and other
// programs (a web page, say) read. docs/snapshots.md describes the format.
package collect

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dfornika/slurm-monitor/internal/slurm"
)

// Schema is the version of the files' format. It goes up only when a
// change would break a reader; fields may be added without it.
const Schema = 1

// The kinds of snapshot, each in its own file: kind + ".json".
const (
	KindQueue    = "queue"
	KindNodes    = "nodes"
	KindPriority = "priority"
	KindHistory  = "history"
)

// Kinds are the snapshots collect writes.
var Kinds = []string{KindQueue, KindNodes, KindPriority, KindHistory}

// ManifestFile names what is in the directory and how fresh it is.
const ManifestFile = "manifest.json"

// Manifest is manifest.json.
type Manifest struct {
	Schema       int                  `json:"schema"`
	Updated      time.Time            `json:"updated"`
	Host         string               `json:"host"`
	User         string               `json:"user"`
	PID          int                  `json:"pid"`
	Started      time.Time            `json:"started"`
	SlurmVersion string               `json:"slurm_version"`
	AcctGather   string               `json:"job_acct_gather_type,omitempty"` // "jobacct_gather/none": no CPU time or MaxRSS in history
	Files        map[string]FileEntry `json:"files"`
}

// FileEntry is one snapshot's line in the manifest.
type FileEntry struct {
	File         string     `json:"file"`
	Taken        time.Time  `json:"taken"`         // when the file's data was read (zero: never)
	EverySeconds int        `json:"every_seconds"` // how often collect reads it
	Error        string     `json:"error,omitempty"`
	ErrorAt      *time.Time `json:"error_at,omitempty"` // when the last try failed (the file keeps the data before)
}

// Header starts every snapshot file.
type Header struct {
	Schema       int       `json:"schema"`
	Kind         string    `json:"kind"`
	Taken        time.Time `json:"taken"`
	Host         string    `json:"host"`
	SlurmVersion string    `json:"slurm_version"`
	EverySeconds int       `json:"every_seconds"`
}

// Snapshot is one file: the header, and the kind's rows.
type Snapshot struct {
	Header
	Jobs     []Job     `json:"jobs,omitempty"`     // queue
	Nodes    []Node    `json:"nodes,omitempty"`    // nodes
	Priority []Prio    `json:"priority,omitempty"` // priority
	Hours    int       `json:"hours,omitempty"`    // history: the window
	History  []HistJob `json:"history,omitempty"`  // history
}

// Job is a job in the queue (squeue).
type Job struct {
	ID           string `json:"id"`         // unique, also for each task of an array
	DisplayID    string `json:"display_id"` // 1234_5, or 1234_[6-10] for pending tasks
	Partition    string `json:"partition"`
	User         string `json:"user"`
	Account      string `json:"account"`
	QOS          string `json:"qos"`
	State        string `json:"state"`
	TimeUsed     string `json:"time_used"`  // as Slurm prints it: 1-02:03:04
	TimeLimit    string `json:"time_limit"` // UNLIMITED, 2-00:00:00
	UsedSeconds  int64  `json:"used_seconds"`
	LimitSeconds int64  `json:"limit_seconds"` // -1: none
	Nodes        string `json:"nodes"`         // "2", or a range for a pending job
	CPUs         int    `json:"cpus"`
	MinMemory    string `json:"min_memory"` // 4G, 500M (per node or per CPU)
	Submit       string `json:"submit"`     // RFC 3339, "" if unknown
	Start        string `json:"start"`      // actual, or expected while pending
	Priority     int64  `json:"priority"`
	Reason       string `json:"reason"` // "(Priority)" while pending, else the nodes
	Name         string `json:"name"`
}

// Node is a node (sinfo -N, one line for all its partitions).
type Node struct {
	Name       string   `json:"name"`
	Partitions []string `json:"partitions"`
	State      string   `json:"state"` // with Slurm's flags: drained*, mixed~
	CPUsAlloc  int      `json:"cpus_alloc"`
	CPUsIdle   int      `json:"cpus_idle"`
	CPUsOther  int      `json:"cpus_other"`
	CPUsTotal  int      `json:"cpus_total"`
	Load       float64  `json:"load"` // -1: not reported
	MemoryMB   int64    `json:"memory_mb"`
	AllocMemMB int64    `json:"alloc_mem_mb"`
	FreeMemMB  int64    `json:"free_mem_mb"` // -1: not reported
	Gres       string   `json:"gres"`
	Features   string   `json:"features"`
	Reason     string   `json:"reason"`
}

// Prio is a pending job's priority and its weighted factors (sprio).
type Prio struct {
	ID        string  `json:"id"`
	Partition string  `json:"partition"`
	User      string  `json:"user"`
	Priority  float64 `json:"priority"`
	Age       float64 `json:"age"`
	Assoc     float64 `json:"assoc"`
	FairShare float64 `json:"fairshare"`
	JobSize   float64 `json:"jobsize"`
	PartPrio  float64 `json:"partition_prio"`
	QOS       float64 `json:"qos"`
	TRES      string  `json:"tres"`
}

// HistJob is a job from accounting (sacct), steps folded in.
type HistJob struct {
	ID              string `json:"id"`
	DisplayID       string `json:"display_id"`
	State           string `json:"state"`     // COMPLETED, FAILED, "CANCELLED by 1001"
	ExitCode        string `json:"exit_code"` // code:signal
	User            string `json:"user"`
	Account         string `json:"account"`
	Partition       string `json:"partition"`
	Submit          string `json:"submit"`
	Start           string `json:"start"`
	End             string `json:"end"`
	ElapsedSeconds  int64  `json:"elapsed_seconds"`
	TotalCPUSeconds int64  `json:"total_cpu_seconds"`
	CPUs            int    `json:"cpus"`
	Nodes           string `json:"nodes"`
	ReqMem          string `json:"req_mem"`       // as sacct prints it: 4000Mn, 2Gc
	MaxRSSBytes     int64  `json:"max_rss_bytes"` // -1: no step says
	NodeList        string `json:"node_list"`
	WorkDir         string `json:"work_dir"`
	Name            string `json:"name"`
}

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func parseTS(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func secs(d time.Duration) int64 {
	if d < 0 {
		return -1
	}
	return int64(d / time.Second)
}

func dur(s int64) time.Duration {
	if s < 0 {
		return -1
	}
	return time.Duration(s) * time.Second
}

// FromJobs and the rest turn slurm's types into the files' and back.

func FromJobs(js []slurm.Job) []Job {
	out := make([]Job, len(js))
	for i, j := range js {
		out[i] = Job{j.ID, j.DisplayID, j.Partition, j.User, j.Account, j.QOS, j.State, j.TimeUsed, j.TimeLimit,
			secs(j.Used), secs(j.Limit), j.Nodes, j.CPUs, j.MinMemory, ts(j.Submit), ts(j.Start), j.Priority, j.Reason, j.Name}
	}
	return out
}

func ToJobs(js []Job) []slurm.Job {
	out := make([]slurm.Job, len(js))
	for i, j := range js {
		out[i] = slurm.Job{ID: j.ID, DisplayID: j.DisplayID, Partition: j.Partition, User: j.User, Account: j.Account,
			QOS: j.QOS, State: j.State, TimeUsed: j.TimeUsed, TimeLimit: j.TimeLimit, Used: dur(j.UsedSeconds),
			Limit: dur(j.LimitSeconds), Nodes: j.Nodes, CPUs: j.CPUs, MinMemory: j.MinMemory, Submit: parseTS(j.Submit),
			Start: parseTS(j.Start), Priority: j.Priority, Reason: j.Reason, Name: j.Name}
	}
	return out
}

func FromNodes(ns []slurm.Node) []Node {
	out := make([]Node, len(ns))
	for i, n := range ns {
		out[i] = Node(n)
		if out[i].Partitions == nil {
			out[i].Partitions = []string{}
		}
	}
	return out
}

func ToNodes(ns []Node) []slurm.Node {
	out := make([]slurm.Node, len(ns))
	for i, n := range ns {
		out[i] = slurm.Node(n)
	}
	return out
}

func FromPrios(ps []slurm.Prio) []Prio {
	out := make([]Prio, len(ps))
	for i, p := range ps {
		out[i] = Prio(p)
	}
	return out
}

func ToPrios(ps []Prio) []slurm.Prio {
	out := make([]slurm.Prio, len(ps))
	for i, p := range ps {
		out[i] = slurm.Prio(p)
	}
	return out
}

func FromHist(js []slurm.HistJob) []HistJob {
	out := make([]HistJob, len(js))
	for i, j := range js {
		out[i] = HistJob{j.ID, j.DisplayID, j.State, j.ExitCode, j.User, j.Account, j.Partition, ts(j.Submit), ts(j.Start),
			ts(j.End), secs(j.Elapsed), secs(j.TotalCPU), j.CPUs, j.Nodes, j.ReqMem, j.MaxRSS, j.NodeList, j.WorkDir, j.Name}
	}
	return out
}

func ToHist(js []HistJob) []slurm.HistJob {
	out := make([]slurm.HistJob, len(js))
	for i, j := range js {
		out[i] = slurm.HistJob{ID: j.ID, DisplayID: j.DisplayID, State: j.State, ExitCode: j.ExitCode, User: j.User,
			Account: j.Account, Partition: j.Partition, Submit: parseTS(j.Submit), Start: parseTS(j.Start), End: parseTS(j.End),
			Elapsed: dur(j.ElapsedSeconds), TotalCPU: dur(j.TotalCPUSeconds), CPUs: j.CPUs, Nodes: j.Nodes, ReqMem: j.ReqMem,
			MaxRSS: j.MaxRSSBytes, NodeList: j.NodeList, WorkDir: j.WorkDir, Name: j.Name}
	}
	return out
}

// writeJSON writes v to dir/name whole or not at all: to a temporary file
// in dir, then renamed over the old one, so a reader sees either.
func writeJSON(dir, name string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+name+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(append(b, '\n'))
	if serr := f.Sync(); werr == nil {
		werr = serr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp, 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp, filepath.Join(dir, name))
	}
	if werr != nil {
		os.Remove(tmp)
	}
	return werr
}

// ErrSchema: the files are in a format this build does not know.
var ErrSchema = errors.New("snapshot format")

// ReadManifest reads dir's manifest.json.
func ReadManifest(dir string) (Manifest, error) {
	var m Manifest
	b, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("%s: %w", filepath.Join(dir, ManifestFile), err)
	}
	if m.Schema != Schema {
		return m, fmt.Errorf("%w %d in %s; this slurm-monitor reads %d", ErrSchema, m.Schema, dir, Schema)
	}
	return m, nil
}

// Read reads dir's snapshot of kind.
func Read(dir, kind string) (Snapshot, error) {
	var s Snapshot
	p := filepath.Join(dir, kind+".json")
	b, err := os.ReadFile(p)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("%s: %w", p, err)
	}
	if s.Schema != Schema || s.Kind != kind {
		return s, fmt.Errorf("%w: %s holds %q schema %d; this slurm-monitor reads %q schema %d", ErrSchema, p, s.Kind, s.Schema, kind, Schema)
	}
	return s, nil
}
