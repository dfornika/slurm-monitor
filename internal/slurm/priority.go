package slurm

import (
	"strconv"
	"strings"
)

// Prio is a pending job's priority in one partition, from sprio, with the
// weighted factors that add up to it.
type Prio struct {
	ID        string
	Partition string
	User      string
	Priority  float64
	Age       float64
	Assoc     float64
	FairShare float64
	JobSize   float64
	PartPrio  float64
	QOS       float64
	TRES      string // weighted TRES factors, as printed (cpu=12,mem=3)
}

// ParsePriority reads the output of PriorityCmd.
func ParsePriority(b []byte) ([]Prio, error) {
	rows, bad := parsable(b, 11)
	out := make([]Prio, 0, len(rows))
	num := func(s string) float64 {
		v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v
	}
	for _, f := range rows {
		out = append(out, Prio{
			ID: f[0], Partition: f[1], User: f[2], Priority: num(f[3]), Age: num(f[4]),
			Assoc: num(f[5]), FairShare: num(f[6]), JobSize: num(f[7]), PartPrio: num(f[8]),
			QOS: num(f[9]), TRES: none(f[10]),
		})
	}
	if bad > 0 {
		return out, &ParseError{"sprio", bad}
	}
	return out, nil
}

// JobRecord is the record of job id among `scontrol -o show job` records
// (an array's line may come with its tasks'), or nil.
func JobRecord(recs []Record, id string) Record {
	for _, r := range recs {
		if r.Get("JobId") == id {
			return r
		}
	}
	return nil
}
