package receiptgate

import (
	"strings"
	"testing"
	"time"

	"orionsoftware/gitautosync/internal/syncplan"
)

func fixture() (Binding, Receipt, CurrentApproval, Observation, time.Time) {
	now := time.Date(2026, 12, 5, 1, 0, 0, 0, time.UTC)
	p := syncplan.Publication{Version: 1, Operation: strings.Repeat("1", 32), Scope: syncplan.Scope{Repository: strings.Repeat("a", 64), Remote: strings.Repeat("b", 64), Branch: "refs/heads/main"}, Old: strings.Repeat("1", 40), Candidate: strings.Repeat("4", 40)}
	b := Binding{Publication: p, Project: strings.Repeat("c", 64), Mission: strings.Repeat("2", 32), Receipt: strings.Repeat("3", 32), Approval: strings.Repeat("d", 64)}
	commits := []string{strings.Repeat("2", 40), strings.Repeat("3", 40), p.Candidate}
	return b, Receipt{2, b, now.Add(-time.Hour), now.Add(time.Hour), append([]string(nil), commits...)}, CurrentApproval{Binding: b, ObservedAt: now, Complete: true, MissionCompleted: true, Effective: true, AllowPublish: true}, Observation{Publication: p, Complete: true, Fresh: true, AncestryVerified: true, ContentAllowed: true, LinearHistory: true, LocalHead: p.Candidate, RemoteHead: p.Old, Commits: append([]string(nil), commits...)}, now
}

func TestEvaluate(t *testing.T) {
	type mutate func(*Binding, *Receipt, *CurrentApproval, *Observation, *time.Time)
	cases := []struct {
		name   string
		want   Reason
		change mutate
	}{
		{"matching_fixture", Match, func(*Binding, *Receipt, *CurrentApproval, *Observation, *time.Time) {}},
		{"legacy_receipt", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) { r.Version = 1 }},
		{"zero_clock", Invalid, func(_ *Binding, _ *Receipt, _ *CurrentApproval, _ *Observation, n *time.Time) { *n = time.Time{} }},
		{"expiration_boundary", Expired, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, n *time.Time) { *n = r.Expires }},
		{"future_issue", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, n *time.Time) {
			r.Issued = n.Add(MaxClockSkew + time.Second)
			r.Expires = r.Issued.Add(time.Hour)
		}},
		{"excess_lifetime", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Expires = r.Issued.Add(MaxLifetime + time.Second)
		}},
		{"backwards_expiration", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Expires = r.Issued.Add(-time.Second)
		}},
		{"wrong_operation", BindingMismatch, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Publication.Operation = strings.Repeat("8", 32)
		}},
		{"wrong_repository", BindingMismatch, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Publication.Scope.Repository = strings.Repeat("e", 64)
		}},
		{"wrong_remote", BindingMismatch, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Publication.Scope.Remote = strings.Repeat("e", 64)
		}},
		{"wrong_project", BindingMismatch, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Project = strings.Repeat("e", 64)
		}},
		{"wrong_mission", BindingMismatch, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Mission = strings.Repeat("e", 32)
		}},
		{"wrong_receipt", BindingMismatch, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Receipt = strings.Repeat("e", 32)
		}},
		{"wrong_branch", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Binding.Publication.Scope.Branch = "refs/heads/other"
		}},
		{"changed_approval", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) {
			a.Binding.Approval = strings.Repeat("e", 64)
		}},
		{"stale_approval", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, n *time.Time) {
			a.ObservedAt = n.Add(-MaxApprovalAge - time.Second)
		}},
		{"future_approval", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, n *time.Time) {
			a.ObservedAt = n.Add(time.Second)
		}},
		{"missing_approval_time", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) {
			a.ObservedAt = time.Time{}
		}},
		{"revoked", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) { a.Revoked = true }},
		{"incomplete_exporter", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) { a.Complete = false }},
		{"mission_incomplete", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) {
			a.MissionCompleted = false
		}},
		{"test_mode", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) { a.TestMode = true }},
		{"no_publish", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) { a.AllowPublish = false }},
		{"review_not_effective", ApprovalMismatch, func(_ *Binding, _ *Receipt, a *CurrentApproval, _ *Observation, _ *time.Time) { a.Effective = false }},
		{"stale", Uncertain, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) { o.Fresh = false }},
		{"partial", Uncertain, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) { o.Complete = false }},
		{"remote_moved", Uncertain, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.RemoteHead = strings.Repeat("5", 40)
		}},
		{"local_moved", Uncertain, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.LocalHead = strings.Repeat("5", 40)
		}},
		{"changed_observation_scope", BindingMismatch, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.Publication.Scope.Remote = strings.Repeat("e", 64)
		}},
		{"reordered", RangeMismatch, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.Commits[0], o.Commits[1] = o.Commits[1], o.Commits[0]
		}},
		{"partial_range", RangeMismatch, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.Commits = o.Commits[1:]
		}},
		{"extra_commit", RangeMismatch, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.Commits = append([]string{strings.Repeat("8", 40)}, o.Commits...)
		}},
		{"duplicate_commit", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Commits[1] = r.Commits[0]
		}},
		{"base_in_range", Invalid, func(b *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Commits[0] = b.Publication.Old
		}},
		{"zero_commit", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Commits[0] = syncplan.Zero
		}},
		{"candidate_not_last", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Commits = r.Commits[:2]
		}},
		{"oversize_range", Invalid, func(_ *Binding, r *Receipt, _ *CurrentApproval, _ *Observation, _ *time.Time) {
			r.Commits = make([]string, MaxCommits+1)
		}},
		{"nonancestor", PolicyDenied, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.AncestryVerified = false
		}},
		{"blocked_content", PolicyDenied, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.ContentAllowed = false
		}},
		{"merge_history", PolicyDenied, func(_ *Binding, _ *Receipt, _ *CurrentApproval, o *Observation, _ *time.Time) {
			o.LinearHistory = false
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, r, a, o, n := fixture()
			c.change(&b, &r, &a, &o, &n)
			if got := Evaluate(b, r, a, o, n); got != c.want {
				t.Fatalf("got %s want %s", got, c.want)
			}
		})
	}
}
