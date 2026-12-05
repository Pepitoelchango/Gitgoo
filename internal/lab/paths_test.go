package lab

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParsePaths(t *testing.T) {
	root := t.TempDir()
	for _, s := range []string{"", "relative\nrelative", root + "\n", root + "\n" + root + "\nextra", root + "\r\n" + root, root + "\x00\n" + root} {
		if _, e := parsePaths(s); e == nil {
			t.Fatal("accepted malformed observation")
		}
	}
	idx := filepath.Join(root, "index")
	if p, e := parsePaths(root + "\n" + idx); e != nil || p.common != root || p.index != idx {
		t.Fatal(p, e)
	}
}
func pathFixture(t testing.TB) *repo {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux synthetic fixture only")
	}
	r, e := create()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := os.RemoveAll(r.root); e != nil {
			t.Error(e)
		}
	})
	p := filepath.Join(r.root, "proyecto con espacios y tildes \u00e1\u00f1")
	if e := os.Rename(r.path, p); e != nil {
		t.Fatal(e)
	}
	r.path = p
	if _, e := r.git("", "init", "--object-format=sha1", "--initial-branch=main", "--template="+r.template); e != nil {
		t.Fatal(e)
	}
	return r
}
func separatePaths(t testing.TB, r *repo) repoPaths {
	t.Helper()
	a, e := r.git("", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if e != nil {
		t.Fatal(e)
	}
	b, e := r.git("", "rev-parse", "--path-format=absolute", "--git-path", "index")
	if e != nil {
		t.Fatal(e)
	}
	return repoPaths{filepath.Clean(a), filepath.Clean(b)}
}
func TestBatchedPathsUnicode(t *testing.T) {
	r := pathFixture(t)
	want := separatePaths(t, r)
	got, e := r.paths()
	if e != nil || got != want {
		t.Fatal(got, want, e)
	}
}
func BenchmarkPaths(b *testing.B) {
	r := pathFixture(b)
	b.Run("separate", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			separatePaths(b, r)
		}
	})
	b.Run("batched", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, e := r.paths(); e != nil {
				b.Fatal(e)
			}
		}
	})
}
