package httpapi

import (
	"testing"
	"time"
)

func TestIPLimiterEvictsIdleEntries(t *testing.T) {
	l := newIPLimiter()
	now := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	l.allow("1.1.1.1", now)
	l.allow("2.2.2.2", now.Add(9*time.Minute))
	l.allow("3.3.3.3", now.Add(12*time.Minute)) // sweep: 1.1.1.1 idle for 12 min, 2.2.2.2 for 3 min
	if _, ok := l.entries["1.1.1.1"]; ok || len(l.entries) != 2 {
		t.Fatalf("entries: %v", l.entries)
	}
}
