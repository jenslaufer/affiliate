package store

import (
	"testing"
	"time"
)

func TestFormatTimeIsUTCSeconds(t *testing.T) {
	in := time.Date(2026, 11, 23, 11, 0, 5, 999_000_000, time.FixedZone("x", 3600))
	got := FormatTime(in)
	if got != "2026-11-23T10:00:05Z" {
		t.Fatalf("got %q", got)
	}
	back, err := ParseTime(got)
	if err != nil || !back.Equal(in.Truncate(time.Second)) {
		t.Fatalf("round trip: %v %v", back, err)
	}
}
