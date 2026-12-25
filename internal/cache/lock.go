package cache

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
)

// staleAfter is how old a writer's lock file must be before it is taken to
// be left over from a writer that died.
const staleAfter = 10 * time.Minute

// ErrBusy: another slurm-monitor is writing the cache.
var ErrBusy = errors.New("another slurm-monitor is writing the cache")

// Lock takes the writer's lock: a file beside the cache, made only if it
// is not there (an exclusive create works on NFS, where file locks may
// not). It returns the function that gives the lock back.
func (c *Cache) Lock() (unlock func(), err error) {
	if c.path == ":memory:" {
		return func() {}, nil
	}
	lock := c.path + ".lock"
	host, _ := os.Hostname()
	me := fmt.Sprintf("%s %d %s", host, os.Getpid(), time.Now().Format(time.RFC3339))
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, werr := f.WriteString(me + "\n")
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				os.Remove(lock)
				return nil, fmt.Errorf("cache lock %s: %w", lock, werr)
			}
			return func() { os.Remove(lock) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("cache lock %s: %w (--db can put the cache elsewhere)", lock, err)
		}
		st, serr := os.Stat(lock)
		if serr == nil && time.Since(st.ModTime()) > staleAfter {
			os.Remove(lock) // left over: take it
			continue
		}
		who, _ := os.ReadFile(lock)
		return nil, fmt.Errorf("%w (%s, lock file %s): try again shortly", ErrBusy, holder(string(who)), lock)
	}
	return nil, fmt.Errorf("%w (lock file %s)", ErrBusy, lock)
}

// holder says who a lock file's line names: "host 1234 since 10:02".
func holder(line string) string {
	f := strings.Fields(line)
	if len(f) < 3 {
		return "unknown writer"
	}
	pid, _ := strconv.Atoi(f[1])
	since := f[2]
	if t, err := time.Parse(time.RFC3339, f[2]); err == nil {
		since = t.Format("15:04")
	}
	return fmt.Sprintf("process %d on %s since %s", pid, f[0], since)
}

// LockWait is Lock, waiting up to wait for another writer to finish.
func (c *Cache) LockWait(wait time.Duration) (unlock func(), err error) {
	deadline := time.Now().Add(wait)
	for {
		unlock, err = c.Lock()
		if !errors.Is(err, ErrBusy) || !time.Now().Before(deadline) {
			return unlock, err
		}
		time.Sleep(min(250*time.Millisecond, time.Until(deadline)))
	}
}
