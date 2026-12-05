package syncplan

import "testing"

func TestAssessCandidate(t *testing.T) {
	c := PreparedCandidate{scope(), sha("1"), sha("2"), sha("3"), sha("4")}
	cases := []struct {
		name   string
		change func(*PreparedCandidate, *CandidateObservation)
		want   Decision
	}{
		{"exact", func(c *PreparedCandidate, o *CandidateObservation) {}, CandidatePrepared},
		{"remote_drift", func(c *PreparedCandidate, o *CandidateObservation) { o.Remote = sha("5") }, Blocked},
		{"source_drift", func(c *PreparedCandidate, o *CandidateObservation) { o.Source = sha("5") }, Blocked},
		{"wrong_tree", func(c *PreparedCandidate, o *CandidateObservation) { o.Tree = sha("5") }, Blocked},
		{"wrong_parent", func(c *PreparedCandidate, o *CandidateObservation) { o.Parent = sha("5") }, Blocked},
		{"merge_commit", func(c *PreparedCandidate, o *CandidateObservation) { o.SingleParent = false }, Blocked},
		{"attached", func(c *PreparedCandidate, o *CandidateObservation) { o.Detached = false }, Blocked},
		{"dirty", func(c *PreparedCandidate, o *CandidateObservation) { o.Clean = false }, Blocked},
		{"uncertain", func(c *PreparedCandidate, o *CandidateObservation) { o.Quiescent = false }, Uncertain},
		{"conflict", func(c *PreparedCandidate, o *CandidateObservation) {
			c.Commit = ""
			c.Tree = ""
			o.Commit = c.Base
			o.Clean = false
			o.Conflict = true
			o.CherryPickHead = c.Source
		}, CandidateConflict},
		{"clean_with_pending_cherry_pick", func(c *PreparedCandidate, o *CandidateObservation) { o.CherryPickHead = c.Source }, Blocked},
		{"conflict_wrong_source", func(c *PreparedCandidate, o *CandidateObservation) {
			c.Commit = ""
			c.Tree = ""
			o.Commit = c.Base
			o.Clean = false
			o.Conflict = true
			o.CherryPickHead = sha("5")
		}, Blocked},
		{"conflict_without_source", func(c *PreparedCandidate, o *CandidateObservation) {
			c.Commit = ""
			c.Tree = ""
			o.Commit = c.Base
			o.Clean = false
			o.Conflict = true
		}, Blocked},
		{"conflict_claims_commit", func(c *PreparedCandidate, o *CandidateObservation) {
			o.Conflict = true
			o.Clean = false
			o.Commit = c.Base
		}, Blocked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copy := c
			o := CandidateObservation{Scope: c.Scope, Source: c.Source, Remote: c.Base, Commit: c.Commit, Tree: c.Tree, Parent: c.Base, Complete: true, Quiescent: true, Detached: true, Clean: true, SingleParent: true}
			tc.change(&copy, &o)
			if got := AssessCandidate(copy, o); got != tc.want {
				t.Fatalf("%s != %s", got, tc.want)
			}
		})
	}
}
