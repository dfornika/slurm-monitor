package slurm

import (
	"slices"
	"strconv"
	"strings"
)

// Node is one compute node, from the sinfo -N lines for it (one per
// partition it is in).
type Node struct {
	Name       string
	Partitions []string
	State      string // StateLong, with Slurm's flags: drained*, mixed~, ...
	CPUsAlloc  int
	CPUsIdle   int
	CPUsOther  int // down, drained, ...
	CPUsTotal  int
	Load       float64 // -1: not reported
	MemoryMB   int64
	AllocMemMB int64
	FreeMemMB  int64 // -1: not reported
	Gres       string
	Features   string
	Reason     string // why it is down or drained; "none" is cleared
}

// BaseState is the state without its flag characters (drained* -> drained)
// and in lower case.
func (n Node) BaseState() string {
	return BaseNodeState(n.State)
}

// BaseNodeState strips Slurm's state flags: * not responding, ~ powered
// off, # powering up, ! pending power down, % powering down, $ maintenance,
// @ pending reboot, ^ rebooting, - planned, + more states.
func BaseNodeState(s string) string {
	return strings.ToLower(strings.TrimRight(s, "*~#!%$@^-+"))
}

// ParseNodes reads the output of NodesCmd, joining the lines of a node.
// Nodes come in the order sinfo printed them.
func ParseNodes(b []byte) ([]Node, error) {
	rows, bad := records(b, len(sinfoNodeFields))
	var nodes []Node
	at := map[string]int{}
	for _, f := range rows {
		if i, ok := at[f[0]]; ok {
			if p := f[1]; p != "" && !slices.Contains(nodes[i].Partitions, p) {
				nodes[i].Partitions = append(nodes[i].Partitions, p)
			}
			continue
		}
		n := Node{Name: f[0], State: f[2], Gres: none(f[8]), Features: none(f[9]), Reason: none(f[10])}
		if f[1] != "" {
			n.Partitions = []string{f[1]}
		}
		// CPUsState: allocated/idle/other/total
		if c := strings.Split(f[3], "/"); len(c) == 4 {
			n.CPUsAlloc, _ = strconv.Atoi(c[0])
			n.CPUsIdle, _ = strconv.Atoi(c[1])
			n.CPUsOther, _ = strconv.Atoi(c[2])
			n.CPUsTotal, _ = strconv.Atoi(c[3])
		}
		n.Load = -1
		if l, err := strconv.ParseFloat(f[4], 64); err == nil {
			n.Load = l
		}
		n.MemoryMB, _ = strconv.ParseInt(f[5], 10, 64)
		n.AllocMemMB, _ = strconv.ParseInt(f[6], 10, 64)
		n.FreeMemMB = -1
		if m, err := strconv.ParseInt(f[7], 10, 64); err == nil {
			n.FreeMemMB = m
		}
		at[n.Name] = len(nodes)
		nodes = append(nodes, n)
	}
	if bad > 0 {
		return nodes, &ParseError{"sinfo", bad}
	}
	return nodes, nil
}

// none clears Slurm's placeholders for an empty field.
func none(s string) string {
	switch strings.ToLower(s) {
	case "(null)", "none", "n/a":
		return ""
	}
	return s
}
