package slurm

import (
	"strconv"
	"strings"
	"time"
)

// HistJob is a job from sacct, with what its steps add (MaxRSS).
type HistJob struct {
	ID        string // JobIDRaw
	DisplayID string // JobID: 1234_5 for an array task
	State     string // COMPLETED, FAILED, "CANCELLED by 1001", ...
	ExitCode  string // code:signal
	User      string
	Account   string
	Partition string
	Submit    time.Time
	Start     time.Time
	End       time.Time
	Elapsed   time.Duration
	TotalCPU  time.Duration // CPU time used, over all steps
	CPUs      int
	Nodes     string
	ReqMem    string // 4000Mn (per node) or 2Gc (per CPU), as sacct prints it
	MaxRSS    int64  // bytes, the largest of any step; -1 when no step says
	NodeList  string
	WorkDir   string // where the job ran from (a Nextflow task's work dir)
	Name      string
}

// BaseState is the state's first word: CANCELLED for "CANCELLED by 1001".
func (j HistJob) BaseState() string {
	s, _, _ := strings.Cut(j.State, " ")
	return s
}

// Finished: the job has ended.
func (j HistJob) Finished() bool {
	switch j.BaseState() {
	case "PENDING", "RUNNING", "REQUEUED", "RESIZING", "SUSPENDED":
		return false
	}
	return true
}

// ParseHistory reads the output of HistoryCmd: a line per job and one per
// step (JobIDRaw 1234.batch, 1234.0, ...), which are folded into their job.
// Jobs come in the order sacct printed them.
func ParseHistory(b []byte) ([]HistJob, error) {
	rows, bad := parsable(b, len(historyFields))
	var jobs []HistJob
	at := map[string]int{}
	type stepAcc struct {
		cpu    time.Duration
		hasCPU bool
	}
	steps := map[string]*stepAcc{}
	for _, f := range rows {
		raw := f[0]
		job, step, isStep := strings.Cut(raw, ".")
		_ = step
		if isStep {
			i, ok := at[job]
			if !ok {
				continue // a step whose job line is missing
			}
			if rss := Size(f[15]); rss > jobs[i].MaxRSS {
				jobs[i].MaxRSS = rss
			}
			acc := steps[job]
			if d, ok := Duration(trimFraction(f[11])); ok {
				acc.cpu += d
				acc.hasCPU = true
			}
			continue
		}
		j := HistJob{
			ID: raw, DisplayID: f[1], State: f[2], ExitCode: f[3], User: f[4], Account: f[5],
			Partition: f[6], Submit: Time(f[7]), Start: Time(f[8]), End: Time(f[9]),
			Nodes: f[13], ReqMem: f[14], MaxRSS: Size(f[15]), NodeList: none(f[16]), WorkDir: f[17], Name: f[18],
		}
		j.Elapsed, _ = Duration(f[10])
		j.TotalCPU, _ = Duration(trimFraction(f[11]))
		j.CPUs, _ = strconv.Atoi(f[12])
		at[raw] = len(jobs)
		steps[raw] = &stepAcc{}
		jobs = append(jobs, j)
	}
	for raw, i := range at {
		if acc := steps[raw]; jobs[i].TotalCPU == 0 && acc.hasCPU {
			jobs[i].TotalCPU = acc.cpu
		}
	}
	if bad > 0 {
		return jobs, &ParseError{"sacct", bad}
	}
	return jobs, nil
}

// ReqMemBytes is ReqMem for the whole job, in bytes: per node times the
// nodes, or per CPU times the CPUs. It is -1 when it cannot be read.
func (j HistJob) ReqMemBytes() int64 {
	s := j.ReqMem
	mult := int64(1)
	switch {
	case strings.HasSuffix(s, "n"):
		s, mult = strings.TrimSuffix(s, "n"), int64(max(1, leadingInt(j.Nodes)))
	case strings.HasSuffix(s, "c"):
		s, mult = strings.TrimSuffix(s, "c"), int64(max(1, j.CPUs))
	}
	if s == "" || s == "0" {
		return -1
	}
	b := Size(s)
	if b >= 0 && !strings.ContainsAny(s[len(s)-1:], "KMGTPkmgtp") {
		b <<= 20 // sacct's bare numbers are megabytes
	}
	if b < 0 {
		return -1
	}
	return b * mult
}

// parsable splits --parsable2 output ("|" between fields, none at the end)
// into rows of n fields; the last field takes the rest of its line.
func parsable(b []byte, n int) (rows [][]string, bad int) {
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.SplitN(line, "|", n)
		if len(f) < n {
			bad++
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		rows = append(rows, f)
	}
	return rows, bad
}

// trimFraction drops the milliseconds of a time like 01:02.345.
func trimFraction(s string) string {
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[:i]
	}
	return s
}

// Size reads a sacct size such as 2563580K, 1.50M or 12G (powers of
// 1024; a bare number is bytes). It is -1 for an empty field.
func Size(s string) int64 {
	if s == "" {
		return -1
	}
	mult := 1.0
	switch s[len(s)-1] {
	case 'K', 'k':
		mult = 1 << 10
	case 'M', 'm':
		mult = 1 << 20
	case 'G', 'g':
		mult = 1 << 30
	case 'T', 't':
		mult = 1 << 40
	case 'P', 'p':
		mult = 1 << 50
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return -1
	}
	return int64(v * mult)
}
