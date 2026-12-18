package store

import "time"

// timeLayout is the fixed layout of every stored time: UTC, whole seconds.
// String comparison of times in SQL relies on it.
const timeLayout = "2006-01-02T15:04:05Z"

// FormatTime renders t as UTC text with second precision. Write times only through it.
func FormatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

// ParseTime parses text written by FormatTime.
func ParseTime(s string) (time.Time, error) { return time.Parse(timeLayout, s) }
