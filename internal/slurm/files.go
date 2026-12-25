package slurm

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
)

// Reading the files of a job (its output, its work dir) through an fs.FS
// rooted at /: os.DirFS("/") on a cluster, the demo's files in the demo.

// FSPath is an absolute path as a path in an fs.FS rooted at /.
func FSPath(p string) string {
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if p == "" {
		return "."
	}
	return p
}

// TailFS reads the last max bytes of the file at path (absolute) in fsys,
// and says how big the whole file is.
func TailFS(fsys fs.FS, p string, max int64) ([]byte, int64, error) {
	f, err := fsys.Open(FSPath(p))
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if st.IsDir() {
		return nil, 0, &fs.PathError{Op: "read", Path: p, Err: errors.New("is a directory")}
	}
	size := st.Size()
	if s, ok := f.(io.Seeker); ok && size > max {
		if _, err := s.Seek(size-max, io.SeekStart); err != nil {
			return nil, size, err
		}
		b, err := io.ReadAll(io.LimitReader(f, max))
		return b, size, err
	}
	b, err := io.ReadAll(f)
	if int64(len(b)) > max {
		b = b[int64(len(b))-max:]
	}
	return b, size, err
}

// Entry is a file in a directory listing.
type Entry struct {
	Name    string
	Size    int64 // the file's, or the linked file's; -1 if unknown
	Dir     bool
	Link    string // where a symbolic link points ("" for none)
	ModTime time.Time
}

// ListDir lists the directory at path (absolute) in fsys, following
// symbolic links for sizes when it can, and saying where they point when
// fsys can read links (os.DirFS can).
func ListDir(fsys fs.FS, p string) ([]Entry, error) {
	des, err := fs.ReadDir(fsys, FSPath(p))
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		e := Entry{Name: de.Name(), Size: -1, Dir: de.IsDir()}
		name := path.Join(FSPath(p), de.Name())
		if info, err := de.Info(); err == nil {
			e.ModTime = info.ModTime()
			if !e.Dir && info.Mode().Type() == 0 {
				e.Size = info.Size()
			}
		}
		if de.Type()&fs.ModeSymlink != 0 {
			e.Link = "?"
			if rl, ok := fsys.(fs.ReadLinkFS); ok {
				if to, err := rl.ReadLink(name); err == nil {
					e.Link = to
				}
			}
			if st, err := fs.Stat(fsys, name); err == nil { // the linked file
				e.Dir = st.IsDir()
				if !e.Dir {
					e.Size = st.Size()
				}
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// LinkFS shows each file NAME.symlink in its FS as a symbolic link NAME
// pointing where the file's contents say: the demo's fixtures, which
// go:embed cannot hold real links in.
type LinkFS struct{ fs.FS }

const linkSuffix = ".symlink"

func (l LinkFS) ReadDir(name string) ([]fs.DirEntry, error) {
	des, err := fs.ReadDir(l.FS, name)
	if err != nil {
		return nil, err
	}
	for i, de := range des {
		if n, ok := strings.CutSuffix(de.Name(), linkSuffix); ok && !de.IsDir() {
			des[i] = linkEntry{n}
		}
	}
	return des, nil
}

func (l LinkFS) ReadLink(name string) (string, error) {
	b, err := fs.ReadFile(l.FS, name+linkSuffix)
	if err != nil {
		return "", &fs.PathError{Op: "readlink", Path: name, Err: fs.ErrNotExist}
	}
	return strings.TrimSpace(string(b)), nil
}

func (l LinkFS) Lstat(name string) (fs.FileInfo, error) {
	if _, err := fs.Stat(l.FS, name+linkSuffix); err == nil {
		return linkEntry{path.Base(name)}, nil
	}
	return fs.Stat(l.FS, name)
}

func (l LinkFS) Sub(dir string) (fs.FS, error) {
	sub, err := fs.Sub(l.FS, dir)
	return LinkFS{sub}, err
}

// linkEntry is a link whose target is not in the FS.
type linkEntry struct{ name string }

func (e linkEntry) Name() string               { return e.name }
func (e linkEntry) IsDir() bool                { return false }
func (e linkEntry) Type() fs.FileMode          { return fs.ModeSymlink }
func (e linkEntry) Info() (fs.FileInfo, error) { return e, nil }
func (e linkEntry) Size() int64                { return 0 }
func (e linkEntry) Mode() fs.FileMode          { return fs.ModeSymlink | 0o777 }
func (e linkEntry) ModTime() time.Time         { return time.Time{} }
func (e linkEntry) Sys() any                   { return nil }
