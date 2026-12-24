package ratelimit

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := New(3, time.Second)
	l.now = func() time.Time { return now }
	take := func(key string, want int) {
		t.Helper()
		got := 0
		for l.Allow(key) {
			got++
		}
		if got != want {
			t.Fatalf("%s got %d, want %d", key, got, want)
		}
	}
	take("a", 3) // the burst
	take("b", 3) // of its own
	now = now.Add(1500 * time.Millisecond)
	take("a", 1)
	now = now.Add(500 * time.Millisecond)
	take("a", 1) // the half from before counts
	now = now.Add(time.Hour)
	take("a", 3) // never more than the burst
	if len(l.buckets) != 1 {
		t.Errorf("%d buckets kept, want only the one in use", len(l.buckets))
	}
}
