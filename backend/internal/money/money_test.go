package money_test

import (
	"testing"

	"github.com/jenslaufer/affiliate/backend/internal/money"
)

func TestPercentHalfAwayFromZero(t *testing.T) {
	cases := []struct {
		base int64
		bp   int
		want int64
	}{
		{5530, 3000, 1659},
		{5, 1000, 1},
		{-5, 1000, -1},
		{4, 1000, 0},
	}
	for _, c := range cases {
		if got := money.Percent(c.base, c.bp); got != c.want {
			t.Errorf("Percent(%d, %d) = %d, want %d", c.base, c.bp, got, c.want)
		}
	}
}

func TestRatio(t *testing.T) {
	cases := []struct{ amount, num, den, want int64 }{
		{1659, 1, 2, 830},
		{1659, 6581, 6581, 1659},
		{1659, 0, 6581, 0},
		{-1659, 1, 2, -830},
	}
	for _, c := range cases {
		if got := money.Ratio(c.amount, c.num, c.den); got != c.want {
			t.Errorf("Ratio(%d, %d, %d) = %d, want %d", c.amount, c.num, c.den, got, c.want)
		}
	}
}
