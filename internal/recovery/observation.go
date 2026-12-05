// Package recovery defines a provisional, storage-independent checkpoint contract.
// It classifies evidence; it neither grants authorization nor writes Git or a ledger.
package recovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
)

const Ref = "refs/gitautosync/checkpoints/recovery-lab"
const Zero = "0000000000000000000000000000000000000000"

var oid = regexp.MustCompile(`^[0-9a-f]{40}$`)
var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)
var operation = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Intent binds the complete two-layer fixture checkpoint. The schema is NOT
// the AutoDev handoff/R3 receipt. Only SHA-1, create-only and one private ref
// are supported in this experimental contract.
type Intent struct {
	Version      int    `json:"version"`
	Operation    string `json:"operation"`
	Repository   string `json:"repository"`
	Ref          string `json:"ref"`
	Old          string `json:"old"`
	Base         string `json:"base"`
	StagedCommit string `json:"staged_commit"`
	StagedTree   string `json:"staged_tree"`
	Commit       string `json:"commit"`
	Tree         string `json:"tree"`
}

func validOID(v string) bool { return oid.MatchString(v) && v != Zero }
func (i Intent) Valid() bool {
	return i.Version == 1 && operation.MatchString(i.Operation) && digest.MatchString(i.Repository) && i.Ref == Ref && i.Old == Zero && validOID(i.Base) && validOID(i.StagedCommit) && validOID(i.StagedTree) && validOID(i.Commit) && validOID(i.Tree) && i.Commit != i.StagedCommit && i.StagedCommit != i.Base && i.Commit != i.Base
}

// Observation must be supplied by a trusted read-only adapter. Returned is
// positive evidence of writer return in this fixture, not a lease timeout.
// A caller-provided bool is not itself proof of production quiescence.
type Observation struct {
	Repository, Ref, Commit, Tree, StagedCommit, StagedTree, Base string
	Present, Complete, Returned                                   bool
}
type Decision string

const (
	Blocked       Decision = "blocked"
	Uncertain     Decision = "uncertain"
	ExactEvidence Decision = "observed_exact_pending_ledger_confirmation"
)

// Assess never retries or changes an operation. Even an exact observation
// requires an independent transactional confirmation and applicable authority.
func Assess(i Intent, o Observation) Decision {
	if !i.Valid() || o.Repository != i.Repository || o.Ref != i.Ref {
		return Blocked
	}
	if !o.Returned || !o.Complete || !o.Present {
		return Uncertain
	}
	if o.Commit != i.Commit || o.Tree != i.Tree || o.StagedCommit != i.StagedCommit || o.StagedTree != i.StagedTree || o.Base != i.Base {
		return Blocked
	}
	return ExactEvidence
}

// ParseIntent is a deliberately canonical fixture wire format. Reject unknown,
// duplicate or reordered fields, whitespace, nulls and trailing data by requiring
// byte-for-byte equality with the sole encoding. Not an authenticated API.
func ParseIntent(data []byte) (Intent, error) {
	var i Intent
	invalid := errors.New("invalid or noncanonical fixture intent")
	if len(data) > 4096 || json.Unmarshal(data, &i) != nil || !i.Valid() {
		return Intent{}, invalid
	}
	canonical, e := json.Marshal(i)
	if e != nil || !bytes.Equal(data, canonical) {
		return Intent{}, invalid
	}
	return i, nil
}
