package reservation

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	repoA = strings.Repeat("a", 64)
	repoB = strings.Repeat("b", 64)
	epoch = strings.Repeat("c", 32)
	now   = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
)

func request(repo string, n int) Request {
	return Request{Repository: repo, Owner: strings.Repeat("d", 32), Operation: fmt.Sprintf("%032x", n), Fingerprint: strings.Repeat("e", 64)}
}
func registry(t testing.TB, max int) *Registry {
	t.Helper()
	r, e := New(epoch, []string{repoA, repoB}, max)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func acquire(t *testing.T, r *Registry, q Request) Handle {
	t.Helper()
	h, p, e := r.Acquire(q, now, now.Add(time.Minute))
	if e != nil || p != Held {
		t.Fatalf("acquire: %s %v", p, e)
	}
	return h
}
func evidence(h Handle) CompletionEvidence {
	return CompletionEvidence{Handle: h, WriterReturned: true, ExactStateVerified: true}
}
func expect(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}
func TestOwnershipAndReplay(t *testing.T) {
	r := registry(t, 8)
	q := request(repoA, 1)
	h := acquire(t, r, q)
	same, p, e := r.Acquire(q, now.Add(time.Hour), now.Add(time.Minute))
	if e != nil || same != h || p != Held {
		t.Fatal("identical replay not idempotent")
	}
	for _, change := range []struct {
		name string
		edit func(*Request)
	}{
		{"owner", func(q *Request) { q.Owner = epoch }}, {"repository", func(q *Request) { q.Repository = repoB }}, {"payload", func(q *Request) { q.Fingerprint = repoB }},
	} {
		t.Run(change.name, func(t *testing.T) {
			v := q
			change.edit(&v)
			_, _, err := r.Acquire(v, now, now.Add(time.Minute))
			expect(t, err, ErrConflict)
		})
	}
	_, _, e = r.Acquire(q, now, now.Add(2*time.Minute))
	expect(t, e, ErrConflict)
	_, _, e = r.Acquire(request(repoA, 2), now, now.Add(time.Minute))
	expect(t, e, ErrBusy)
	independent := acquire(t, r, request(repoB, 3))
	if independent.Repository != repoB {
		t.Fatal("other repo blocked")
	}
	forged := h
	forged.Owner = epoch
	expect(t, r.Complete(forged, evidence(forged)), ErrState)
	expect(t, r.Complete(h, evidence(independent)), ErrState)
	expect(t, r.Complete(h, evidence(h)), nil)
	newer := acquire(t, r, request(repoA, 2))
	expect(t, r.Complete(h, evidence(h)), ErrState)
	expect(t, r.MarkUncertain(h), ErrState)
	_, p, e = r.Acquire(q, now, now.Add(time.Minute))
	if e != nil || p != Released {
		t.Fatal("released replay reopened")
	}
	s, e := r.View(repoA, now)
	if e != nil || s.Phase != Held {
		t.Fatal("stale replay freed new reservation")
	}
	expect(t, r.Complete(newer, evidence(newer)), nil)
}
func TestDeadlineAndUncertainty(t *testing.T) {
	r := registry(t, 8)
	h := acquire(t, r, request(repoA, 1))
	later := now.Add(2 * time.Minute)
	s, e := r.View(repoA, later)
	if e != nil || !s.Overdue || s.Phase != Held {
		t.Fatal("expired reservation must remain held")
	}
	_, _, e = r.Acquire(request(repoA, 2), later, later.Add(time.Minute))
	expect(t, e, ErrBusy)
	expect(t, r.MarkUncertain(h), nil)
	expect(t, r.MarkUncertain(h), nil)
	s, e = r.View(repoA, later)
	if e != nil || s.Phase != Uncertain {
		t.Fatal("missing uncertainty")
	}
	for _, tc := range []struct {
		name string
		ev   CompletionEvidence
	}{
		{"not reconciled", evidence(h)}, {"writer not returned", CompletionEvidence{Handle: h, ExactStateVerified: true, Reconciled: true}}, {"state unverified", CompletionEvidence{Handle: h, WriterReturned: true, Reconciled: true}},
	} {
		t.Run(tc.name, func(t *testing.T) { expect(t, r.Complete(h, tc.ev), ErrState) })
	}
	_, _, e = r.Acquire(request(repoA, 2), later, later.Add(time.Minute))
	expect(t, e, ErrBusy)
	ev := evidence(h)
	ev.Reconciled = true
	expect(t, r.Complete(h, ev), nil)
	s, e = r.View(repoA, later)
	if e != nil || s.Phase != Free || s.Overdue {
		t.Fatal("not released")
	}
}
func TestCapacityAndRestart(t *testing.T) {
	r := registry(t, 1)
	h := acquire(t, r, request(repoA, 1))
	expect(t, r.Complete(h, evidence(h)), nil)
	_, _, e := r.Acquire(request(repoB, 2), now, now.Add(time.Minute))
	expect(t, e, ErrCapacity)
	r2, e := New(strings.Repeat("f", 32), []string{repoA}, 1)
	expect(t, e, nil)
	h2 := acquire(t, r2, request(repoA, 1))
	expect(t, r2.Complete(h, evidence(h)), ErrState)
	expect(t, r2.MarkUncertain(h), ErrState)
	expect(t, r2.Complete(h2, evidence(h2)), nil)
}
func TestInvalidInputs(t *testing.T) {
	for _, tc := range []struct {
		epoch string
		repos []string
		max   int
	}{{"", []string{repoA}, 1}, {epoch, nil, 1}, {epoch, []string{repoA, repoA}, 1}, {epoch, []string{"C:/path"}, 1}, {epoch, []string{repoA}, 0}} {
		_, e := New(tc.epoch, tc.repos, tc.max)
		expect(t, e, ErrInvalid)
	}
	r := registry(t, 4)
	q := request(repoA, 1)
	for _, deadline := range []time.Time{time.Time{}, now, now.Add(-time.Second), now.Add(25 * time.Hour)} {
		_, _, e := r.Acquire(q, now, deadline)
		expect(t, e, ErrInvalid)
	}
	q.Repository = strings.Repeat("1", 64)
	_, _, e := r.Acquire(q, now, now.Add(time.Minute))
	expect(t, e, ErrUnknown)
	q.Repository = repoA
	q.Operation = strings.Repeat("0", 32)
	_, _, e = r.Acquire(q, now, now.Add(time.Minute))
	expect(t, e, ErrInvalid)
}
func TestConcurrentCompetition(t *testing.T) {
	r := registry(t, 64)
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 1; i <= 64; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, p, e := r.Acquire(request(repoA, n), now, now.Add(time.Minute))
			if e == nil && p == Held {
				winners.Add(1)
			} else if !errors.Is(e, ErrBusy) {
				t.Errorf("unexpected %v", e)
			}
			_, e = r.View(repoA, now)
			if e != nil {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	if winners.Load() != 1 {
		t.Fatalf("%d winners", winners.Load())
	}
}
func BenchmarkView(b *testing.B) {
	r := registry(b, 8)
	q := request(repoA, 1)
	_, _, e := r.Acquire(q, now, now.Add(time.Minute))
	if e != nil {
		b.Fatal(e)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, e = r.View(repoA, now); e != nil {
			b.Fatal(e)
		}
	}
}
