package localapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"orionsoftware/gitautosync/internal/reservation"
	"strings"
	"testing"
	"time"
)

var repo = strings.Repeat("a", 64)
var other = strings.Repeat("b", 64)
var id = strings.Repeat("c", 32)

func query(repository string) []byte {
	b, _ := json.Marshal(Query{Version: 1, RequestID: id, Method: "reservation.status", Repository: repository})
	return b
}
func TestReadOnlyStatus(t *testing.T) {
	r, e := reservation.New(id, []string{repo, other}, 4)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	q := query(repo)
	out, e := QueryStatus(r, repo, q, now)
	if e != nil || out.RequestID != id || out.Status.Phase != reservation.Free || out.Evidence != "volatile_fixture_observation_not_authority" || !out.ObservedAt.Equal(now) {
		t.Fatalf("unexpected response: %+v %v", out, e)
	}
	owner := strings.Repeat("d", 32)
	operation := strings.Repeat("e", 32)
	fingerprint := strings.Repeat("f", 64)
	h, _, e := r.Acquire(reservation.Request{Repository: repo, Owner: owner, Operation: operation, Fingerprint: fingerprint}, now, now.Add(time.Minute))
	if e != nil {
		t.Fatal(e)
	}
	out, e = QueryStatus(r, repo, q, now.Add(time.Hour))
	if e != nil || out.Status.Phase != reservation.Held || !out.Status.Overdue {
		t.Fatal("expected held overdue")
	}
	b, _ := json.Marshal(out)
	for _, secret := range []string{owner, operation, fingerprint} {
		if bytes.Contains(b, []byte(secret)) {
			t.Fatal("private reservation data leaked")
		}
	}
	if e = r.MarkUncertain(h); e != nil {
		t.Fatal(e)
	}
	out, e = QueryStatus(r, repo, q, now)
	if e != nil || out.Status.Phase != reservation.Uncertain {
		t.Fatal("uncertainty hidden")
	}
	for _, scope := range []string{"", other} {
		if _, e = QueryStatus(r, scope, q, now); !errors.Is(e, ErrDenied) {
			t.Fatal("scope bypass")
		}
	}
	unknown := strings.Repeat("1", 64)
	if _, e = QueryStatus(r, unknown, query(unknown), now); !errors.Is(e, ErrDenied) {
		t.Fatal("unknown disclosed")
	}
}
func TestStrictWire(t *testing.T) {
	good := string(query(repo))
	for name, s := range map[string]string{
		"duplicate":      strings.Replace(good, `"version":1`, `"version":1,"version":1`, 1),
		"unknown":        strings.Replace(good, `"version":1`, `"version":1,"scope":"all"`, 1),
		"wrong_case":     strings.Replace(good, `"version"`, `"Version"`, 1),
		"null":           strings.Replace(good, `"version":1`, `"version":null`, 1),
		"method":         strings.Replace(good, "reservation.status", "reservation.release", 1),
		"future_version": strings.Replace(good, `"version":1`, `"version":2`, 1),
		"missing":        strings.Replace(good, `"version":1,`, ``, 1),
		"path":           strings.Replace(good, repo, `C:\\repo`, 1),
		"trailing":       good + `{}`, "array": `[]`, "oversized": good + strings.Repeat(" ", MaxRequestBytes),
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := Parse([]byte(s)); !errors.Is(e, ErrRequest) {
				t.Fatalf("accepted malformed %s", name)
			}
		})
	}
	reordered := `{ "repository":"` + repo + `", "method":"reservation.status", "request_id":"` + id + `", "version":1 }`
	if _, e := Parse([]byte(reordered)); e != nil {
		t.Fatal(e)
	}
}
