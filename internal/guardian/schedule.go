// Package guardian schedules read-only observations, not Git writes.
// One coordinator must own each Schedule. It performs no I/O, starts no
// goroutines, and never interprets quiet filesystem events as proof of safety.
package guardian

import (
	"errors"
	"time"
)

type Config struct {
	Settle, MaxDeferral, AuditInterval, RetryBase, RetryCap time.Duration
}

func Default() Config {
	return Config{2 * time.Second, 30 * time.Second, 5 * time.Minute, 2 * time.Second, time.Minute}
}

type Reason string

const (
	Idle     Reason = "idle"
	Activity Reason = "activity_coalesced"
	Audit    Reason = "periodic_audit"
	Retry    Reason = "retry_observation"
	InFlight Reason = "observation_in_flight"
	Backoff  Reason = "backoff"
)

type Plan struct {
	Reason    Reason
	Wake      time.Time
	Observe   bool
	FullAudit bool
	Claim     uint64 // nonzero only after Begin; local to this Schedule
}

// Schedule is deliberately in-memory. Restart requires a fresh observation;
// durable operation reconciliation must occur separately before any mutation.
type Schedule struct {
	cfg                                           Config
	last, auditAt, firstEvent, lastEvent, retryAt time.Time
	pending, active, retry, full                  bool
	delay                                         time.Duration
	generation                                    uint64
}

var errInvalid = errors.New("invalid observation schedule or time")
var errState = errors.New("invalid observation transition")

func New(cfg Config, now time.Time) (*Schedule, error) {
	if now.IsZero() || cfg.Settle <= 0 || cfg.MaxDeferral < cfg.Settle || cfg.AuditInterval < cfg.MaxDeferral || cfg.RetryBase <= 0 || cfg.RetryCap < cfg.RetryBase {
		return nil, errInvalid
	}
	return &Schedule{cfg: cfg, last: now, auditAt: now}, nil
}

func (s *Schedule) advance(now time.Time) error {
	if s == nil || s.cfg.Settle <= 0 || now.IsZero() || now.Before(s.last) {
		return errInvalid
	}
	s.last = now
	return nil
}

// Repeated ordinary events consume constant memory and do not launch processes.
func (s *Schedule) Notify(now time.Time) error {
	if err := s.advance(now); err != nil {
		return err
	}
	if !s.pending {
		s.firstEvent = now
		s.pending = true
	}
	s.lastEvent = now
	return nil
}

// NotifyLoss requests full reconciliation after watcher overflow or restart.
// The bit is sticky across ordinary events and cannot be silently downgraded.
func (s *Schedule) NotifyLoss(now time.Time) error {
	if err := s.Notify(now); err != nil {
		return err
	}
	s.full = true
	return nil
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (s *Schedule) Plan(now time.Time) (Plan, error) {
	if err := s.advance(now); err != nil {
		return Plan{}, err
	}
	if s.active {
		return Plan{Reason: InFlight}, nil
	}
	if s.retry && now.Before(s.retryAt) {
		return Plan{Reason: Backoff, Wake: s.retryAt}, nil
	}
	if s.retry {
		return Plan{Reason: Retry, Wake: now, Observe: true, FullAudit: true}, nil
	}
	due, reason := s.auditAt, Audit
	if s.pending {
		eventAt := earlier(s.lastEvent.Add(s.cfg.Settle), s.firstEvent.Add(s.cfg.MaxDeferral))
		if eventAt.Before(due) {
			due, reason = eventAt, Activity
		}
	}
	if now.Before(due) {
		return Plan{Reason: Idle, Wake: due}, nil
	}
	return Plan{Reason: reason, Wake: now, Observe: true, FullAudit: reason == Audit || s.full}, nil
}

// Begin claims one observation. Events arriving during the observation are
// retained for a subsequent coalesced observation, even when it succeeds.
func (s *Schedule) Begin(now time.Time) (Plan, error) {
	p, err := s.Plan(now)
	if err != nil {
		return Plan{}, err
	}
	if !p.Observe || s.generation == ^uint64(0) {
		return Plan{}, errState
	}
	s.generation++
	p.Claim = s.generation
	s.active, s.pending, s.full = true, false, false
	s.firstEvent, s.lastEvent = time.Time{}, time.Time{}
	return p, nil
}

func (s *Schedule) Complete(now time.Time, claim uint64, success bool) error {
	if s == nil || !s.active || claim == 0 || claim != s.generation {
		return errState
	}
	if err := s.advance(now); err != nil {
		return err
	}
	s.active = false
	if success {
		s.retry, s.delay, s.retryAt = false, 0, time.Time{}
		s.auditAt = now.Add(s.cfg.AuditInterval)
		return nil
	}
	if s.delay == 0 {
		s.delay = s.cfg.RetryBase
	} else if s.delay > s.cfg.RetryCap/2 {
		s.delay = s.cfg.RetryCap
	} else {
		s.delay *= 2
	}
	s.retry = true
	s.retryAt = now.Add(s.delay)
	return nil
}
