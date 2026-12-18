// Package money holds the only rounding rules of the service.
//
// Amounts are int64 minor units. Rounding is half away from zero and happens
// only in Percent and Ratio. Safe range: amounts below 10^11 minor units
// (1 billion in a 2-decimal currency). Percent multiplies in int64 and stays
// exact for base*bp < 9.2e18; Ratio multiplies in 128-bit and is exact for
// any int64 inputs whose result fits int64.
package money

import "math/big"

// Money is an amount in minor units of a lowercase ISO 4217 currency.
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// Percent returns base * bp / 10000, rounded half away from zero.
// bp are basis points: 3000 = 30 %.
func Percent(base int64, bp int) int64 {
	return divRound(base*int64(bp), 10000)
}

// Ratio returns amount * num / den, rounded half away from zero.
// It panics when den is 0.
func Ratio(amount, num, den int64) int64 {
	n := new(big.Int).Mul(big.NewInt(amount), big.NewInt(num))
	d := big.NewInt(den)
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	// |r|*2 >= |den| rounds away from zero; sign of the true quotient is n.Sign()*d.Sign().
	if new(big.Int).Abs(new(big.Int).Lsh(r, 1)).Cmp(new(big.Int).Abs(d)) >= 0 {
		q.Add(q, big.NewInt(int64(n.Sign()*d.Sign())))
	}
	return q.Int64()
}

// divRound divides n by a positive d, rounding half away from zero.
func divRound(n, d int64) int64 {
	q, r := n/d, n%d
	if r < 0 {
		r = -r
	}
	if r*2 >= d {
		if n < 0 {
			return q - 1
		}
		return q + 1
	}
	return q
}
