package checkpoint

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"orionsoftware/gitautosync/internal/recovery"
	"orionsoftware/gitautosync/internal/reservation"
)

func fixture() (Ticket, recovery.Observation) {
	i := recovery.Intent{Version: 1, Operation: strings.Repeat("1", 32), Repository: strings.Repeat("a", 64), Ref: recovery.Ref, Old: recovery.Zero, Base: strings.Repeat("1", 40), StagedCommit: strings.Repeat("2", 40), StagedTree: strings.Repeat("3", 40), Commit: strings.Repeat("4", 40), Tree: strings.Repeat("5", 40)}
	t := Ticket{Intent: i, Owner: strings.Repeat("2", 32), Epoch: strings.Repeat("3", 32), Deadline: time.Now().Add(time.Hour).Unix()}
	o := recovery.Observation{Repository: i.Repository, Ref: i.Ref, Commit: i.Commit, Tree: i.Tree, StagedCommit: i.StagedCommit, StagedTree: i.StagedTree, Base: i.Base, Returned: true, Present: true, Complete: true}
	return t, o
}

// Test double for ordering/fault injection ONLY. No durability claim.
type testStore struct {
	mu                                                             sync.Mutex
	row                                                            Record
	failBegin, loseBegin, failConfirm, loseConfirm, failQuarantine bool
	calls                                                          []string
}

func (s *testStore) Begin(_ context.Context, t Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "begin")
	if s.failBegin || s.row.Phase != "" {
		return ErrState
	}
	s.row = Record{Ticket: t, Phase: reservation.Held}
	if s.loseBegin {
		return ErrState
	}
	return nil
}
func (s *testStore) Lookup(_ context.Context, id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.row.Ticket.Intent.Operation != id {
		return Record{}, ErrState
	}
	return s.row, nil
}
func (s *testStore) Quarantine(_ context.Context, t Ticket) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "quarantine")
	if s.failQuarantine || s.row.Ticket != t || s.row.Phase == reservation.Released {
		return ErrState
	}
	s.row.Phase = reservation.Uncertain
	return nil
}
func (s *testStore) Confirm(_ context.Context, t Ticket, o recovery.Observation, reconciled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "confirm")
	if s.failConfirm || s.row.Ticket != t || recovery.Assess(t.Intent, o) != recovery.ExactEvidence || (s.row.Phase == reservation.Uncertain && !reconciled) || s.row.Phase == reservation.Released {
		return ErrState
	}
	s.row.Phase = reservation.Released
	s.row.ProofDigest = Digest([]byte("test only"))
	if s.loseConfirm {
		return ErrState
	}
	return nil
}

type testAdapter struct {
	effect  func(context.Context, recovery.Intent) error
	observe func(context.Context, recovery.Intent) (recovery.Observation, error)
}

func (a testAdapter) Effect(c context.Context, i recovery.Intent) error { return a.effect(c, i) }
func (a testAdapter) Observe(c context.Context, i recovery.Intent) (recovery.Observation, error) {
	return a.observe(c, i)
}

