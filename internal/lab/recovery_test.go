package lab

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"orionsoftware/gitautosync/internal/recovery"
)

// These fixtures use only new repositories under a private temporary root.
// Do not expose this test helper as a general repository adapter.
type captureFixture struct {
	r             *repo
	intent        recovery.Intent
	originalIndex []byte
	status        string
	paths         []string
}

func newCapture(t *testing.T) captureFixture {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux Git fixture only; no Windows native credit")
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
	g := func(index string, args ...string) string {
		t.Helper()
		v, e := r.git(index, args...)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	f := func(name, v string) {
		t.Helper()
		if e := r.file(name, v); e != nil {
			t.Fatal(e)
		}
	}
	g("", "init", "--object-format=sha1", "--initial-branch=main", "--template="+r.template)
	paths := []string{"dual.txt", "staged-delete.txt", "unstaged-delete.txt", "new staged.txt", "nuevo \u00f1.txt"}
	f(paths[0], "base\n")
	f(paths[1], "delete staged\n")
	f(paths[2], "delete unstaged\n")
	g("", "add", "--", paths[0], paths[1], paths[2])
	g("", "commit", "-m", "fixture base")
	base := g("", "rev-parse", "HEAD")
	f(paths[0], "staged version\n")
	f(paths[3], "staged new\n")
	if e = os.Remove(filepath.Join(r.path, paths[1])); e != nil {
		t.Fatal(e)
	}
	g("", "add", "--", paths[0], paths[1], paths[3])
	f(paths[0], "working version\n")
	f(paths[4], "untracked\n")
	if e = os.Remove(filepath.Join(r.path, paths[2])); e != nil {
		t.Fatal(e)
	}
	idx := filepath.Join(r.path, ".git", "index")
	before, e := os.ReadFile(idx)
	if e != nil {
		t.Fatal(e)
	}
	status := g("", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	staged := filepath.Join(r.root, "stage.index")
	if e = os.WriteFile(staged, before, 0600); e != nil {
		t.Fatal(e)
	}
	st := g(staged, "write-tree")
	sc := g(staged, "commit-tree", st, "-p", base, "-m", "staged fixture snapshot")
	work := filepath.Join(r.root, "work.index")
	g(work, "read-tree", base)
	g(work, "add", "-A", "--", paths[0], paths[1], paths[2], paths[3], paths[4])
	wt := g(work, "write-tree")
	wc := g(work, "commit-tree", wt, "-p", sc, "-m", "working fixture snapshot")
	var nonce [16]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(r.root, "fixture.identity")
	if e = os.WriteFile(marker, []byte(hex.EncodeToString(nonce[:])), 0600); e != nil {
		t.Fatal(e)
	}
	identity := fixtureIdentity(r)
	if identity == "" {
		t.Fatal("fixture identity unavailable")
	}
	i := recovery.Intent{Version: 1, Operation: hex.EncodeToString(nonce[:]), Repository: identity, Ref: recovery.Ref, Old: recovery.Zero, Base: base, StagedCommit: sc, StagedTree: st, Commit: wc, Tree: wt}
	if !i.Valid() {
		t.Fatal("invalid fixture intent")
	}
	return captureFixture{r, i, before, status, paths}
}

// Re-read identity from the fixture, rather than echoing the intent. This
// detects accidental replacement, not an adversary who can replace the marker.
func fixtureIdentity(r *repo) string {
	common, e := r.git("", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if e != nil {
		return ""
	}
	marker, e := os.ReadFile(filepath.Join(r.root, "fixture.identity"))
	if e != nil || len(marker) != 32 {
		return ""
	}
	if _, e = hex.DecodeString(string(marker)); e != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(common + "\x00" + string(marker)))
	return hex.EncodeToString(sum[:])
}
func (f captureFixture) observe(t *testing.T, returned bool) recovery.Observation {
	t.Helper()
	i := f.intent
	r := f.r
	o := recovery.Observation{Repository: fixtureIdentity(r), Ref: i.Ref, Returned: returned}
	commit, e := r.id("", "rev-parse", "--verify", i.Ref)
	if e != nil {
		return o
	}
	o.Present = true
	o.Commit = commit
	pairs := []struct {
		dst  *string
		spec string
	}{{&o.Tree, commit + "^{tree}"}, {&o.StagedCommit, commit + "^"}, {&o.StagedTree, commit + "^^{tree}"}, {&o.Base, commit + "^^"}}
	for _, p := range pairs {
		v, e := r.id("", "rev-parse", "--verify", p.spec)
		if e != nil {
			return o
		}
		*p.dst = v
	}
	o.Complete = true
	return o
}
func TestTwoLayerRestore(t *testing.T) {
	f := newCapture(t)
	r, i := f.r, f.intent
	g := func(rr *repo, index string, args ...string) string {
		t.Helper()
		v, e := rr.git(index, args...)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	g(r, "", "update-ref", i.Ref, i.Commit, i.Old)
	if got := recovery.Assess(i, f.observe(t, true)); got != recovery.ExactEvidence {
		t.Fatalf("evidence: %s", got)
	}
	if g(r, "", "rev-parse", "HEAD") != i.Base {
		t.Fatal("original HEAD changed")
	}
	original := g(r, "", "symbolic-ref", "HEAD")
	if original != "refs/heads/main" {
		t.Fatal("original branch changed")
	}
	after, e := os.ReadFile(filepath.Join(r.path, ".git", "index"))
	if e != nil || !bytes.Equal(after, f.originalIndex) {
		t.Fatal("original index changed")
	}
	if g(r, "", "status", "--porcelain=v1", "-z", "--untracked-files=all") != f.status {
		t.Fatal("original status changed")
	}
	// Materialize both layers in a NEW linked worktree with the original base.
	target := filepath.Join(r.root, "restauraci\u00f3n aislada")
	g(r, "", "worktree", "add", "--detach", "--no-checkout", target, i.Base)
	copy := *r
	copy.path = target
	g(&copy, "", "read-tree", i.StagedTree)
	private := filepath.Join(r.root, "restore.index")
	g(&copy, private, "read-tree", i.Tree)
	g(&copy, private, "checkout-index", "--all")
	if g(&copy, "", "rev-parse", "HEAD") != i.Base || g(&copy, "", "write-tree") != i.StagedTree {
		t.Fatal("restored base/staged tree differs")
	}
	if g(&copy, "", "status", "--porcelain=v1", "-z", "--untracked-files=all") != f.status {
		t.Fatal("restored staged/unstaged distinction differs")
	}
	for _, p := range f.paths {
		want, we := os.ReadFile(filepath.Join(r.path, p))
		got, ge := os.ReadFile(filepath.Join(target, p))
		if os.IsNotExist(we) && os.IsNotExist(ge) {
			continue
		}
		if we != nil || ge != nil || !bytes.Equal(want, got) {
			t.Fatalf("restored file differs: %s", p)
		}
	}
	after, e = os.ReadFile(filepath.Join(r.path, ".git", "index"))
	if e != nil || !bytes.Equal(after, f.originalIndex) {
		t.Fatal("restore mutated source index")
	}
}
func TestLostResponseReadOnlyReconcile(t *testing.T) {
	f := newCapture(t)
	i := f.intent
	// A serialized intent is round-tripped in the test only, not a durable ledger.
	data, e := json.Marshal(i)
	if e != nil {
		t.Fatal(e)
	}
	restored, e := recovery.ParseIntent(data)
	if e != nil || restored != i {
		t.Fatal("intent roundtrip mismatch")
	}
	if got := recovery.Assess(i, f.observe(t, true)); got != recovery.Uncertain {
		t.Fatalf("missing ref: %s", got)
	}
	// Run real Git, then deliberately discard the response in the fixture.
	if _, e = f.r.git("", "update-ref", i.Ref, i.Commit, i.Old); e != nil {
		t.Fatal(e)
	}
	if got := recovery.Assess(restored, f.observe(t, false)); got != recovery.Uncertain {
		t.Fatalf("unconfirmed return: %s", got)
	}
	for n := 0; n < 2; n++ {
		if got := recovery.Assess(restored, f.observe(t, true)); got != recovery.ExactEvidence {
			t.Fatalf("reconcile: %s", got)
		}
	}
	// External change in the disposable repository must not be overwritten.
	if _, e = f.r.git("", "update-ref", i.Ref, i.StagedCommit, i.Commit); e != nil {
		t.Fatal(e)
	}
	if got := recovery.Assess(restored, f.observe(t, true)); got == recovery.ExactEvidence {
		t.Fatal("changed ref accepted")
	}
	if got, e := f.r.id("", "rev-parse", i.Ref); e != nil || got != i.StagedCommit {
		t.Fatal("read-only reconcile rewrote ref")
	}
}
func TestConcurrentWorktreeCAS(t *testing.T) {
	f := newCapture(t)
	r, i := f.r, f.intent
	target := filepath.Join(r.root, "linked worktree")
	if _, e := r.git("", "worktree", "add", "--detach", target, i.Base); e != nil {
		t.Fatal(e)
	}
	other := *r
	other.path = target
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, p := range []struct {
		repo   *repo
		commit string
	}{{r, i.Commit}, {&other, i.StagedCommit}} {
		wg.Add(1)
		go func(p struct {
			repo   *repo
			commit string
		}) {
			defer wg.Done()
			<-start
			_, e := p.repo.git("", "update-ref", i.Ref, p.commit, i.Old)
			results <- e
		}(p)
	}
	close(start)
	wg.Wait()
	close(results)
	n := 0
	for e := range results {
		if e == nil {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("CAS winners %d", n)
	}
	got, e := r.id("", "rev-parse", i.Ref)
	if e != nil || (got != i.Commit && got != i.StagedCommit) {
		t.Fatal("unexpected winning ref")
	}
	if head, e := r.id("", "rev-parse", "HEAD"); e != nil || head != i.Base {
		t.Fatal("main moved")
	}
	if head, e := other.id("", "rev-parse", "HEAD"); e != nil || head != i.Base {
		t.Fatal("linked HEAD moved")
	}
}

func TestReplacedFixtureIdentity(t *testing.T) {
	f := newCapture(t)
	i := f.intent
	if _, e := f.r.git("", "update-ref", i.Ref, i.Commit, i.Old); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(f.r.root, "fixture.identity"), []byte("00000000000000000000000000000000"), 0600); e != nil {
		t.Fatal(e)
	}
	if got := recovery.Assess(i, f.observe(t, true)); got != recovery.Blocked {
		t.Fatalf("replacement not blocked: %s", got)
	}
}
