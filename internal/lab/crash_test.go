package lab

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"orionsoftware/gitautosync/internal/recovery"
	"orionsoftware/gitautosync/internal/syncplan"
)

// This is a process-crash fixture, NOT a substitute journal or database.
// Persist only a canonical synthetic intent, including file and directory sync,
// so the parent can reopen it after the owner process is killed.
func persistCrashIntent(r *repo, i any) error {
	data, e := json.Marshal(i)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(r.root, "crash.intent.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	d, e := os.Open(r.root)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

func crashChild(t *testing.T, phase string) {
	t.Helper()
	if phase != "before_git" && phase != "after_git" {
		t.Fatal("invalid crash fixture phase")
	}
	f := newCapture(t)
	if e := persistCrashIntent(f.r, f.intent); e != nil {
		t.Fatal(e)
	}
	if phase == "after_git" {
		mustGit(t, f.r, "update-ref", "--create-reflog", f.intent.Ref, f.intent.Commit, f.intent.Old)
	}
	// Signal the exact cut point AFTER the file is synced (and Git returned for
	// the second case), then block on an open parent-owned pipe. The parent kills
	// us; there is no graceful exit, deferred cleanup or finalization.
	fmt.Fprintln(os.Stdout, "GAS_CRASH_READY "+filepath.Base(f.r.root))
	var b [1]byte
	_, _ = io.ReadFull(os.Stdin, b[:])
	t.Fatal("crash fixture unexpectedly resumed")
}

func TestCrashRecovery(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux process crash fixture only")
	}
	if phase := os.Getenv("GAS_CRASH_FIXTURE_PHASE"); phase != "" {
		crashChild(t, phase)
		return
	}
	for _, phase := range []string{"before_git", "after_git"} {
		t.Run(phase, func(t *testing.T) {
			root := killAtCutPoint(t, "TestCrashRecovery", phase)
			// Reopen after real abrupt process death. No original process memory or
			// response is available; the parent knows the controlled cut point only.
			data, e := os.ReadFile(filepath.Join(root, "crash.intent.json"))
			if e != nil {
				t.Fatal(e)
			}
			i, e := recovery.ParseIntent(data)
			if e != nil {
				t.Fatal(e)
			}
			r := &repo{root: root, path: filepath.Join(root, "repo space"), home: filepath.Join(root, "home"), hooks: filepath.Join(root, "hooks"), template: filepath.Join(root, "template")}
			f := captureFixture{r: r, intent: i}
			before := indexBytes(t, r)
			status := mustGit(t, r, "status", "--porcelain=v1", "-z", "--untracked-files=all")
			want := recovery.Uncertain
			var refLog []byte
			logPath := filepath.Join(r.path, ".git", "logs", filepath.FromSlash(i.Ref))
			if phase == "after_git" {
				want = recovery.ExactEvidence
				refLog, e = os.ReadFile(logPath)
				if e != nil || len(refLog) == 0 || bytes.Count(refLog, []byte("\n")) != 1 {
					t.Fatal("expected exactly one completed ref update")
				}
			}
			for n := 0; n < 2; n++ {
				if got := recovery.Assess(i, f.observe(t, true)); got != want {
					t.Fatalf("reopen after kill: %s != %s", got, want)
				}
			}
			if phase == "before_git" {
				if got := mustGit(t, r, "for-each-ref", "--format=%(refname)"); got != labBranch {
					t.Fatal("uncertain intent replayed")
				}
			} else {
				after, e := os.ReadFile(logPath)
				if e != nil || !bytes.Equal(after, refLog) {
					t.Fatal("reconciliation repeated Git write")
				}
			}
			if mustGit(t, r, "rev-parse", "HEAD") != i.Base || !bytes.Equal(before, indexBytes(t, r)) || status != mustGit(t, r, "status", "--porcelain=v1", "-z", "--untracked-files=all") {
				t.Fatal("reopen changed original source")
			}
			// A malformed persisted intent cannot turn a later reopen into a write.
			corrupt := append(append([]byte(nil), data...), []byte("{}")...)
			if _, e = recovery.ParseIntent(corrupt); e == nil {
				t.Fatal("corrupt persisted intent accepted")
			}
		})
	}
}

func killAtCutPoint(t *testing.T, testName, phase string) string {
	t.Helper()
	temp := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^"+testName+"$", "-test.count=1")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + temp, "TMPDIR=" + temp, "LC_ALL=C", "GAS_CRASH_FIXTURE_PHASE=" + phase}
	out, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	in, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	line, e := bufio.NewReader(out).ReadString('\n')
	if e != nil {
		t.Fatal("child did not reach controlled crash cut point")
	}
	basename, ok := strings.CutPrefix(strings.TrimSpace(line), "GAS_CRASH_READY ")
	if !ok || basename != filepath.Base(basename) || !strings.HasPrefix(basename, "gas-synthetic-") {
		t.Fatal("invalid crash child response")
	}
	root := filepath.Join(temp, basename)
	if e = cmd.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	e = cmd.Wait()
	waited = true
	var exit *exec.ExitError
	if !errors.As(e, &exit) || exit.ProcessState.ExitCode() != -1 || ctx.Err() != nil {
		t.Fatal("child did not exit by deliberate kill")
	}
	return root
}

func TestPushCrashRecovery(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Linux process crash fixture only")
	}
	if phase := os.Getenv("GAS_CRASH_FIXTURE_PHASE"); phase != "" {
		if phase != "before_push" && phase != "after_push" {
			t.Fatal("invalid push crash phase")
		}
		f := newSync(t)
		old := remoteHead(t, f.a, f.bare)
		candidate := addCommit(t, f.a, "publish.txt", "synthetic publish candidate\n")
		i := publicationIntent(t, syncScope(t, f.a, f.bare), old, candidate)
		mustGit(t, f.bare, "config", "core.logAllRefUpdates", "true")
		if e := persistCrashIntent(f.a, i); e != nil {
			t.Fatal(e)
		}
		if phase == "after_push" {
			mustTransport(t, f.a, f.bare, "push")
		}
		fmt.Fprintln(os.Stdout, "GAS_CRASH_READY "+filepath.Base(f.a.root))
		var b [1]byte
		_, _ = io.ReadFull(os.Stdin, b[:])
		t.Fatal("crash fixture unexpectedly resumed")
		return
	}
	for _, phase := range []string{"before_push", "after_push"} {
		t.Run(phase, func(t *testing.T) {
			root := killAtCutPoint(t, "TestPushCrashRecovery", phase)
			data, e := os.ReadFile(filepath.Join(root, "crash.intent.json"))
			if e != nil {
				t.Fatal(e)
			}
			i, e := syncplan.ParsePublication(data)
			if e != nil {
				t.Fatal(e)
			}
			a := &repo{root: root, path: filepath.Join(root, "repo space"), home: filepath.Join(root, "home"), hooks: filepath.Join(root, "hooks"), template: filepath.Join(root, "template")}
			bare := *a
			bare.path = filepath.Join(root, "remote bare")
			want := syncplan.Uncertain
			head := i.Old
			logPath := filepath.Join(bare.path, "logs", "refs", "heads", "main")
			var before []byte
			if phase == "after_push" {
				want = syncplan.ObservedCandidate
				head = i.Candidate
				before, e = os.ReadFile(logPath)
				if e != nil || bytes.Count(before, []byte("\n")) != 1 {
					t.Fatal("expected one remote ref update")
				}
			}
			for n := 0; n < 2; n++ {
				o := syncplan.RemoteObservation{Scope: syncScope(t, a, &bare), Head: remoteHead(t, a, &bare), Complete: true, WriterExited: true}
				if o.Head != head || syncplan.ReconcilePublication(i, o) != want {
					t.Fatal("remote crash reconcile mismatch")
				}
			}
			if phase == "before_push" {
				if _, e = os.Stat(logPath); !os.IsNotExist(e) {
					t.Fatal("unconfirmed intent caused remote ref write")
				}
			} else {
				after, e := os.ReadFile(logPath)
				if e != nil || !bytes.Equal(after, before) {
					t.Fatal("remote reconciliation repeated write")
				}
			}
			if mustGit(t, a, "rev-parse", "HEAD") != i.Candidate || mustGit(t, &bare, "for-each-ref", "--format=%(refname)") != labBranch {
				t.Fatal("remote reconciliation changed local work or refs")
			}
		})
	}
}