func TestCoordinatorFailureMatrix(t *testing.T) {
	for _, scenario := range []string{"success", "begin-fails", "begin-response-lost", "effect-fails", "observe-fails", "missing-ref", "wrong-tree", "writer-running", "confirm-fails", "confirm-response-lost", "quarantine-fails", "canceled"} {
		t.Run(scenario, func(t *testing.T) {
			ticket, o := fixture()
			s := &testStore{}
			c, _ := New(s)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s.failBegin = scenario == "begin-fails"
			s.loseBegin = scenario == "begin-response-lost"
			s.failConfirm = scenario == "confirm-fails"
			s.loseConfirm = scenario == "confirm-response-lost"
			s.failQuarantine = scenario == "quarantine-fails"
			effects, observes := 0, 0
			a := testAdapter{effect: func(_ context.Context, i recovery.Intent) error {
				effects++
				if i != ticket.Intent || s.row.Phase != reservation.Held || len(s.calls) != 1 {
					t.Fatal("effect before intent")
				}
				if scenario == "effect-fails" || scenario == "quarantine-fails" {
					return ErrState
				}
				return nil
			}, observe: func(_ context.Context, _ recovery.Intent) (recovery.Observation, error) {
				observes++
				switch scenario {
				case "observe-fails":
					return recovery.Observation{}, ErrState
				case "missing-ref":
					o.Present = false
				case "wrong-tree":
					o.Tree = o.Commit
				case "writer-running":
					o.Returned = false
				}
				return o, nil
			}}
			if scenario == "canceled" {
				cancel()
			}
			err := c.Run(ctx, ticket, a)
			switch scenario {
			case "success":
				if err != nil || s.row.Phase != reservation.Released || effects != 1 || observes != 1 {
					t.Fatal(err, s.row, effects, observes)
				}
			case "begin-fails", "begin-response-lost", "canceled":
				if err == nil || effects != 0 || observes != 0 {
					t.Fatal("unexpected effect", err, effects, observes)
				}
			default:
				if !errors.Is(err, ErrUncertain) || effects != 1 {
					t.Fatal(err, effects)
				}
				if scenario == "confirm-response-lost" {
					if s.row.Phase != reservation.Released {
						t.Fatal(s.row)
					}
				} else if scenario == "quarantine-fails" {
					if s.row.Phase != reservation.Held {
						t.Fatal(s.row)
					}
				} else if s.row.Phase != reservation.Uncertain {
					t.Fatal(s.row)
				}
			}
			if s.row.Phase != "" {
				prior := effects
				if c.Run(context.Background(), ticket, a) == nil || effects != prior {
					t.Fatal("replayed effect")
				}
			}
		})
	}
}
func TestRecoverNeverWritesAndRequiresExactEvidence(t *testing.T) {
	ticket, o := fixture()
	s := &testStore{row: Record{Ticket: ticket, Phase: reservation.Held}}
	c, _ := New(s)
	ctx := context.Background()
	effects := 0
	observes := 0
	a := testAdapter{effect: func(context.Context, recovery.Intent) error { effects++; return ErrState }, observe: func(context.Context, recovery.Intent) (recovery.Observation, error) { observes++; return o, nil }}
	o.Present = false
	if c.Recover(ctx, ticket.Intent.Operation, a) != ErrUncertain || s.row.Phase != reservation.Uncertain {
		t.Fatal(s.row)
	}
	o.Present = true
	o.Returned = false
	if c.Recover(ctx, ticket.Intent.Operation, a) != ErrUncertain {
		t.Fatal("accepted active writer")
	}
	o.Returned = true
	if e := c.Recover(ctx, ticket.Intent.Operation, a); e != nil || s.row.Phase != reservation.Released {
		t.Fatal(e, s.row)
	}
	if e := c.Recover(ctx, ticket.Intent.Operation, a); e != nil || effects != 0 || observes != 3 {
		t.Fatal(e, effects, observes)
	}
}
func TestCoordinatorRejectsOverlap(t *testing.T) {
	ticket, o := fixture()
	s := &testStore{}
	c, _ := New(s)
	ctx := context.Background()
	entered := make(chan struct{})
	finish := make(chan struct{})
	done := make(chan error, 1)
	a := testAdapter{effect: func(context.Context, recovery.Intent) error { close(entered); <-finish; return nil }, observe: func(context.Context, recovery.Intent) (recovery.Observation, error) { return o, nil }}
	go func() { done <- c.Run(ctx, ticket, a) }()
	<-entered
	if c.Run(ctx, ticket, a) != ErrBusy || c.Recover(ctx, ticket.Intent.Operation, a) != ErrBusy {
		close(finish)
		<-done
		t.Fatal("overlap accepted")
	}
	close(finish)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}
func TestTicketBinding(t *testing.T) {
	ticket, _ := fixture()
	b, h, e := ticket.Payload()
	if e != nil || len(b) == 0 || !reservation.ValidRepository(h) {
		t.Fatal(e)
	}
	changed := ticket
	changed.Intent.Tree = changed.Intent.Commit
	_, h2, e := changed.Payload()
	if e != nil || h == h2 {
		t.Fatal("unbound payload")
	}
	ticket.Owner = strings.Repeat("0", 32)
	if _, _, e := ticket.Payload(); e == nil {
		t.Fatal("accepted zero owner")
	}
}
