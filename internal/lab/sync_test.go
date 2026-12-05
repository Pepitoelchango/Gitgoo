package lab

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"orionsoftware/gitautosync/internal/syncplan"
)

const labBranch = "refs/heads/main"
const tracking = "refs/remotes/fixture/main"

type syncFixture struct{ a, b, bare *repo }

func mustGit(t *testing.T, r *repo, args ...string) string {
	t.Helper()
	v, e := r.git("", args...)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func mustFile(t *testing.T, r *repo, name, value string) {
	t.Helper()
	if e := r.file(name, value); e != nil {
		t.Fatal(e)
	}
}

// File transport is compiled ONLY in tests. There is no user input, remote
// registration, SSH/HTTP, hook, or custom refspec. Only the new bare fixture
// inside our private root is allowed. The normal lab still denies ALL transport.
func localTransport(r, bare *repo, op string) (string, error) {
	if r.root != bare.root || bare.path != filepath.Join(r.root, "remote bare") || (r.path != filepath.Join(r.root, "repo space") && r.path != filepath.Join(r.root, "second clone")) {
		return "", errors.New("invalid synthetic transport scope")
	}
	for _, p := range []string{r.root, r.path, bare.path} {
		resolved, e := filepath.EvalSymlinks(p)
		if e != nil || resolved != p {
			return "", errors.New("invalid fixture path")
		}
	}
	var args []string
	switch op {
	case "fetch":
		args = []string{"fetch", "--no-tags", "--no-recurse-submodules", "--no-auto-gc", "--no-write-fetch-head", "--", bare.path, labBranch + ":" + tracking}
	case "push":
		args = []string{"push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--", bare.path, labBranch + ":" + labBranch}
	case "observe":
		args = []string{"ls-remote", "--refs", "--exit-code", "--", bare.path, labBranch}
	case "clone":
		args = []string{"clone", "--no-local", "--no-tags", "--no-recurse-submodules", "--template=" + r.template, "--branch", "main", "--", bare.path, filepath.Join(r.root, "second clone")}
	default:
		return "", errors.New("unknown synthetic transport")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := r.command(ctx, "", append([]string{"-c", "protocol.file.allow=always"}, args...)...)
	cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL=file")
	out, e := cmd.Output()
	if e != nil {
		return "", errors.New("synthetic file transport failed: " + op)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}
func mustTransport(t *testing.T, r, bare *repo, op string) string {
	t.Helper()
	v, e := localTransport(r, bare, op)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func newSync(t *testing.T) syncFixture {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux synthetic Git transport only")
	}
	a, e := create()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := os.RemoveAll(a.root); e != nil {
			t.Error(e)
		}
	})
	bare := *a
	bare.path = filepath.Join(a.root, "remote bare")
	if e = os.Mkdir(bare.path, 0700); e != nil {
		t.Fatal(e)
	}
	mustGit(t, &bare, "init", "--bare", "--object-format=sha1", "--initial-branch=main", "--template="+a.template)
	mustGit(t, a, "init", "--object-format=sha1", "--initial-branch=main", "--template="+a.template)
	mustFile(t, a, "main.txt", "base\n")
	mustGit(t, a, "add", "--", "main.txt")
	mustGit(t, a, "commit", "-m", "fixture base")
	mustTransport(t, a, &bare, "push")
	mustTransport(t, a, &bare, "clone")
	b := *a
	b.path = filepath.Join(a.root, "second clone")
	for _, r := range []*repo{a, &b, &bare} {
		common := mustGit(t, r, "rev-parse", "--path-format=absolute", "--git-common-dir")
		var nonce [32]byte
		if _, e = rand.Read(nonce[:]); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(common, "gitgoo-fixture-id"), []byte(hex.EncodeToString(nonce[:])), 0600); e != nil {
			t.Fatal(e)
		}
	}
	return syncFixture{a, &b, &bare}
}
func syncIdentity(t *testing.T, r *repo) string {
	t.Helper()
	p := mustGit(t, r, "rev-parse", "--path-format=absolute", "--git-common-dir")
	b, e := os.ReadFile(filepath.Join(p, "gitgoo-fixture-id"))
	if e != nil || len(b) != 64 {
		t.Fatal("missing synthetic identity")
	}
	if _, e = hex.DecodeString(string(b)); e != nil {
		t.Fatal("invalid synthetic identity")
	}
	v := sha256.Sum256(append([]byte(p+"\x00"), b...))
	return hex.EncodeToString(v[:])
}
func syncScope(t *testing.T, r, bare *repo) syncplan.Scope {
	t.Helper()
	return syncplan.Scope{Repository: syncIdentity(t, r), Remote: syncIdentity(t, bare), Branch: labBranch}
}
func remoteHead(t *testing.T, r, bare *repo) string {
	t.Helper()
	v := mustTransport(t, r, bare, "observe")
	parts := strings.Split(v, "\t")
	if len(parts) != 2 || !oid.MatchString(parts[0]) || parts[0] == zero || parts[1] != labBranch {
		t.Fatal("invalid remote observation")
	}
	return parts[0]
}
func ancestor(t *testing.T, r *repo, a, b string) bool {
	t.Helper()
	if !oid.MatchString(a) || !oid.MatchString(b) {
		t.Fatal("invalid ancestry object")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e := r.command(ctx, "", "merge-base", "--is-ancestor", a, b).Run()
	if e == nil {
		return true
	}
	var exit *exec.ExitError
	if errors.As(e, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil {
		return false
	}
	t.Fatal("ancestry failed")
	return false
}
func syncObservation(t *testing.T, r, bare *repo) syncplan.Observation {
	t.Helper()
	local := mustGit(t, r, "rev-parse", "HEAD")
	remote := mustGit(t, r, "rev-parse", tracking)
	rel := syncplan.Divergent
	if local == remote {
		rel = syncplan.Equal
	} else if ancestor(t, r, local, remote) {
		rel = syncplan.Behind
	} else if ancestor(t, r, remote, local) {
		rel = syncplan.Ahead
	}
	return syncplan.Observation{Scope: syncScope(t, r, bare), Local: local, Remote: remote, LiveRemote: remoteHead(t, r, bare), Relation: rel, Complete: true, Clean: mustGit(t, r, "status", "--porcelain=v1", "-z", "--untracked-files=all") == "", Quiescent: true, OnBranch: mustGit(t, r, "symbolic-ref", "HEAD") == labBranch}
}
func addCommit(t *testing.T, r *repo, name, value string) string {
	t.Helper()
	mustFile(t, r, name, value)
	mustGit(t, r, "add", "--", name)
	mustGit(t, r, "commit", "-m", "synthetic change "+name)
	return mustGit(t, r, "rev-parse", "HEAD")
}
func indexBytes(t *testing.T, r *repo) []byte {
	t.Helper()
	p := mustGit(t, r, "rev-parse", "--path-format=absolute", "--git-path", "index")
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

// Recheck the exact observations immediately before the fixture-only merge.
// This is safe only for this quiescent single-owner fixture, not a live lock.
func integrateFixture(t *testing.T, r, bare *repo, expected syncplan.Observation) bool {
	t.Helper()
	now := syncObservation(t, r, bare)
	if now != expected || syncplan.Plan(expected.Scope, now) != syncplan.FastForwardCandidate || remoteHead(t, r, bare) != expected.Remote {
		return false
	}
	mustGit(t, r, "merge", "--ff-only", "--no-edit", expected.Remote)
	if mustGit(t, r, "rev-parse", "HEAD") != expected.Remote {
		t.Fatal("integration verification failed")
	}
	return true
}
func TestFetchFastForwardIsolation(t *testing.T) {
	f := newSync(t)
	base := mustGit(t, f.a, "rev-parse", "HEAD")
	mustGit(t, f.a, "update-ref", ref, base, zero)
	advance := addCommit(t, f.b, "new.txt", "remote update\n")
	mustTransport(t, f.b, f.bare, "push")
	before := indexBytes(t, f.a)
	mustTransport(t, f.a, f.bare, "fetch")
	if mustGit(t, f.a, "rev-parse", "HEAD") != base || !bytes.Equal(before, indexBytes(t, f.a)) || mustGit(t, f.a, "rev-parse", ref) != base {
		t.Fatal("fetch mutated source branch/index/private ref")
	}
	if _, e := os.Stat(filepath.Join(f.a.path, "new.txt")); !os.IsNotExist(e) {
		t.Fatal("fetch changed working tree")
	}
	o := syncObservation(t, f.a, f.bare)
	if o.Remote != advance || syncplan.Plan(o.Scope, o) != syncplan.FastForwardCandidate {
		t.Fatal("incorrect fast-forward plan")
	}
	if !integrateFixture(t, f.a, f.bare, o) {
		t.Fatal("fixture fast-forward rejected")
	}
	if got := mustGit(t, f.a, "status", "--porcelain=v1", "-z"); got != "" {
		t.Fatal("integration left dirty worktree")
	}
	if b, e := os.ReadFile(filepath.Join(f.a.path, "new.txt")); e != nil || string(b) != "remote update\n" {
		t.Fatal("incorrect worktree contents")
	}
	if mustGit(t, f.a, "rev-parse", ref) != base || mustGit(t, f.bare, "for-each-ref", "--format=%(refname)") != labBranch {
		t.Fatal("private ref altered or leaked")
	}
	if syncplan.Plan(o.Scope, syncObservation(t, f.a, f.bare)) != syncplan.Current {
		t.Fatal("not current after fast-forward")
	}
}
func TestDirtyBlocksIntegration(t *testing.T) {
	f := newSync(t)
	base := mustGit(t, f.a, "rev-parse", "HEAD")
	advance := addCommit(t, f.b, "remote.txt", "one\n")
	mustTransport(t, f.b, f.bare, "push")
	mustTransport(t, f.a, f.bare, "fetch")
	o := syncObservation(t, f.a, f.bare)
	if o.Remote != advance || syncplan.Plan(o.Scope, o) != syncplan.FastForwardCandidate {
		t.Fatal("bad fixture")
	}
	mustFile(t, f.a, "main.txt", "staged\n")
	mustGit(t, f.a, "add", "--", "main.txt")
	mustFile(t, f.a, "main.txt", "unstaged\n")
	mustFile(t, f.a, "untracked.txt", "keep\n")
	before := indexBytes(t, f.a)
	status := mustGit(t, f.a, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	mustTransport(t, f.a, f.bare, "fetch")
	if !bytes.Equal(before, indexBytes(t, f.a)) || status != mustGit(t, f.a, "status", "--porcelain=v1", "-z", "--untracked-files=all") {
		t.Fatal("fetch altered dirty index/worktree status")
	}
	dirty := syncObservation(t, f.a, f.bare)
	if syncplan.Plan(o.Scope, dirty) != syncplan.Dirty || integrateFixture(t, f.a, f.bare, o) || mustGit(t, f.a, "rev-parse", "HEAD") != base || !bytes.Equal(before, indexBytes(t, f.a)) || mustGit(t, f.a, "status", "--porcelain=v1", "-z", "--untracked-files=all") != status {
		t.Fatal("dirty integration mutated fixture")
	}
}
func TestRemoteDriftBlocksStaleFastForward(t *testing.T) {
	f := newSync(t)
	base := mustGit(t, f.a, "rev-parse", "HEAD")
	addCommit(t, f.b, "remote.txt", "one\n")
	mustTransport(t, f.b, f.bare, "push")
	mustTransport(t, f.a, f.bare, "fetch")
	o := syncObservation(t, f.a, f.bare)
	addCommit(t, f.b, "next.txt", "two\n")
	mustTransport(t, f.b, f.bare, "push")
	if syncplan.Plan(o.Scope, syncObservation(t, f.a, f.bare)) != syncplan.Uncertain || integrateFixture(t, f.a, f.bare, o) || mustGit(t, f.a, "rev-parse", "HEAD") != base {
		t.Fatal("stale remote observation was treated as fresh or integrated")
	}
	mustTransport(t, f.a, f.bare, "fetch")
	fresh := syncObservation(t, f.a, f.bare)
	if fresh.Remote == o.Remote || !integrateFixture(t, f.a, f.bare, fresh) {
		t.Fatal("fresh fast-forward failed")
	}
}
func TestDivergenceAndNonForcePush(t *testing.T) {
	f := newSync(t)
	local := addCommit(t, f.a, "local.txt", "local\n")
	remote := addCommit(t, f.b, "remote.txt", "remote\n")
	mustTransport(t, f.b, f.bare, "push")
	mustTransport(t, f.a, f.bare, "fetch")
	o := syncObservation(t, f.a, f.bare)
	if syncplan.Plan(o.Scope, o) != syncplan.Divergence || integrateFixture(t, f.a, f.bare, o) {
		t.Fatal("divergence not held")
	}
	if _, e := localTransport(f.a, f.bare, "push"); e == nil {
		t.Fatal("divergent non-force push succeeded")
	}
	if remoteHead(t, f.a, f.bare) != remote || mustGit(t, f.a, "rev-parse", "HEAD") != local {
		t.Fatal("divergent histories changed")
	}
}
func TestPublicationLostResponseAndPrivateRef(t *testing.T) {
	f := newSync(t)
	old := remoteHead(t, f.a, f.bare)
	candidate := addCommit(t, f.a, "candidate.txt", "candidate\n")
	// A private-only blob and tree must not travel with the official branch.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := f.a.command(ctx, "", "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader("synthetic private checkpoint payload\n")
	raw, e := cmd.Output()
	blob := strings.TrimSpace(string(raw))
	if e != nil || !oid.MatchString(blob) {
		t.Fatal("private blob creation failed")
	}
	index := filepath.Join(f.a.root, "private-publish-check.index")
	if _, e = f.a.git(index, "read-tree", candidate); e != nil {
		t.Fatal(e)
	}
	if _, e = f.a.git(index, "update-index", "--add", "--cacheinfo", "100644,"+blob+",private-fixture.txt"); e != nil {
		t.Fatal(e)
	}
	tree, e := f.a.id(index, "write-tree")
	if e != nil {
		t.Fatal(e)
	}
	private := mustGit(t, f.a, "commit-tree", tree, "-p", candidate, "-m", "private checkpoint not in official history")
	mustGit(t, f.a, "update-ref", ref, private, zero)
	mustTransport(t, f.a, f.bare, "fetch")
	o := syncObservation(t, f.a, f.bare)
	if syncplan.Plan(o.Scope, o) != syncplan.LocalAhead {
		t.Fatal("local ahead was treated as authorization")
	}
	i := publicationIntent(t, o.Scope, old, candidate)
	// Explicit synthetic fixture push, deliberately discard the successful reply.
	mustTransport(t, f.a, f.bare, "push")
	observed := syncplan.RemoteObservation{Scope: syncScope(t, f.a, f.bare), Head: remoteHead(t, f.a, f.bare), Complete: true, WriterExited: true}
	if syncplan.ReconcilePublication(i, observed) != syncplan.ObservedCandidate || syncplan.ReconcilePublication(i, observed) != syncplan.ObservedCandidate {
		t.Fatal("lost reply not reconciled")
	}
	if mustGit(t, f.bare, "for-each-ref", "--format=%(refname)") != labBranch {
		t.Fatal("private checkpoint escaped")
	}
	// Distinguish a real missing-object result from an arbitrary command error.
	check := f.bare.command(ctx, "", "cat-file", "--batch-check")
	check.Stdin = strings.NewReader(private + "\n" + tree + "\n" + blob + "\n")
	missing, e := check.Output()
	if e != nil || string(missing) != private+" missing\n"+tree+" missing\n"+blob+" missing\n" {
		t.Fatal("private-only Git objects were transferred or observation failed")
	}
	mustTransport(t, f.b, f.bare, "fetch")
	b := syncObservation(t, f.b, f.bare)
	if !integrateFixture(t, f.b, f.bare, b) {
		t.Fatal("second clone fast-forward failed")
	}
	next := addCommit(t, f.b, "next.txt", "after candidate\n")
	mustTransport(t, f.b, f.bare, "push")
	observed.Head = remoteHead(t, f.a, f.bare)
	if observed.Head != next || syncplan.ReconcilePublication(i, observed) != syncplan.Blocked {
		t.Fatal("advanced remote incorrectly confirmed")
	}
}

func TestUnavailableRemoteAndTransportScope(t *testing.T) {
	f := newSync(t)
	old := remoteHead(t, f.a, f.bare)
	candidate := addCommit(t, f.a, "candidate.txt", "keep\n")
	i := publicationIntent(t, syncScope(t, f.a, f.bare), old, candidate)
	// The normal lab must reject even the real synthetic file transport.
	if _, e := f.a.git("", "ls-remote", "--", f.bare.path, labBranch); e == nil {
		t.Fatal("normal lab unexpectedly permits transport")
	}
	wrong := *f.bare
	wrong.path = f.b.path
	if _, e := localTransport(f.a, &wrong, "observe"); e == nil {
		t.Fatal("wrong transport target accepted")
	}
	moved := f.bare.path + " unavailable"
	if e := os.Rename(f.bare.path, moved); e != nil {
		t.Fatal(e)
	}
	if _, e := localTransport(f.a, f.bare, "observe"); e == nil {
		t.Fatal("missing remote observation succeeded")
	}
	if got := syncplan.ReconcilePublication(i, syncplan.RemoteObservation{Scope: i.Scope, WriterExited: true}); got != syncplan.Uncertain {
		t.Fatal("unavailable remote treated as definitive")
	}
	if e := os.Rename(moved, f.bare.path); e != nil {
		t.Fatal(e)
	}
	if remoteHead(t, f.a, f.bare) != old || mustGit(t, f.a, "rev-parse", "HEAD") != candidate {
		t.Fatal("unavailability caused a write or lost local commit")
	}
}

func publicationIntent(t *testing.T, scope syncplan.Scope, old, candidate string) syncplan.Publication {
	t.Helper()
	var nonce [16]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		t.Fatal(e)
	}
	i := syncplan.Publication{Version: 1, Operation: hex.EncodeToString(nonce[:]), Scope: scope, Old: old, Candidate: candidate}
	if !i.Valid() {
		t.Fatal("invalid fixture publication")
	}
	return i
}

func TestDivergentCandidateWorktree(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		name := "clean_candidate"
		if conflict {
			name = "preserved_conflict"
		}
		t.Run(name, func(t *testing.T) {
			f := newSync(t)
			base := mustGit(t, f.a, "rev-parse", "HEAD")
			localPath, remotePath := "local.txt", "remote.txt"
			if conflict {
				localPath, remotePath = "main.txt", "main.txt"
			}
			local := addCommit(t, f.a, localPath, "local change\n")
			remote := addCommit(t, f.b, remotePath, "remote change\n")
			mustTransport(t, f.b, f.bare, "push")
			mustTransport(t, f.a, f.bare, "fetch")
			o := syncObservation(t, f.a, f.bare)
			if syncplan.Plan(o.Scope, o) != syncplan.Divergence || mustGit(t, f.a, "merge-base", local, remote) != base || mustGit(t, f.a, "rev-list", "--parents", "-n", "1", local) != local+" "+base {
				t.Fatal("not a single-commit divergent fixture")
			}
			before := indexBytes(t, f.a)
			status := mustGit(t, f.a, "status", "--porcelain=v1", "-z", "--untracked-files=all")
			path := filepath.Join(f.a.root, "isolated candidate")
			mustGit(t, f.a, "worktree", "add", "--detach", path, remote)
			work := *f.a
			work.path = path
			_, e := work.git("", "cherry-pick", "--no-edit", local)
			candidate := syncplan.PreparedCandidate{Scope: o.Scope, Source: local, Base: remote}
			obs := syncplan.CandidateObservation{Scope: syncScope(t, f.a, f.bare), Source: mustGit(t, f.a, "rev-parse", "HEAD"), Remote: remoteHead(t, f.a, f.bare), Commit: mustGit(t, &work, "rev-parse", "HEAD"), Complete: true, Quiescent: true, Detached: true}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := work.command(ctx, "", "symbolic-ref", "-q", "HEAD").Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || ctx.Err() != nil {
				t.Fatal("candidate detached HEAD not verified")
			}
			obs.Clean = mustGit(t, &work, "status", "--porcelain=v1", "-z", "--untracked-files=all") == ""
			obs.Conflict = mustGit(t, &work, "ls-files", "-u", "-z") != ""
			// Observe an exact pending cherry-pick identity; do not infer it from
			// any nonzero Git exit or the presence of unmerged files alone.
			pendingPath := mustGit(t, &work, "rev-parse", "--path-format=absolute", "--git-path", "CHERRY_PICK_HEAD")
			if _, statErr := os.Stat(pendingPath); statErr == nil {
				obs.CherryPickHead = mustGit(t, &work, "rev-parse", "--verify", "CHERRY_PICK_HEAD")
			} else if !os.IsNotExist(statErr) {
				t.Fatal("pending cherry-pick observation failed")
			}
			if conflict {
				if e == nil || !obs.Conflict || obs.CherryPickHead != local || syncplan.AssessCandidate(candidate, obs) != syncplan.CandidateConflict {
					t.Fatal("conflict not preserved")
				}
				if !strings.Contains(mustGit(t, &work, "status", "--porcelain=v1"), "UU main.txt") {
					t.Fatal("expected conflict status")
				}
			} else {
				if e != nil || obs.Conflict {
					t.Fatal("isolated candidate preparation failed")
				}
				candidate.Commit = obs.Commit
				candidate.Tree = mustGit(t, &work, "rev-parse", "HEAD^{tree}")
				obs.Tree = candidate.Tree
				obs.Parent = mustGit(t, &work, "rev-parse", "HEAD^")
				obs.SingleParent = mustGit(t, &work, "rev-list", "--parents", "-n", "1", "HEAD") == obs.Commit+" "+remote
				if syncplan.AssessCandidate(candidate, obs) != syncplan.CandidatePrepared {
					t.Fatal("candidate not verified")
				}
				for p, want := range map[string]string{localPath: "local change\n", remotePath: "remote change\n"} {
					b, e := os.ReadFile(filepath.Join(path, p))
					if e != nil || string(b) != want {
						t.Fatal("candidate contents differ")
					}
				}
				addCommit(t, f.b, "after.txt", "remote drift\n")
				mustTransport(t, f.b, f.bare, "push")
				obs.Remote = remoteHead(t, f.a, f.bare)
				if syncplan.AssessCandidate(candidate, obs) != syncplan.Blocked {
					t.Fatal("stale candidate treated as current")
				}
			}
			if mustGit(t, f.a, "rev-parse", "HEAD") != local || mustGit(t, f.a, "symbolic-ref", "HEAD") != labBranch || !bytes.Equal(before, indexBytes(t, f.a)) || mustGit(t, f.a, "status", "--porcelain=v1", "-z", "--untracked-files=all") != status {
				t.Fatal("candidate preparation altered source")
			}
			if got := mustGit(t, f.bare, "for-each-ref", "--format=%(refname)"); got != labBranch {
				t.Fatal("candidate published private refs")
			}
		})
	}
}
