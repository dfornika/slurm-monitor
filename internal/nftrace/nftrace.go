// Package nftrace reads what Nextflow records about each task it runs: the
// per-task .command.trace file its wrapper script writes, the task's
// .command.run (its name and the resources it asked Slurm for), and the
// run's trace.txt report.
//
// Formats, as in Nextflow's source (github.com/nextflow-io/nextflow):
// .command.trace starts "nextflow.trace/v2" then has key=value lines, with
// realtime in milliseconds, %cpu and %mem in tenths of a percent, and
// rss, vmem, peak_rss and peak_vmem in KB (executor/command-trace.txt,
// trace/TraceRecord.groovy parseTraceFile). trace.txt is tab-separated
// with a header of field names; values are human-readable (2m 3s, 1.5 GB,
// 98.5%) or, with trace.raw, plain numbers (ms, bytes); "-" is missing
// (TraceRecord.groovy, nf-commons Duration and MemoryUnit).
package nftrace

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Task is one task run, with what it asked for and what it used. Unknown
// numbers are -1.
type Task struct {
	Hash     string // ab/123456: the work dir's last two parts, shortened
	WorkDir  string
	JobID    string // Slurm's job id (trace.txt native_id), if known
	Name     string // PROCESS (tag), as Nextflow names the task
	Status   string
	Exit     string
	Submit   time.Time
	Realtime time.Duration // -1: unknown
	CPUPct   float64       // 100 = one CPU busy all the time
	PeakRSS  int64         // bytes
	PeakVMem int64
	ReqCPUs  int
	ReqMem   int64 // bytes

	Run    string // the run that executed it, if known (see Runs)
	RunHow string // how that is known: LinkLog, LinkTrace or LinkTime
}

// Process is a task's process, without its tag or Nextflow's job-name
// prefix, and with ":" written as "_" as in Slurm job names, so a trace
// and sacct name the same process alike: WF_ALIGN for "WF:ALIGN (s1)" and
// for the job "nf-WF_ALIGN_(s1)".
func Process(name string) string {
	s := strings.TrimSpace(name)
	s = strings.TrimPrefix(s, "nf-")
	if i := strings.LastIndexByte(s, '('); i > 0 && strings.HasSuffix(s, ")") {
		s = s[:i]
	}
	s = strings.TrimRight(s, " _")
	return strings.NewReplacer(":", "_", " ", "_").Replace(s)
}

// Unknown is a Task with every number unknown (-1).
func Unknown() Task { return unknown() }

func unknown() Task {
	return Task{Realtime: -1, CPUPct: -1, PeakRSS: -1, PeakVMem: -1, ReqCPUs: -1, ReqMem: -1}
}

// hashOf is a work dir's short hash: .../work/ab/123456789abc... -> ab/123456.
func hashOf(dir string) string {
	base := path.Base(dir)
	parent := path.Base(path.Dir(dir))
	if len(parent) == 2 && len(base) >= 6 && isHex(parent) && isHex(base) {
		return parent + "/" + base[:6]
	}
	return ""
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return s != ""
}

// ErrNotTrace: the file is not a .command.trace Nextflow wrote.
var ErrNotTrace = errors.New("not a Nextflow v2 .command.trace")

// ParseCommandTrace reads a .command.trace file into t.
func ParseCommandTrace(b []byte, t *Task) error {
	sc := bufio.NewScanner(bytes.NewReader(b))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			if line != "nextflow.trace/v2" {
				return ErrNotTrace
			}
			first = false
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			continue
		}
		switch k {
		case "realtime":
			t.Realtime = time.Duration(n) * time.Millisecond
		case "%cpu":
			t.CPUPct = n / 10
		case "peak_rss":
			t.PeakRSS = int64(n) * 1024
		case "peak_vmem":
			t.PeakVMem = int64(n) * 1024
		}
	}
	if first {
		return ErrNotTrace
	}
	return nil
}

var (
	sbatchCPUs   = regexp.MustCompile(`^#SBATCH\s+(?:-c|--cpus-per-task)[ =](\d+)`)
	sbatchMem    = regexp.MustCompile(`^#SBATCH\s+--mem[ =](\d+)([KMGT]?)`)
	sbatchMemCPU = regexp.MustCompile(`^#SBATCH\s+--mem-per-cpu[ =](\d+)([KMGT]?)`)
	sbatchName   = regexp.MustCompile(`^#SBATCH\s+(?:-J|--job-name)[ =](\S+)`)
	metaName     = regexp.MustCompile(`^### name:\s*(.+)$`)
)

// ParseCommandRun reads the task's name and the CPUs and memory it asked
// Slurm for from its .command.run. Nextflow leaves out -c for one CPU.
func ParseCommandRun(b []byte, t *Task) {
	sawSbatch, memPerCPU := false, int64(-1)
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "#SBATCH") {
			sawSbatch = true
		}
		if m := sbatchCPUs.FindStringSubmatch(line); m != nil {
			t.ReqCPUs, _ = strconv.Atoi(m[1])
		} else if m := sbatchMemCPU.FindStringSubmatch(line); m != nil {
			memPerCPU = mbytes(m[1], m[2])
		} else if m := sbatchMem.FindStringSubmatch(line); m != nil {
			t.ReqMem = mbytes(m[1], m[2])
		} else if m := sbatchName.FindStringSubmatch(line); m != nil && t.Name == "" {
			t.Name = m[1]
		} else if m := metaName.FindStringSubmatch(line); m != nil {
			t.Name = strings.Trim(strings.TrimSpace(m[1]), `'"`)
		}
	}
	if sawSbatch && t.ReqCPUs < 0 {
		t.ReqCPUs = 1
	}
	if memPerCPU >= 0 {
		t.ReqMem = memPerCPU * int64(max(1, t.ReqCPUs))
	}
}

