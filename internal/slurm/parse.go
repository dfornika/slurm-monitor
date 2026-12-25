package slurm

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// records splits -O output into rows of n fields. Each field ends in "|";
// the last field takes the rest of its line, "|" and all. Lines with too
// few fields are counted, not returned.
func records(b []byte, n int) (rows [][]string, bad int) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		line = strings.TrimSuffix(line, "|")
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

// ParseError reports lines that could not be read; the rest were.
type ParseError struct {
	Cmd string
	Bad int
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("%s: %d line(s) not understood", e.Cmd, e.Bad)
}

// Duration parses Slurm's [days-]hours:minutes:seconds (also minutes:seconds
// and a bare minutes count). ok is false for UNLIMITED, N/A, INVALID and
// the like.
func Duration(s string) (d time.Duration, ok bool) {
	days := 0
	if a, b, found := strings.Cut(s, "-"); found {
		n, err := strconv.Atoi(a)
		if err != nil {
			return 0, false
		}
		days, s = n, b
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 || s == "" {
		return 0, false
	}
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return 0, false
		}
		nums[i] = n
	}
	var h, m, sec int
	switch len(nums) {
	case 1:
		if days > 0 {
			h = nums[0] // days-hours
		} else {
			m = nums[0]
		}
	case 2:
		if days > 0 {
			h, m = nums[0], nums[1] // days-hours:minutes
		} else {
			m, sec = nums[0], nums[1]
		}
	case 3:
		h, m, sec = nums[0], nums[1], nums[2]
	}
	return time.Duration(((days*24+h)*60+m)*60+sec) * time.Second, true
}

// Time parses Slurm's standard time stamp (SLURM_TIME_FORMAT=standard), in
// the local time zone. It is zero for N/A, Unknown, None and the like.
func Time(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02T15:04:05", s, time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

// leadingInt is the number a field starts with ("2-4" nodes: 2), or 0.
func leadingInt(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

var versionRe = regexp.MustCompile(`\d+\.\d+(\.\d+)?`)

// ParseVersion reads `sinfo --version` ("slurm 20.11.8").
func ParseVersion(b []byte) string {
	if v := versionRe.Find(b); v != nil {
		return string(v)
	}
	return strings.TrimSpace(string(b))
}

// Record is one line of `scontrol show <thing> -o`: its Key=Value pairs in
// the order printed.
type Record []KV

type KV struct{ Key, Value string }

// Get is the value of key, or "".
func (r Record) Get(key string) string {
	for _, kv := range r {
		if kv.Key == key {
			return kv.Value
		}
	}
	return ""
}

var keyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_:/.\-]*=`)

// ParseOneliner reads `scontrol show job|node|partition -o` output. Values
// may hold spaces (Reason=Not responding): a word that does not start
// with Key= belongs to the value before it.
func ParseOneliner(b []byte) []Record {
	var out []Record
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var rec Record
		for _, w := range strings.Fields(sc.Text()) {
			if keyRe.MatchString(w) || len(rec) == 0 {
				k, v, _ := strings.Cut(w, "=")
				rec = append(rec, KV{k, v})
			} else {
				rec[len(rec)-1].Value += " " + w
			}
		}
		if len(rec) > 0 {
			out = append(out, rec)
		}
	}
	return out
}
