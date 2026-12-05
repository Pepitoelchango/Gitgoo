// Package syncplan classifies bounded fixture evidence. It cannot authorize,
// dispatch or retry Git writes. An observation is not an atomic snapshot.
package syncplan

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
)

const Zero = "0000000000000000000000000000000000000000"

var oid = regexp.MustCompile(`^[0-9a-f]{40}$`)
var identity = regexp.MustCompile(`^[0-9a-f]{64}$`)
var operation = regexp.MustCompile(`^[0-9a-f]{32}$`)

func validOID(s string) bool { return oid.MatchString(s) && s != Zero }

type Relation string

const (
	Equal     Relation = "equal"
	Behind    Relation = "behind"
	Ahead     Relation = "ahead"
	Divergent Relation = "divergent"
)

type Decision string

const (
	Blocked              Decision = "blocked"
	Uncertain            Decision = "uncertain"
	Current              Decision = "current"
	FastForwardCandidate Decision = "fast_forward_candidate_not_authorized"
	LocalAhead           Decision = "local_ahead_not_authorized_to_publish"
	Divergence           Decision = "divergence_requires_review"
	Dirty                Decision = "dirty_worktree_requires_custody"
	ObservedCandidate    Decision = "remote_candidate_observed_not_receipt"
)

// Scope binds the exact synthetic repository and remote identities, and the
// only supported branch. No arbitrary refspec, URL or transport is accepted.
type Scope struct {
	Repository string `json:"repository"`
	Remote     string `json:"remote"`
	Branch     string `json:"branch"`
}

func (s Scope) valid() bool {
	return identity.MatchString(s.Repository) && identity.MatchString(s.Remote) && s.Repository != s.Remote && s.Branch == "refs/heads/main"
}

type Observation struct {
	Scope                                Scope
	Local, Remote, LiveRemote            string
	Relation                             Relation
	Complete, Clean, Quiescent, OnBranch bool
}

func Plan(expected Scope, o Observation) Decision {
	if !expected.valid() || o.Scope != expected {
		return Blocked
	}
	if !o.Complete || !o.Quiescent {
		return Uncertain
	}
	if !validOID(o.Local) || !validOID(o.Remote) || !validOID(o.LiveRemote) || !o.OnBranch {
		return Blocked
	}
	// A fetched tracking ref is not proof of the current remote head. A
	// mismatched live observation prevents even a provisional plan.
	if o.LiveRemote != o.Remote {
		return Uncertain
	}
	if (o.Relation == Equal) != (o.Local == o.Remote) {
		return Blocked
	}
	if o.Relation != Equal && o.Relation != Behind && o.Relation != Ahead && o.Relation != Divergent {
		return Blocked
	}
	if !o.Clean {
		return Dirty
	}
	switch o.Relation {
	case Equal:
		return Current
	case Behind:
		return FastForwardCandidate
	case Ahead:
		return LocalAhead
	case Divergent:
		return Divergence
	}
	return Blocked
}

// Publication is evidence classification only. In particular, observing the
// candidate does not prove this operation caused it, prove authorization or
// authorize consuming a receipt. A changed remote is not silently adopted.
type Publication struct {
	Version   int    `json:"version"`
	Operation string `json:"operation"`
	Scope     Scope  `json:"scope"`
	Old       string `json:"old"`
	Candidate string `json:"candidate"`
}

func (i Publication) Valid() bool {
	return i.Version == 1 && operation.MatchString(i.Operation) && i.Scope.valid() && validOID(i.Old) && validOID(i.Candidate) && i.Old != i.Candidate
}

// ParsePublication admits one canonical encoding; unknown, duplicate, reordered,
// null and trailing fields are rejected. It provides integrity of shape only,
// not authenticity or authorization.
func ParsePublication(data []byte) (Publication, error) {
	var i Publication
	invalid := errors.New("invalid or noncanonical fixture publication intent")
	if len(data) > 4096 || json.Unmarshal(data, &i) != nil || !i.Valid() {
		return Publication{}, invalid
	}
	encoded, e := json.Marshal(i)
	if e != nil || !bytes.Equal(data, encoded) {
		return Publication{}, invalid
	}
	return i, nil
}

type RemoteObservation struct {
	Scope                  Scope
	Head                   string
	Complete, WriterExited bool
}

func ReconcilePublication(i Publication, o RemoteObservation) Decision {
	if !i.Valid() || o.Scope != i.Scope {
		return Blocked
	}
	if !o.Complete || !o.WriterExited {
		return Uncertain
	}
	if !validOID(o.Head) {
		return Blocked
	}
	if o.Head == i.Candidate {
		return ObservedCandidate
	}
	if o.Head == i.Old {
		return Uncertain
	}
	return Blocked
}
