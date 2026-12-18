package iban_test

import (
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/iban"
)

func TestIBAN(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"DE89370400440532013000", true},
		{"de89 3704 0044 0532 0130 00", true},
		{"DE89370400440532013001", false},
		{"GB82WEST12345698765432", true},
		{"", false},
		{"DE89", false},
		{"1289370400440532013000", false},
		{"DE89370400440532013000!", false},
	} {
		if got := iban.Valid(tc.in); got != tc.want {
			t.Errorf("Valid(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	if got := iban.Normalize(" de89 3704\t0044 0532 0130 00 "); got != "DE89370400440532013000" {
		t.Fatalf("Normalize = %q", got)
	}
}
