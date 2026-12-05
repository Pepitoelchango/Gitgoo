package recovery

import (
	"encoding/json"
	"strings"
	"testing"
)

func fixture() (Intent, Observation) {
	i := Intent{1, strings.Repeat("a", 32), strings.Repeat("b", 64), Ref, Zero, strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40), strings.Repeat("4", 40), strings.Repeat("5", 40)}
	return i, Observation{i.Repository, i.Ref, i.Commit, i.Tree, i.StagedCommit, i.StagedTree, i.Base, true, true, true}
}
func TestAssessEvidence(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Intent, *Observation)
		want   Decision
	}{
		{"exact", func(*Intent, *Observation) {}, ExactEvidence},
		{"unknown_version", func(i *Intent, o *Observation) { i.Version = 2 }, Blocked},
		{"invalid_operation", func(i *Intent, o *Observation) { i.Operation = "bad" }, Blocked},
		{"public_ref", func(i *Intent, o *Observation) { i.Ref = "refs/heads/main" }, Blocked},
		{"noncreate", func(i *Intent, o *Observation) { i.Old = i.Base }, Blocked},
		{"wrong_repo", func(i *Intent, o *Observation) { o.Repository = strings.Repeat("f", 64) }, Blocked},
		{"wrong_ref", func(i *Intent, o *Observation) { o.Ref = "refs/heads/main" }, Blocked},
		{"missing", func(i *Intent, o *Observation) { o.Present = false }, Uncertain},
		{"incomplete", func(i *Intent, o *Observation) { o.Complete = false }, Uncertain},
		{"writer_not_returned", func(i *Intent, o *Observation) { o.Returned = false }, Uncertain},
		{"different_commit", func(i *Intent, o *Observation) { o.Commit = i.Base }, Blocked},
		{"different_tree", func(i *Intent, o *Observation) { o.Tree = i.StagedTree }, Blocked},
		{"different_staged_commit", func(i *Intent, o *Observation) { o.StagedCommit = i.Base }, Blocked},
		{"different_staged_tree", func(i *Intent, o *Observation) { o.StagedTree = i.Tree }, Blocked},
		{"different_base", func(i *Intent, o *Observation) { o.Base = i.StagedCommit }, Blocked},
		{"zero_tree", func(i *Intent, o *Observation) { i.Tree = Zero; o.Tree = Zero }, Blocked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			i, o := fixture()
			tc.change(&i, &o)
			if got := Assess(i, o); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
			if got := Assess(i, o); got != tc.want {
				t.Fatal("non-idempotent evidence classification")
			}
		})
	}
}

func TestParseIntent(t *testing.T) {
	i, _ := fixture()
	b, e := json.Marshal(i)
	if e != nil {
		t.Fatal(e)
	}
	if got, e := ParseIntent(b); e != nil || got != i {
		t.Fatal("canonical intent rejected")
	}
	bad := map[string]string{"duplicate": "{\"version\":1," + string(b[1:]), "extra": string(b[:len(b)-1]) + ",\"unknown\":true}", "trailing": string(b) + "{}", "null": "null", "whitespace": " " + string(b), "oversize": strings.Repeat("x", 4097), "invalid_ref": strings.Replace(string(b), Ref, "refs/heads/main", 1)}
	for n, s := range bad {
		t.Run(n, func(t *testing.T) {
			if _, e := ParseIntent([]byte(s)); e == nil {
				t.Fatal("invalid intent accepted")
			}
		})
	}
}
