package lab

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orionsoftware/gitautosync/internal/reservation"
)

// This connects the experimental reservation model to actual Git common-dir
// discovery in our isolated Linux fixture. The marker and paths are not a
// physical-identity adapter and cannot be used to authorize Windows writes.
func TestLinkedWorktreeReservation(t *testing.T) {
	f := newCapture(t)
	r := f.r
	linkedPath := filepath.Join(r.root, "linked \u00f1 worktree")
	if _, e := r.git("", "worktree", "add", "--detach", linkedPath, f.intent.Base); e != nil {
		t.Fatal(e)
	}
	linked := *r
	linked.path = linkedPath
	mainID, linkedID := fixtureIdentity(r), fixtureIdentity(&linked)
	if mainID == "" || mainID != linkedID || mainID != f.intent.Repository {
		t.Fatal("linked worktrees did not share fixture identity")
	}
	paths, e := r.paths()
	if e != nil {
		t.Fatal(e)
	}
	otherPaths, e := linked.paths()
	if e != nil {
		t.Fatal(e)
	}
	if paths.common != otherPaths.common || paths.index == otherPaths.index {
		t.Fatal("expected shared common directory but distinct indexes")
	}
	reg, e := reservation.New(strings.Repeat("a", 32), []string{mainID}, 4)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	deadline := now.Add(time.Minute)
	request := func(repo string, n int) reservation.Request {
		return reservation.Request{Repository: repo, Owner: fmt.Sprintf("%032x", n), Operation: fmt.Sprintf("%032x", n+10), Fingerprint: strings.Repeat("b", 64)}
	}
	h, p, e := reg.Acquire(request(mainID, 1), now, deadline)
	if e != nil || p != reservation.Held {
		t.Fatal(p, e)
	}
	if _, _, e = reg.Acquire(request(linkedID, 2), now, deadline); e != reservation.ErrBusy {
		t.Fatal("linked worktree acquired same repository", e)
	}
	if e = reg.MarkUncertain(h); e != nil {
		t.Fatal(e)
	}
	if _, _, e = reg.Acquire(request(linkedID, 2), deadline, deadline.Add(time.Minute)); e != reservation.ErrBusy {
		t.Fatal("timeout released reservation", e)
	}
	// No actual Git operation was started by either claim. The test does not
	// assert that this boolean evidence is sufficient for a real writer.
	if e = reg.Complete(h, reservation.CompletionEvidence{Handle: h, WriterReturned: true, ExactStateVerified: true, Reconciled: true}); e != nil {
		t.Fatal(e)
	}
	if _, p, e = reg.Acquire(request(linkedID, 2), deadline, deadline.Add(time.Minute)); e != nil || p != reservation.Held {
		t.Fatal(p, e)
	}
}
