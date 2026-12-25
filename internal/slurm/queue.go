package slurm

import (
	"strconv"
	"time"
)

// Job is one line of squeue.
type Job struct {
	ID        string // JobID: unique, also for each task of an array
	DisplayID string // JobArrayID: 1234_5, or 1234_[6-10] for pending tasks
	Partition string
	User      string
	Account   string
	QOS       string
	State     string // PENDING, RUNNING, COMPLETING, ...
	TimeUsed  string // as printed: 1-02:03:04
	TimeLimit string // as printed: UNLIMITED, 2-00:00:00
	Used      time.Duration
	Limit     time.Duration // -1: none
	Nodes     string        // "2", or a range for a pending job
	CPUs      int
	MinMemory string // 4G, 500M (per node or per CPU, as requested)
	Submit    time.Time
	Start     time.Time // actual, or expected for a pending job; zero if unknown
	Priority  int64
	Reason    string // ReasonList: "(Priority)" while pending, else the nodes
	Name      string
}

// NodeCount is the job's (least) node count.
func (j Job) NodeCount() int { return leadingInt(j.Nodes) }

// ParseQueue reads the output of QueueCmd. A *ParseError is returned with
// the jobs that could be read when some lines could not.
func ParseQueue(b []byte) ([]Job, error) {
	rows, bad := records(b, len(squeueFields))
	jobs := make([]Job, 0, len(rows))
	for _, f := range rows {
		j := Job{
			ID: f[0], DisplayID: f[1], Partition: f[2], User: f[3], Account: f[4],
			QOS: f[5], State: f[6], TimeUsed: f[7], TimeLimit: f[8], Nodes: f[9],
			MinMemory: f[11], Submit: Time(f[12]), Start: Time(f[13]), Reason: f[15],
			Name: f[16],
		}
		j.Used, _ = Duration(f[7])
		if d, ok := Duration(f[8]); ok {
			j.Limit = d
		} else {
			j.Limit = -1
		}
		j.CPUs, _ = strconv.Atoi(f[10])
		j.Priority, _ = strconv.ParseInt(f[14], 10, 64)
		if j.DisplayID == "" || j.DisplayID == "N/A" {
			j.DisplayID = j.ID
		}
		jobs = append(jobs, j)
	}
	if bad > 0 {
		return jobs, &ParseError{"squeue", bad}
	}
	return jobs, nil
}
