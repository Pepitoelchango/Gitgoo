// Package checkpoint connects reservation, two-layer checkpoint intent and
// observation behind a single laboratory coordinator. No public CLI or IPC
// mutation is exposed. The durable Store must be provisioned separately.
package checkpoint

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"orionsoftware/gitautosync/internal/recovery"
	"orionsoftware/gitautosync/internal/reservation"
)

var (
	ErrInvalid   = errors.New("invalid checkpoint contract")
	ErrBusy      = errors.New("checkpoint coordinator busy")
	ErrUncertain = errors.New("checkpoint outcome requires reconciliation")
	ErrState     = errors.New("checkpoint state unavailable or incompatible")
)

type Ticket struct {
	Intent       recovery.Intent
	Owner, Epoch string
	Deadline     int64 // UTC Unix seconds; diagnostic, never frees ownership
}

func (t Ticket) Valid() bool {
	return t.Intent.Valid() && reservation.ValidRepository(t.Intent.Repository) && reservation.ValidID(t.Intent.Operation) && reservation.ValidID(t.Owner) && reservation.ValidID(t.Epoch) && t.Deadline > 0
}
func (t Ticket) Payload() ([]byte, string, error) {
	if !t.Valid() {
		return nil, "", ErrInvalid
	}
	b, err := json.Marshal(t.Intent)
	if err != nil {
		return nil, "", ErrInvalid
	}
	return b, Digest(b), nil
}
func Digest(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

type Record struct {
	Ticket      Ticket
	Phase       reservation.Phase
	ProofDigest string
}

// Begin returns success ONLY for a new transaction durably committed. Replay,
// ambiguous commit, or store failure must return an error and prevent effect.
// Quarantine and Confirm compare the entire original ticket. Confirm commits
// proof and release atomically; a missing/ambiguous response is not success.
type Store interface {
	Begin(context.Context, Ticket) error
	Lookup(context.Context, string) (Record, error)
	Quarantine(context.Context, Ticket) error
	Confirm(context.Context, Ticket, recovery.Observation, bool) error
}

// Effect and Observe are internal trusted fixture adapters. Observe must derive
// identity, ref, trees and writer-return evidence from reality, not the ticket.
// Neither a timeout nor a quiet filesystem proves that a writer has stopped.
type Adapter interface {
	Effect(context.Context, recovery.Intent) error
	Observe(context.Context, recovery.Intent) (recovery.Observation, error)
}

type Coordinator struct {
	store  Store
	mu     sync.Mutex
	active map[string]struct{}
}

func New(store Store) (*Coordinator, error) {
	if store == nil {
		return nil, ErrInvalid
	}
	return &Coordinator{store: store, active: make(map[string]struct{})}, nil
}
func (c *Coordinator) claim(repo string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.active[repo]; exists {
		return false
	}
	c.active[repo] = struct{}{}
	return true
}
func (c *Coordinator) release(repo string) { c.mu.Lock(); delete(c.active, repo); c.mu.Unlock() }

// Run never retries an effect. The short best-effort quarantine is independent
// of a cancelled caller; even if it fails, a committed held row blocks reuse.
func (c *Coordinator) Run(ctx context.Context, t Ticket, a Adapter) error {
	if c == nil || c.store == nil || ctx == nil || a == nil || !t.Valid() {
		return ErrInvalid
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !c.claim(t.Intent.Repository) {
		return ErrBusy
	}
	defer c.release(t.Intent.Repository)
	if err := c.store.Begin(ctx, t); err != nil {
		return err
	}
	if ctx.Err() != nil || a.Effect(ctx, t.Intent) != nil {
		c.quarantine(t)
		return ErrUncertain
	}
	o, err := a.Observe(ctx, t.Intent)
	if err != nil || recovery.Assess(t.Intent, o) != recovery.ExactEvidence {
		c.quarantine(t)
		return ErrUncertain
	}
	if err := c.store.Confirm(ctx, t, o, false); err != nil {
		c.quarantine(t)
		return ErrUncertain
	}
	return nil
}
func (c *Coordinator) quarantine(t Ticket) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = c.store.Quarantine(ctx, t)
}

// Recover only observes. It never calls Effect, even if the ref is absent.
// Caller must establish actual writer absence before returning an observation.
// Same-process overlap with Run is refused; durable single-authority startup
// and cross-process containment remain prerequisites outside this experiment.
func (c *Coordinator) Recover(ctx context.Context, operation string, a Adapter) error {
	if c == nil || c.store == nil || ctx == nil || a == nil || !reservation.ValidID(operation) {
		return ErrInvalid
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	r, err := c.store.Lookup(ctx, operation)
	if err != nil || !r.Ticket.Valid() || r.Ticket.Intent.Operation != operation {
		return ErrState
	}
	if !c.claim(r.Ticket.Intent.Repository) {
		return ErrBusy
	}
	defer c.release(r.Ticket.Intent.Repository)
	// Reload after claiming: a result sampled while another operation finished
	// cannot authorize a transition on a newer record.
	latest, err := c.store.Lookup(ctx, operation)
	if err != nil || latest.Ticket != r.Ticket {
		return ErrState
	}
	if latest.Phase == reservation.Released {
		if !reservation.ValidRepository(latest.ProofDigest) {
			return ErrState
		}
		return nil
	}
	if latest.Phase != reservation.Held && latest.Phase != reservation.Uncertain {
		return ErrState
	}
	if err := c.store.Quarantine(ctx, r.Ticket); err != nil {
		return ErrUncertain
	}
	o, err := a.Observe(ctx, r.Ticket.Intent)
	if err != nil || recovery.Assess(r.Ticket.Intent, o) != recovery.ExactEvidence {
		return ErrUncertain
	}
	if err := c.store.Confirm(ctx, r.Ticket, o, true); err != nil {
		return ErrUncertain
	}
	return nil
}
