package collect

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// LockFile keeps a second collect from writing the same directory.
const LockFile = "collect.lock"

// lockInfo is what the lock file says about its holder.
type lockInfo struct {
	Host    string    `json:"host"`
	PID     int       `json:"pid"`
	User    string    `json:"user"`
	Started time.Time `json:"started"`
}

// ErrRunning: another collect writes the directory.
var ErrRunning = errors.New("another slurm-monitor collect is running")

// Lock is a held collect lock.
type Lock struct {
	path string
	info lockInfo
}

// TakeLock takes dir's collect lock. A lock left by a collect that has
// stopped is taken over: one on this host whose process is gone, or one
// (on any host) not refreshed for stale. The lock is made with an
// exclusive create, which works on NFS.
func TakeLock(dir, user string, stale time.Duration) (*Lock, error) {
	host, _ := os.Hostname()
	l := &Lock{path: filepath.Join(dir, LockFile), info: lockInfo{host, os.Getpid(), user, time.Now()}}
	b, _ := json.Marshal(l.info)
	for try := 0; try < 2; try++ {
		f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, werr := f.Write(append(b, '\n'))
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				os.Remove(l.path)
				return nil, werr
			}
			return l, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		var other lockInfo
		raw, _ := os.ReadFile(l.path)
		json.Unmarshal(raw, &other)
		st, serr := os.Stat(l.path)
		gone := other.Host == host && other.PID > 0 && !alive(other.PID)
		old := serr == nil && time.Since(st.ModTime()) > stale
		if gone || old {
			os.Remove(l.path)
			continue
		}
		return nil, fmt.Errorf("%w for %s: process %d of %s on %s, since %s (lock file %s)", ErrRunning, dir,
			other.PID, other.User, other.Host, other.Started.Local().Format("Jan 2 15:04"), l.path)
	}
	return nil, fmt.Errorf("%w for %s (lock file %s)", ErrRunning, dir, l.path)
}

// alive: a process pid runs on this host.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// Touch shows the lock is still held (its time is what makes it stale).
func (l *Lock) Touch() error {
	now := time.Now()
	return os.Chtimes(l.path, now, now)
}

// Release gives the lock back, if it is still this collect's.
func (l *Lock) Release() {
	var now lockInfo
	raw, err := os.ReadFile(l.path)
	if err == nil && json.Unmarshal(raw, &now) == nil && now.PID == l.info.PID && now.Host == l.info.Host {
		os.Remove(l.path)
	}
}
