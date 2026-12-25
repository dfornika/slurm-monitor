package slurm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTailFS(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	os.WriteFile(p, []byte("0123456789"), 0o644)
	b, size, err := TailFS(os.DirFS("/"), p, 4)
	if err != nil || string(b) != "6789" || size != 10 {
		t.Errorf("%q %d %v", b, size, err)
	}
	if _, _, err := TailFS(os.DirFS("/"), dir, 4); err == nil {
		t.Error("a dir should not be read")
	}
	mem := fstest.MapFS{"a/f": {Data: []byte("abcdef")}}
	if b, size, _ := TailFS(mem, "/a/f", 3); string(b) != "def" || size != 6 {
		t.Errorf("%q %d", b, size)
	}
}

func TestListDir(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "data.txt"), []byte("12345"), 0o644)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.Symlink(filepath.Join(dir, "data.txt"), filepath.Join(dir, "in.txt"))
	os.Symlink("/nowhere/at/all", filepath.Join(dir, "gone.txt"))
	es, err := ListDir(os.DirFS("/"), dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range es {
		got[e.Name] = e
	}
	if e := got["in.txt"]; e.Link != filepath.Join(dir, "data.txt") || e.Size != 5 || e.Dir {
		t.Errorf("a link: %+v", e)
	}
	if e := got["gone.txt"]; e.Link != "/nowhere/at/all" || e.Size != -1 {
		t.Errorf("a broken link: %+v", e)
	}
	if e := got["sub"]; !e.Dir || e.Link != "" {
		t.Errorf("a dir: %+v", e)
	}
	if e := got["data.txt"]; e.Size != 5 || e.ModTime.IsZero() {
		t.Errorf("a file: %+v", e)
	}
}

func TestLinkFS(t *testing.T) {
	l := LinkFS{fstest.MapFS{"w/in.fq.symlink": {Data: []byte("/data/in.fq\n")}, "w/out.txt": {Data: []byte("x")}}}
	es, err := ListDir(l, "/w")
	if err != nil || len(es) != 2 {
		t.Fatalf("%+v %v", es, err)
	}
	for _, e := range es {
		if e.Name == "in.fq" && e.Link != "/data/in.fq" {
			t.Errorf("%+v", e)
		}
		if strings.HasSuffix(e.Name, ".symlink") {
			t.Errorf("the .symlink file should show as its link: %+v", e)
		}
	}
}
