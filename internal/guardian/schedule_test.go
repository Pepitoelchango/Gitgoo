package guardian

import (
	"testing"
	"time"
)

var start = time.Unix(1000, 0)

func at(n int) time.Time { return start.Add(time.Duration(n) * time.Second) }
func fresh(t testing.TB) *Schedule {
	t.Helper()
	s, e := New(Default(), start)
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func plan(t testing.TB, s *Schedule, now time.Time) Plan {
	t.Helper()
	p, e := s.Plan(now)
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func begin(t testing.TB, s *Schedule, now time.Time) {
	t.Helper()
	if _, e := s.Begin(now); e != nil {
		t.Fatal(e)
	}
}
func complete(t testing.TB, s *Schedule, now time.Time, ok bool) {
	t.Helper()
	if e := s.Complete(now, s.generation, ok); e != nil {
		t.Fatal(e)
	}
}
func notify(t testing.TB, s *Schedule, now time.Time) {
	t.Helper()
	if e := s.Notify(now); e != nil {
		t.Fatal(e)
	}
}
func TestSchedule(t *testing.T) {
	t.Run("fresh_and_idle", func(t *testing.T) {
		s := fresh(t)
		if !plan(t, s, start).Observe {
			t.Fatal("fresh must observe")
		}
		begin(t, s, start)
		complete(t, s, start, true)
		if p := plan(t, s, at(299)); p.Observe || !p.Wake.Equal(at(300)) {
			t.Fatal(p)
		}
		if p := plan(t, s, at(300)); !p.Observe || p.Reason != Audit {
			t.Fatal(p)
		}
	})
	t.Run("burst_coalesces", func(t *testing.T) {
		s := fresh(t)
		begin(t, s, start)
		complete(t, s, start, true)
		for i := 1; i <= 10000; i++ {
			notify(t, s, start.Add(time.Duration(i)*time.Microsecond))
		}
		last := start.Add(10 * time.Millisecond)
		p := plan(t, s, last)
		if p.Observe || !p.Wake.Equal(last.Add(2*time.Second)) {
			t.Fatal(p)
		}
		if p = plan(t, s, p.Wake); !p.Observe || p.Reason != Activity {
			t.Fatal(p)
		}
	})
	t.Run("continuous_activity_bounded", func(t *testing.T) {
		s := fresh(t)
		begin(t, s, start)
		complete(t, s, start, true)
		for i := 1; i <= 30; i++ {
			notify(t, s, at(i))
			if plan(t, s, at(i)).Observe {
				t.Fatal("premature observation")
			}
		}
		notify(t, s, at(31))
		if p := plan(t, s, at(31)); !p.Observe || p.Reason != Activity {
			t.Fatal(p)
		}
	})
	t.Run("events_during_observation_retained", func(t *testing.T) {
		s := fresh(t)
		begin(t, s, start)
		notify(t, s, at(1))
		if p := plan(t, s, at(2)); p.Observe || p.Reason != InFlight {
			t.Fatal(p)
		}
		if _, e := s.Begin(at(2)); e == nil {
			t.Fatal("duplicate")
		}
		complete(t, s, at(3), true)
		if p := plan(t, s, at(3)); !p.Observe || p.Reason != Activity {
			t.Fatal(p)
		}
	})
	t.Run("bounded_backoff", func(t *testing.T) {
		s := fresh(t)
		begin(t, s, start)
		complete(t, s, start, false)
		now := start
		for _, delay := range []int{2, 4, 8, 16, 32, 60, 60} {
			notify(t, s, now)
			p := plan(t, s, now)
			if p.Observe || p.Reason != Backoff || !p.Wake.Equal(now.Add(time.Duration(delay)*time.Second)) {
				t.Fatal(p)
			}
			now = p.Wake
			if p = plan(t, s, now); !p.Observe || p.Reason != Retry {
				t.Fatal(p)
			}
			begin(t, s, now)
			complete(t, s, now, false)
		}
		now = now.Add(time.Minute)
		begin(t, s, now)
		complete(t, s, now, true)
		if p := plan(t, s, now); p.Observe || !p.Wake.Equal(now.Add(5*time.Minute)) {
			t.Fatal(p)
		}
	})
	t.Run("clock_regression_and_invalid_state", func(t *testing.T) {
		s := fresh(t)
		if e := s.Complete(start, 0, true); e == nil {
			t.Fatal("unclaimed")
		}
		begin(t, s, start)
		complete(t, s, at(2), true)
		if _, e := s.Plan(at(1)); e == nil {
			t.Fatal("clock regression")
		}
		if _, e := s.Begin(at(3)); e == nil {
			t.Fatal("early claim")
		}
		var uninitialized Schedule
		if _, e := uninitialized.Plan(start); e == nil {
			t.Fatal("zero schedule")
		}
		if _, e := New(Config{}, start); e == nil {
			t.Fatal("invalid config")
		}
	})
}

func BenchmarkEventBurst(b *testing.B) {
	s := fresh(b)
	begin(b, s, start)
	complete(b, s, start, true)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if e := s.Notify(start); e != nil {
			b.Fatal(e)
		}
	}
}

func TestWatcherLoss(t *testing.T) {
	s := fresh(t)
	if p := plan(t, s, start); !p.FullAudit {
		t.Fatal("fresh requires full audit")
	}
	begin(t, s, start)
	complete(t, s, start, true)
	notify(t, s, at(1))
	if e := s.NotifyLoss(at(2)); e != nil {
		t.Fatal(e)
	}
	notify(t, s, at(3))
	if p := plan(t, s, at(5)); !p.Observe || !p.FullAudit {
		t.Fatal(p)
	}
	begin(t, s, at(5))
	if e := s.NotifyLoss(at(6)); e != nil {
		t.Fatal(e)
	}
	complete(t, s, at(7), true)
	if p := plan(t, s, at(8)); !p.Observe || !p.FullAudit {
		t.Fatal(p)
	}
	begin(t, s, at(8))
	complete(t, s, at(9), false)
	if p := plan(t, s, at(11)); !p.Observe || !p.FullAudit || p.Reason != Retry {
		t.Fatal(p)
	}
	begin(t, s, at(11))
	complete(t, s, at(11), true)
	notify(t, s, at(12))
	if p := plan(t, s, at(14)); !p.Observe || p.FullAudit {
		t.Fatal(p)
	}
}

func TestStaleCompletion(t *testing.T) {
	s := fresh(t)
	first, e := s.Begin(start)
	if e != nil || first.Claim == 0 {
		t.Fatal(first, e)
	}
	if e := s.Complete(start, first.Claim, true); e != nil {
		t.Fatal(e)
	}
	notify(t, s, at(1))
	second, e := s.Begin(at(3))
	if e != nil || second.Claim == first.Claim {
		t.Fatal(second, e)
	}
	if e := s.Complete(at(20), first.Claim, true); e == nil {
		t.Fatal("accepted stale completion")
	}
	if p := plan(t, s, at(4)); p.Reason != InFlight {
		t.Fatal(p)
	}
	if e := s.Complete(at(4), second.Claim, true); e != nil {
		t.Fatal(e)
	}
	if e := s.Complete(at(5), second.Claim, true); e == nil {
		t.Fatal("accepted duplicate completion")
	}
}
