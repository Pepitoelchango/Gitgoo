// Package reservation implements a bounded, in-memory coordination experiment.
// It is not a durable ledger, authorization service or physical repository lock.
// No method executes Git. Only a trusted coordinator may invoke mutations.
package reservation

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid reservation input")
	ErrUnknown  = errors.New("repository not registered")
	ErrBusy     = errors.New("repository held by another operation")
	ErrConflict = errors.New("operation identity conflict")
	ErrCapacity = errors.New("reservation history capacity reached; reconcile offline")
	ErrState    = errors.New("reservation transition rejected")
)

type Phase string

const (
	Free      Phase = "free"
	Held      Phase = "held"
	Uncertain Phase = "uncertain"
	Released  Phase = "released"
)

// Repository must be a trusted repo-common identity, not a worktree path.
// This experiment uses opaque fixture identities; Windows identity is pending.
// Fingerprint binds the coordinator's complete canonical operation payload.
type Request struct {
	Repository, Owner, Operation, Fingerprint string
}

type Handle struct {
	Request
	Epoch string
}

type record struct {
	handle   Handle
	phase    Phase
	deadline time.Time
}

type Status struct {
	Repository string `json:"repository"`
	Phase      Phase  `json:"phase"`
	Overdue    bool   `json:"overdue"`
}

// Registry bounds both repository and historical operation counts. Historical
// entries are never evicted automatically: replay after eviction would be unsafe.
// Epoch must be unique per coordinator lifetime. A new registry is a laboratory
// reset, not permission to resume work after an actual process crash.
type Registry struct {
	mu            sync.Mutex
	epoch         string
	maxOperations int
	repos         map[string]string // repository -> active operation ID, or empty
	ops           map[string]record
}

func validHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	nonzero := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
		nonzero = nonzero || c != '0'
	}
	return nonzero
}
func ValidRepository(s string) bool { return validHex(s, 64) }
func ValidID(s string) bool         { return validHex(s, 32) }
func (q Request) valid() bool {
	return ValidRepository(q.Repository) && ValidID(q.Owner) && ValidID(q.Operation) && validHex(q.Fingerprint, 64)
}

func New(epoch string, repositories []string, maxOperations int) (*Registry, error) {
	if !ValidID(epoch) || len(repositories) == 0 || len(repositories) > 1024 || maxOperations < 1 || maxOperations > 65536 {
		return nil, ErrInvalid
	}
	r := &Registry{epoch: epoch, maxOperations: maxOperations, repos: make(map[string]string, len(repositories)), ops: make(map[string]record)}
	for _, id := range repositories {
		if !ValidRepository(id) {
			return nil, ErrInvalid
		}
		if _, ok := r.repos[id]; ok {
			return nil, ErrInvalid
		}
		r.repos[id] = ""
	}
	return r, nil
}

// Acquire is idempotent for precisely the same request and deadline. A repeat
// returns its existing phase, even after release; it cannot silently reacquire.
// Deadlines are diagnostic only. Their passage never releases ownership.
func (r *Registry) Acquire(q Request, now, deadline time.Time) (Handle, Phase, error) {
	if r == nil || !q.valid() || now.IsZero() || deadline.IsZero() {
		return Handle{}, "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	active, known := r.repos[q.Repository]
	if !known {
		return Handle{}, "", ErrUnknown
	}
	if previous, ok := r.ops[q.Operation]; ok {
		if previous.handle.Request != q || !previous.deadline.Equal(deadline) {
			return Handle{}, "", ErrConflict
		}
		return previous.handle, previous.phase, nil
	}
	if !deadline.After(now) || deadline.Sub(now) > 24*time.Hour {
		return Handle{}, "", ErrInvalid
	}
	if active != "" {
		return Handle{}, "", ErrBusy
	}
	if len(r.ops) >= r.maxOperations {
		return Handle{}, "", ErrCapacity
	}
	h := Handle{Request: q, Epoch: r.epoch}
	r.ops[q.Operation] = record{handle: h, phase: Held, deadline: deadline}
	r.repos[q.Repository] = q.Operation
	return h, Held, nil
}

func (r *Registry) active(h Handle) (record, error) {
	if h.Epoch != r.epoch {
		return record{}, ErrState
	}
	x, ok := r.ops[h.Operation]
	if !ok || x.handle != h || r.repos[h.Repository] != h.Operation || x.phase == Released {
		return record{}, ErrState
	}
	return x, nil
}

// MarkUncertain quarantines the repository following a lost reply or ambiguous
// writer result. It retains the active reservation and can be called twice.
func (r *Registry) MarkUncertain(h Handle) error {
	if r == nil {
		return ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, e := r.active(h)
	if e != nil {
		return e
	}
	x.phase = Uncertain
	r.ops[h.Operation] = x
	return nil
}

// CompletionEvidence is internal trusted-adapter input, NOT a wire request.
// Returned + verified is a provisional predicate; real external-writer absence
// and exact durable reconciliation remain required in production.
type CompletionEvidence struct {
	Handle             Handle
	WriterReturned     bool
	ExactStateVerified bool
	Reconciled         bool
}

// Complete releases only the exact owning handle with positive evidence. An
// uncertain operation additionally requires reconciliation. Repeated completion
// of a released operation is rejected and cannot release a newer reservation.
func (r *Registry) Complete(h Handle, e CompletionEvidence) error {
	if r == nil {
		return ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	x, err := r.active(h)
	if err != nil {
		return err
	}
	if e.Handle != h || !e.WriterReturned || !e.ExactStateVerified || (x.phase == Uncertain && !e.Reconciled) {
		return ErrState
	}
	x.phase = Released
	r.ops[h.Operation] = x
	r.repos[h.Repository] = ""
	return nil
}

// View is a constant-size read-only projection. It never exposes handles,
// owners, payload fingerprints, local paths or credentials.
func (r *Registry) View(repository string, now time.Time) (Status, error) {
	if r == nil || !ValidRepository(repository) || now.IsZero() {
		return Status{}, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	active, ok := r.repos[repository]
	if !ok {
		return Status{}, ErrUnknown
	}
	if active == "" {
		return Status{Repository: repository, Phase: Free}, nil
	}
	x, ok := r.ops[active]
	if !ok || x.handle.Repository != repository || x.phase == Released {
		return Status{}, ErrState
	}
	return Status{Repository: repository, Phase: x.phase, Overdue: !now.Before(x.deadline)}, nil
}