// mbytes is a Slurm memory size (megabytes unless a unit says otherwise).
func mbytes(n, unit string) int64 {
	v, _ := strconv.ParseInt(n, 10, 64)
	switch unit {
	case "K":
		return v << 10
	case "G":
		return v << 30
	case "T":
		return v << 40
	}
	return v << 20
}

// ReadTaskDir reads a task's work dir (in fsys, a path without a leading
// /): its .command.trace, and its .command.run and .exitcode if there.
func ReadTaskDir(fsys fs.FS, dir string) (Task, error) {
	t := unknown()
	t.WorkDir, t.Hash = "/"+strings.TrimPrefix(dir, "/"), hashOf(dir)
	b, err := fs.ReadFile(fsys, path.Join(dir, ".command.trace"))
	if err != nil {
		return t, err
	}
	if err := ParseCommandTrace(b, &t); err != nil {
		return t, fmt.Errorf("%s: %w", t.WorkDir, err)
	}
	if b, err := fs.ReadFile(fsys, path.Join(dir, ".command.run")); err == nil {
		ParseCommandRun(b, &t)
	}
	if b, err := fs.ReadFile(fsys, path.Join(dir, ".exitcode")); err == nil {
		t.Exit = strings.TrimSpace(string(b))
		t.Status = "COMPLETED"
		if t.Exit != "0" {
			t.Status = "FAILED"
		}
	}
	return t, nil
}

// ParseTraceTxt reads a run's trace.txt (any fields, in any order, human
// or raw values). Rows that are not finished (status COMPLETED, FAILED,
// CACHED...) are kept; it is for the caller to choose.
func ParseTraceTxt(b []byte) ([]Task, error) {
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if len(lines) == 0 || !strings.Contains(lines[0], "\t") {
		return nil, errors.New("not a Nextflow trace file (no tab-separated header)")
	}
	col := map[string]int{}
	for i, h := range strings.Split(lines[0], "\t") {
		col[strings.TrimSpace(h)] = i
	}
	if _, ok := col["name"]; !ok {
		return nil, errors.New("not a Nextflow trace file (no name field)")
	}
	var out []Task
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "\t")
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(f) && f[i] != "-" {
				return strings.TrimSpace(f[i])
			}
			return ""
		}
		t := unknown()
		t.Hash, t.JobID, t.Name, t.Status, t.Exit = get("hash"), get("native_id"), get("name"), get("status"), get("exit")
		t.WorkDir = get("workdir")
		if t.Hash == "" && t.WorkDir != "" {
			t.Hash = hashOf(t.WorkDir)
		}
		if p := get("process"); p != "" && t.Name == "" {
			t.Name = p
		}
		if s := get("submit"); s != "" {
			t.Submit = parseDate(s)
		}
		if s := get("realtime"); s != "" {
			t.Realtime = ParseDuration(s)
		}
		if s := get("%cpu"); s != "" {
			t.CPUPct = parsePct(s)
		}
		t.PeakRSS, t.PeakVMem = ParseMemory(get("peak_rss")), ParseMemory(get("peak_vmem"))
		if s := get("cpus"); s != "" {
			t.ReqCPUs, _ = strconv.Atoi(s)
		}
		t.ReqMem = ParseMemory(get("memory"))
		out = append(out, t)
	}
	return out, nil
}

// ParseDuration reads Nextflow's durations: 123ms, 4.5s, 1h 2m 3s, 2d 3h,
// or a raw count of milliseconds. It is -1 when unreadable.
func ParseDuration(s string) time.Duration {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Duration(n) * time.Millisecond
	}
	var d time.Duration
	for _, part := range strings.Fields(s) {
		unit := strings.TrimLeft(part, "0123456789.")
		v, err := strconv.ParseFloat(strings.TrimSuffix(part, unit), 64)
		if err != nil {
			return -1
		}
		switch unit {
		case "ms":
			d += time.Duration(v * float64(time.Millisecond))
		case "s":
			d += time.Duration(v * float64(time.Second))
		case "m":
			d += time.Duration(v * float64(time.Minute))
		case "h":
			d += time.Duration(v * float64(time.Hour))
		case "d":
			d += time.Duration(v * 24 * float64(time.Hour))
		default:
			return -1
		}
	}
	return d
}

// ParseMemory reads Nextflow's sizes: 1.5 GB, 512 MB, 0, or raw bytes.
// It is -1 when missing or unreadable.
func ParseMemory(s string) int64 {
	if s == "" {
		return -1
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	num, unit, _ := strings.Cut(strings.TrimSpace(s), " ")
	v, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return -1
	}
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	for i, u := range units {
		if strings.EqualFold(unit, u) {
			return int64(math.Round(v * math.Pow(1024, float64(i))))
		}
	}
	return -1
}

func parsePct(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
	if err != nil {
		return -1
	}
	return v
}

// parseDate reads trace.txt's submit time: Nextflow's default
// "yyyy-MM-dd HH:mm:ss.SSS", or raw milliseconds since 1970.
func parseDate(s string) time.Time {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.UnixMilli(n)
	}
	for _, layout := range []string{"2006-01-02 15:04:05.000", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}
