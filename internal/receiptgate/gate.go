// Package receiptgate tests a normalized, single-receipt approval contract.
// It cannot authenticate evidence, issue or consume receipts, or execute Git.
// It is intentionally not the legacy R3 v2 parser or effect-time bridge.
package receiptgate

import (
	"slices"
	"time"

	"orionsoftware/gitautosync/internal/reservation"
	"orionsoftware/gitautosync/internal/syncplan"
)

const MaxCommits = 200
const MaxLifetime = 24*time.Hour + time.Minute
const MaxClockSkew = 5 * time.Minute

// Provisional fixture limit; real effect-time authorization is still required.
const MaxApprovalAge = 30 * time.Second

type Reason string

const (
	Invalid          Reason = "invalid_contract"
	BindingMismatch  Reason = "binding_mismatch"
	Expired          Reason = "receipt_expired"
	ApprovalMismatch Reason = "approval_not_current"
	Uncertain        Reason = "observation_incomplete_or_stale"
	RangeMismatch    Reason = "range_mismatch"
	PolicyDenied     Reason = "content_or_history_denied"
	Match            Reason = "fixture_match_not_publication_authority"
)

// Binding uses opaque fixture identities, not untrusted paths or remote URLs.
// Branch, base and candidate are bound by Publication; only its synthetic
// main branch is supported. The operation identity prevents cross-use.
type Binding struct {
	Publication                         syncplan.Publication
	Project, Mission, Receipt, Approval string
}

type Receipt struct {
	Version         int
	Binding         Binding
	Issued, Expires time.Time
	Commits         []string
}

// CurrentApproval is a trusted-adapter observation, not a client assertion.
// Unknown/failed exporter results must leave Complete false. The actual
// authority must still hold an effect-time authorization across the write.
type CurrentApproval struct {
	Binding                                                                Binding
	ObservedAt                                                             time.Time
	Complete, MissionCompleted, Effective, AllowPublish, TestMode, Revoked bool
}

// Observation is freshly derived from trusted Git and policy checks in a
// fixture. The ordered range must cover exactly the intended publication.
// No aggregate flags here constitute evidence of real repository safety.
type Observation struct {
	Publication                                                      syncplan.Publication
	Complete, Fresh, AncestryVerified, ContentAllowed, LinearHistory bool
	LocalHead, RemoteHead                                            string
	Commits                                                          []string
}

func validOID(s string) bool {
	if len(s) != 40 || s == syncplan.Zero {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (b Binding) valid() bool {
	return b.Publication.Valid() && reservation.ValidRepository(b.Project) && reservation.ValidID(b.Mission) && reservation.ValidID(b.Receipt) && reservation.ValidRepository(b.Approval)
}

func validRange(b Binding, commits []string) bool {
	if len(commits) == 0 || len(commits) > MaxCommits || commits[len(commits)-1] != b.Publication.Candidate {
		return false
	}
	seen := make(map[string]struct{}, len(commits))
	for _, c := range commits {
		if !validOID(c) || c == b.Publication.Old {
			return false
		}
		if _, ok := seen[c]; ok {
			return false
		}
		seen[c] = struct{}{}
	}
	return true
}

// Evaluate is side-effect free, uses caller-provided time for repeatable tests,
// and never produces a permission token. A matching fixture is not authority
// to publish. Multi-receipt coverage, exporter pinning, approval race closure,
// durable consumption and authentication must be implemented separately.
func Evaluate(expected Binding, r Receipt, a CurrentApproval, o Observation, now time.Time) Reason {
	if now.IsZero() || !expected.valid() || r.Version != 2 || !r.Binding.valid() || r.Issued.IsZero() || r.Expires.IsZero() || !r.Expires.After(r.Issued) || r.Expires.Sub(r.Issued) > MaxLifetime || r.Issued.After(now.Add(MaxClockSkew)) || !validRange(r.Binding, r.Commits) {
		return Invalid
	}
	if r.Binding != expected || o.Publication != expected.Publication {
		return BindingMismatch
	}
	if !now.Before(r.Expires) {
		return Expired
	}
	if !a.Complete || a.ObservedAt.IsZero() || a.ObservedAt.After(now) || now.Sub(a.ObservedAt) > MaxApprovalAge || a.Binding != expected || !a.MissionCompleted || !a.Effective || !a.AllowPublish || a.TestMode || a.Revoked {
		return ApprovalMismatch
	}
	if !o.Complete || !o.Fresh || o.LocalHead != expected.Publication.Candidate || o.RemoteHead != expected.Publication.Old {
		return Uncertain
	}
	if !validRange(expected, o.Commits) || !slices.Equal(r.Commits, o.Commits) {
		return RangeMismatch
	}
	if !o.AncestryVerified || !o.ContentAllowed || !o.LinearHistory {
		return PolicyDenied
	}
	return Match
}
