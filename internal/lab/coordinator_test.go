package lab

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orionsoftware/gitautosync/internal/checkpoint"
	"orionsoftware/gitautosync/internal/recovery"
	"orionsoftware/gitautosync/internal/reservation"
)

// Uses the real in-memory reservation registry only as a test double. This
// bridges actual Git with the coordinator, not the missing SQLite Go driver.
type fixtureStore struct {
	reg    *reservation.Registry
	ticket checkpoint.Ticket
	handle reservation.Handle
	proof  string
}

func (s *fixtureStore) Begin(_ context.Context, t checkpoint.Ticket) error {
	if s.ticket.Valid() {
		return checkpoint.ErrState
	}
	_, h, e := t.Payload()
	if e != nil {
		return e
	}
	now := time.Now()
	handle, phase, e := s.reg.Acquire(reservation.Request{Repository: t.Intent.Repository, Owner: t.Owner, Operation: t.Intent.Operation, Fingerprint: h}, now, time.Unix(t.Deadline, 0))
	if e != nil || phase != reservation.Held {
		return checkpoint.ErrState
	}
	s.ticket = t
	s.handle = handle
	return nil
}
func (s *fixtureStore) Lookup(_ context.Context, id string) (checkpoint.Record, error) {
	if s.ticket.Intent.Operation != id {
		return checkpoint.Record{}, checkpoint.ErrState
	}
	v, e := s.reg.View(s.ticket.Intent.Repository, time.Now())
	if e != nil {
		return checkpoint.Record{}, e
	}
	if v.Phase == reservation.Free && s.proof != "" {
		v.Phase = reservation.Released
	}
	return checkpoint.Record{Ticket: s.ticket, Phase: v.Phase, ProofDigest: s.proof}, nil
}
func (s *fixtureStore) Quarantine(_ context.Context, t checkpoint.Ticket) error {
	if s.ticket != t {
		return checkpoint.ErrState
	}
	return s.reg.MarkUncertain(s.handle)
}
func (s *fixtureStore) Confirm(_ context.Context, t checkpoint.Ticket, o recovery.Observation, reconciled bool) error {
	if s.ticket != t || recovery.Assess(t.Intent, o) != recovery.ExactEvidence {
		return checkpoint.ErrState
	}
	if e := s.reg.Complete(s.handle, reservation.CompletionEvidence{Handle: s.handle, WriterReturned: o.Returned, ExactStateVerified: true, Reconciled: reconciled}); e != nil {
		return e
	}
	s.proof = checkpoint.Digest([]byte(o.Commit + o.Tree + o.StagedTree))
	return nil
}

type fixtureAdapter struct {
	f                 captureFixture
	t                 *testing.T
	store             *fixtureStore
	effects, observes int
	lost              bool
}

func (a *fixtureAdapter) Effect(_ context.Context, i recovery.Intent) error {
	a.effects++
	v, e := a.store.reg.View(i.Repository, time.Now())
	if e != nil || v.Phase != reservation.Held || i != a.f.intent {
		a.t.Fatal("effect without reservation")
	}
	_, e = a.f.r.git("", "update-ref", i.Ref, i.Commit, i.Old)
	if e != nil {
		return e
	}
	if a.lost {
		return errors.New("synthetic reply loss after Git return")
	}
	return nil
}
func (a *fixtureAdapter) Observe(_ context.Context, i recovery.Intent) (recovery.Observation, error) {
	a.observes++
	if i != a.f.intent {
		return recovery.Observation{}, checkpoint.ErrState
	}
	return a.f.observe(a.t, true), nil
}
func TestCoordinatorWithRealGit(t *testing.T) {
	for _, lost := range []bool{false, true} {
		name := "normal"
		if lost {
			name = "lost reply"
		}
		t.Run(name, func(t *testing.T) {
			f := newCapture(t)
			owner, epoch := strings.Repeat("a", 32), strings.Repeat("b", 32)
			reg, e := reservation.New(epoch, []string{f.intent.Repository}, 10)
			if e != nil {
				t.Fatal(e)
			}
			store := &fixtureStore{reg: reg}
			c, _ := checkpoint.New(store)
			a := &fixtureAdapter{f: f, t: t, store: store, lost: lost}
			ticket := checkpoint.Ticket{Intent: f.intent, Owner: owner, Epoch: epoch, Deadline: time.Now().Add(time.Hour).Unix()}
			ctx := context.Background()
			e = c.Run(ctx, ticket, a)
			if lost {
				if !errors.Is(e, checkpoint.ErrUncertain) {
					t.Fatal(e)
				}
				v, _ := reg.View(f.intent.Repository, time.Now())
				if v.Phase != reservation.Uncertain {
					t.Fatal(v)
				}
				if e = c.Recover(ctx, f.intent.Operation, a); e != nil {
					t.Fatal(e)
				}
			} else if e != nil {
				t.Fatal(e)
			}
			if a.effects != 1 {
				t.Fatal("duplicate effect")
			}
			if e = c.Run(ctx, ticket, a); e == nil || a.effects != 1 {
				t.Fatal("replayed operation")
			}
			v, _ := reg.View(f.intent.Repository, time.Now())
			if v.Phase != reservation.Free {
				t.Fatal(v)
			}
			head, e := f.r.id("", "rev-parse", "HEAD")
			if e != nil || head != f.intent.Base {
				t.Fatal("branch changed")
			}
			if recovery.Assess(f.intent, f.observe(t, true)) != recovery.ExactEvidence {
				t.Fatal("checkpoint mismatch")
			}
		})
	}
}
