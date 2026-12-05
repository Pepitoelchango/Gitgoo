package syncplan

// PreparedCandidate is a provisional, unapproved candidate from an isolated
// worktree. The parent must be the exact remote base and the original source
// must still match. No merge, promotion, approval or publication is implied.
type PreparedCandidate struct {
	Scope                      Scope
	Source, Base, Commit, Tree string
}

type CandidateObservation struct {
	Scope                                                        Scope
	Source, Remote, Commit, Tree, Parent, CherryPickHead         string
	Complete, Quiescent, Detached, Clean, SingleParent, Conflict bool
}

const (
	CandidatePrepared Decision = "candidate_prepared_not_approved"
	CandidateConflict Decision = "candidate_conflict_preserved"
)

func AssessCandidate(c PreparedCandidate, o CandidateObservation) Decision {
	if !c.Scope.valid() || o.Scope != c.Scope || !validOID(c.Source) || !validOID(c.Base) || c.Source == c.Base {
		return Blocked
	}
	if !o.Complete || !o.Quiescent {
		return Uncertain
	}
	if o.Source != c.Source || o.Remote != c.Base || !o.Detached {
		return Blocked
	}
	if o.Conflict {
		if c.Commit != "" || c.Tree != "" || o.Clean || o.Commit != c.Base || o.CherryPickHead != c.Source {
			return Blocked
		}
		return CandidateConflict
	}
	if o.CherryPickHead != "" || !validOID(c.Commit) || !validOID(c.Tree) || c.Commit == c.Base || c.Commit == c.Source || !o.Clean || !o.SingleParent || o.Commit != c.Commit || o.Tree != c.Tree || o.Parent != c.Base {
		return Blocked
	}
	return CandidatePrepared
}
