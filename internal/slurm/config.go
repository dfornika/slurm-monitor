package slurm

import (
	"bufio"
	"bytes"
	"strings"
)

// Config is `scontrol show config`: each "Key = Value" line.
type Config map[string]string

// ParseConfig reads the output of ConfigCmd.
func ParseConfig(b []byte) Config {
	c := Config{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		if k = strings.TrimSpace(k); k != "" && !strings.ContainsAny(k, " \t") {
			c[k] = strings.TrimSpace(v)
		}
	}
	return c
}

// UsageRecorded: the cluster records jobs' CPU time and memory use, so
// sacct can report them (JobAcctGatherType is not jobacct_gather/none).
// ok is false when the setting is not shown.
func (c Config) UsageRecorded() (recorded, ok bool) {
	t, ok := c["JobAcctGatherType"]
	if !ok {
		return false, false
	}
	return t != "" && t != "jobacct_gather/none" && t != "(null)", true
}
