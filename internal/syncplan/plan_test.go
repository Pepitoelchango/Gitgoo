package syncplan

import (
	"encoding/json"
	"strings"
	"testing"
)

func scope() Scope        { return Scope{strings.Repeat("a", 64), strings.Repeat("b", 64), "refs/heads/main"} }
func sha(c string) string { return strings.Repeat(c, 40) }
func TestPlan(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Observation)
		want   Decision
	}{
		{"behind", func(o *Observation) {}, FastForwardCandidate},
		{"equal", func(o *Observation) { o.Remote = o.Local; o.LiveRemote = o.Local; o.Relation = Equal }, Current},
		{"ahead", func(o *Observation) { o.Relation = Ahead }, LocalAhead},
		{"divergence", func(o *Observation) { o.Relation = Divergent }, Divergence},
		{"dirty", func(o *Observation) { o.Clean = false }, Dirty},
		{"unconfirmed_writer", func(o *Observation) { o.Quiescent = false }, Uncertain},
		{"stale_fetch", func(o *Observation) { o.LiveRemote = sha("3") }, Uncertain},
		{"missing_live_remote", func(o *Observation) { o.LiveRemote = "" }, Blocked},
		{"incomplete", func(o *Observation) { o.Complete = false }, Uncertain},
		{"wrong_repo", func(o *Observation) { o.Scope.Repository = strings.Repeat("c", 64) }, Blocked},
		{"wrong_remote", func(o *Observation) { o.Scope.Remote = strings.Repeat("c", 64) }, Blocked},
		{"wrong_branch", func(o *Observation) { o.Scope.Branch = "refs/heads/other" }, Blocked},
		{"detached", func(o *Observation) { o.OnBranch = false }, Blocked},
		{"zero_oid", func(o *Observation) { o.Remote = Zero }, Blocked},
		{"invalid_oid", func(o *Observation) { o.Remote = "HEAD" }, Blocked},
		{"equal_inconsistent", func(o *Observation) { o.Relation = Equal }, Blocked},
		{"behind_inconsistent", func(o *Observation) { o.Remote = o.Local; o.LiveRemote = o.Local }, Blocked},
		{"invalid_relation", func(o *Observation) { o.Relation = "unknown" }, Blocked},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := Observation{Scope: scope(), Local: sha("1"), Remote: sha("2"), LiveRemote: sha("2"), Relation: Behind, Complete: true, Clean: true, Quiescent: true, OnBranch: true}
			c.change(&o)
			if got := Plan(scope(), o); got != c.want {
				t.Fatalf("%s != %s", got, c.want)
			}
		})
	}
}
func TestPublicationEvidence(t *testing.T) {
	i := Publication{1, strings.Repeat("a", 32), scope(), sha("1"), sha("2")}
	cases := []struct {
		name   string
		change func(*RemoteObservation)
		want   Decision
	}{
		{"exact", func(o *RemoteObservation) {}, ObservedCandidate},
		{"old_not_retried", func(o *RemoteObservation) { o.Head = i.Old }, Uncertain},
		{"changed", func(o *RemoteObservation) { o.Head = sha("3") }, Blocked},
		{"missing", func(o *RemoteObservation) { o.Complete = false }, Uncertain},
		{"writer_running", func(o *RemoteObservation) { o.WriterExited = false }, Uncertain},
		{"wrong_remote", func(o *RemoteObservation) { o.Scope.Remote = strings.Repeat("c", 64) }, Blocked},
		{"wrong_branch", func(o *RemoteObservation) { o.Scope.Branch = "refs/heads/other" }, Blocked},
		{"zero_head", func(o *RemoteObservation) { o.Head = Zero }, Blocked},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := RemoteObservation{i.Scope, i.Candidate, true, true}
			c.change(&o)
			if got := ReconcilePublication(i, o); got != c.want {
				t.Fatalf("%s != %s", got, c.want)
			}
			if got := ReconcilePublication(i, o); got != c.want {
				t.Fatal("classification not idempotent")
			}
		})
	}
	if got := ReconcilePublication(Publication{1, i.Operation, scope(), i.Candidate, i.Candidate}, RemoteObservation{scope(), i.Candidate, true, true}); got != Blocked {
		t.Fatal("no-op intent accepted")
	}
}

func TestParsePublication(t *testing.T) {
	i := Publication{1, strings.Repeat("a", 32), scope(), sha("1"), sha("2")}
	b, e := json.Marshal(i)
	if e != nil {
		t.Fatal(e)
	}
	if parsed, e := ParsePublication(b); e != nil || parsed != i {
		t.Fatal("canonical intent rejected")
	}
	for n, s := range map[string]string{"duplicate": "{\"version\":1," + string(b[1:]), "extra": string(b[:len(b)-1]) + ",\"unknown\":true}", "trailing": string(b) + "{}", "null": "null", "whitespace": " " + string(b), "oversize": strings.Repeat("x", 4097), "invalid_operation": strings.Replace(string(b), i.Operation, "bad", 1), "invalid_version": strings.Replace(string(b), "\"version\":1", "\"version\":2", 1)} {
		t.Run(n, func(t *testing.T) {
			if _, e := ParsePublication([]byte(s)); e == nil {
				t.Fatal("invalid intent accepted")
			}
		})
	}
}
