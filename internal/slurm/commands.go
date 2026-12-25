// Package slurm runs Slurm's read-only client commands (squeue, sinfo,
// scontrol, sacct) and parses their delimited text output.
//
// Everything here targets Slurm 20.11, which has no --json output. squeue and
// sinfo are asked for their long formats (-O) with each field written as
// "Field:|": a size of 0 prints the value whole and unpadded, and "|" is the
// suffix after it (src/squeue/opts.c and print.c at slurm-20-11-8-1). The
// field that can hold free text comes last, so a "|" inside it is kept.
package slurm

import (
	"fmt"
	"strings"
	"time"
)

// Cmd is one command the monitor runs, and the file its output is kept in
// by scripts/capture-fixtures.sh (and read from by the fake runner).
type Cmd struct {
	Name    string
	Args    []string
	Fixture string
	Timeout time.Duration // 0: the runner's own
}

func (c Cmd) String() string { return c.Name + " " + strings.Join(c.Args, " ") }

// longFormat is fields as an -O list, each "Field:|".
func longFormat(fields []string) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = f + ":|"
	}
	return strings.Join(parts, ",")
}

// squeueFields are the queue's columns, in the order they are printed.
// Name is last: it is the only one a user writes freely.
var squeueFields = []string{
	"JobID", "JobArrayID", "Partition", "UserName", "Account", "QOS", "State",
	"TimeUsed", "TimeLimit", "NumNodes", "NumCPUs", "MinMemory", "SubmitTime",
	"StartTime", "PriorityLong", "ReasonList", "Name",
}

// sinfoNodeFields are the node table's columns (sinfo -N: one line per node
// and partition). Reason is last: an administrator writes it freely.
var sinfoNodeFields = []string{
	"NodeList", "PartitionName", "StateLong", "CPUsState", "CPUsLoad", "Memory",
	"AllocMem", "FreeMem", "Gres", "Features", "Reason",
}

// SqueueFormat and SinfoNodeFormat are the -O arguments, also written out
// in scripts/capture-fixtures.sh (a test checks that they agree).
var (
	SqueueFormat    = longFormat(squeueFields)
	SinfoNodeFormat = longFormat(sinfoNodeFields)
)

// The commands the monitor runs. All of them only read.
var (
	VersionCmd = Cmd{Name: "sinfo", Args: []string{"--version"}, Fixture: "sinfo-version.txt"}
	QueueCmd   = Cmd{Name: "squeue", Args: []string{"--noheader", "-O", SqueueFormat}, Fixture: "squeue.txt"}
	NodesCmd   = Cmd{Name: "sinfo", Args: []string{"--noheader", "-N", "-O", SinfoNodeFormat}, Fixture: "sinfo-nodes.txt"}
	// PriorityCmd: one line per pending job and partition, fields
	// separated by "|" (a field with no size is printed whole:
	// src/sprio/print.c at slurm-20-11-8-1).
	PriorityCmd = Cmd{Name: "sprio", Args: []string{"--noheader", "-o", PriorityFormat}, Fixture: "sprio.txt"}
)

// PriorityFormat: job id, partition, user, priority, then the weighted
// factors: age, association, fair-share, job size, partition, QOS, TRES.
const PriorityFormat = "%i|%r|%u|%Y|%A|%B|%F|%J|%P|%Q|%T"

// ConfigCmd is `scontrol show config`, for settings that change what the
// monitor can show (JobAcctGatherType: whether job usage is recorded).
var ConfigCmd = Cmd{Name: "scontrol", Args: []string{"show", "config"}, Fixture: "scontrol-config.txt"}

// JobCmd is `scontrol -o show job ID`: one line of Key=Value pairs per job
// (for an array's pending record, also each of its tasks). The fixture
// holds every job, as `scontrol -o show job` prints them.
func JobCmd(id string) Cmd {
	args := []string{"-o", "show", "job"}
	if id != "" {
		args = append(args, id)
	}
	return Cmd{Name: "scontrol", Args: args, Fixture: "scontrol-jobs.txt"}
}

// historyFields are sacct's columns; JobName, the free text, is last.
var historyFields = []string{
	"JobIDRaw", "JobID", "State", "ExitCode", "User", "Account", "Partition",
	"Submit", "Start", "End", "Elapsed", "TotalCPU", "NCPUS", "NNodes", "ReqMem",
	"MaxRSS", "NodeList", "WorkDir", "JobName",
}

// HistoryFormat is sacct's --format argument.
var HistoryFormat = strings.Join(historyFields, ",")

// HistoryCmd is sacct for the jobs of user ("" = all users) since `hours`
// ago, with their steps (MaxRSS is a step's). It can be slow over long
// windows, so it gets more time.
func HistoryCmd(user string, hours int) Cmd {
	args := []string{"--noheader", "--parsable2", "--starttime", fmt.Sprintf("now-%dhours", hours)}
	if user == "" {
		args = append(args, "--allusers")
	} else {
		args = append(args, "--user", user)
	}
	args = append(args, "--format", HistoryFormat)
	return Cmd{Name: "sacct", Args: args, Fixture: "sacct.txt", Timeout: 2 * time.Minute}
}
