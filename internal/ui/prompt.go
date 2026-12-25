package ui

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// The import prompt's path editing: pasting, ~, and Tab completion.

// pasted is pasted text as a line for a prompt: the first line, without
// control characters (a paste with a newline at its end is common).
func pasted(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		rest := strings.TrimSpace(s[i:])
		s = s[:i]
		if s == "" {
			s = strings.SplitN(rest, "\n", 2)[0]
		}
	}
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// expandHome turns a leading ~ or ~/ into the home directory.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	return filepath.Join(home, p[1:])
}

// complete completes the path being typed in text, as a shell does: one
// match is filled in (with a / after a directory), several are filled in
// to what they share, and when that adds nothing their names are returned
// for the hint line. files is where paths are read, nil for the file system (where ~ is
// the home directory and a relative path starts in the current directory).
func complete(files fs.FS, text string) (string, []string) {
	dir, base := splitPath(text)
	entries, err := readDir(files, dir)
	if err != nil {
		return text, nil
	}
	var names []string
	isDir := map[string]bool{}
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, base) || strings.HasPrefix(n, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		names = append(names, n)
		isDir[n] = e.IsDir() || e.Type()&fs.ModeSymlink != 0 && dirAt(files, dir, n)
	}
	slices.Sort(names)
	switch len(names) {
	case 0:
		return text, nil
	case 1:
		n := names[0]
		if isDir[n] {
			n += "/"
		}
		return text[:len(text)-len(base)] + n, nil
	}
	common := names[0]
	for _, n := range names[1:] {
		for !strings.HasPrefix(n, common) {
			common = common[:len(common)-1]
		}
	}
	if done := text[:len(text)-len(base)] + common; done != text {
		return done, nil // filled in some: the matches next time
	}
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = n
		if isDir[n] {
			shown[i] += "/"
		}
	}
	return text, shown
}

// splitPath splits text into the directory to list and the start of the
// name being typed.
func splitPath(text string) (dir, base string) {
	i := strings.LastIndexByte(text, '/')
	if i < 0 {
		if text == "~" {
			return "~", ""
		}
		return "", text
	}
	dir = text[:i+1]
	return dir, text[i+1:]
}

func readDir(files fs.FS, dir string) ([]fs.DirEntry, error) {
	if files == nil {
		d := expandHome(strings.TrimSuffix(dir, "/"))
		if dir == "/" {
			d = "/"
		}
		if d == "" {
			d = "."
		}
		return os.ReadDir(d)
	}
	d := path.Clean(strings.TrimSuffix(dir, "/"))
	if dir == "" {
		d = "."
	}
	return fs.ReadDir(files, d)
}

func dirAt(files fs.FS, dir, name string) bool {
	if files == nil {
		st, err := os.Stat(filepath.Join(expandHome(dir), name))
		return err == nil && st.IsDir()
	}
	st, err := fs.Stat(files, path.Join(path.Clean("./"+dir), name))
	return err == nil && st.IsDir()
}
