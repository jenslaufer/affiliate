package commission

import (
	"errors"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/money"
)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func ip(n int) *int { return &n }

var demoapp = Rule{Kind: "percent", ValueBP: 3000, Recurring: true, CapMonths: ip(12)}

func TestDemoappRule(t *testing.T) {
	got, err := Amount(demoapp, money.Money{Amount: 5530, Currency: "eur"})
	if err != nil {
		t.Fatal(err)
	}
	if want := (money.Money{Amount: 1659, Currency: "eur"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestAmountFixed(t *testing.T) {
	r := Rule{Kind: "fixed", Value: money.Money{Amount: 2000, Currency: "eur"}}
	got, err := Amount(r, money.Money{Amount: 99999, Currency: "eur"})
	if err != nil || got != r.Value {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestFixedCurrencyMismatch(t *testing.T) {
	r := Rule{Kind: "fixed", Value: money.Money{Amount: 2000, Currency: "eur"}}
	_, err := Amount(r, money.Money{Amount: 5000, Currency: "usd"})
	if !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("got %v", err)
	}
}

func TestAmountUnknownKind(t *testing.T) {
	if _, err := Amount(Rule{Kind: "x"}, money.Money{Amount: 1, Currency: "eur"}); err == nil {
		t.Fatal("want error")
	}
}

func TestEligibleCap(t *testing.T) {
	bound := d("2026-01-31")
	tests := []struct {
		name string
		r    Rule
		paid string
		want bool
	}{
		{"last day inside cap", demoapp, "2027-01-30", true},
		{"cap end exclusive", demoapp, "2027-01-31", false},
		{"after cap", demoapp, "2027-06-01", false},
		{"nil cap", Rule{Kind: "percent", Recurring: true}, "2035-01-01", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Eligible(tt.r, bound, d(tt.paid), false); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEligibleOneOff(t *testing.T) {
	r := Rule{Kind: "fixed", Recurring: false}
	if !Eligible(r, d("2026-01-01"), d("2026-01-01"), true) {
		t.Fatal("binding invoice must be eligible")
	}
	if Eligible(r, d("2026-01-01"), d("2026-02-01"), false) {
		t.Fatal("later invoice must not be eligible")
	}
}

func TestStatus(t *testing.T) {
	now := d("2026-03-01")
	pid := "p1"
	paid := d("2026-02-01")
	tests := []struct {
		name string
		e    EntryState
		want string
	}{
		{"blocked beats payout", EntryState{Blocked: true, PayoutID: &pid, PayoutPaidAt: &paid, HoldUntil: d("2026-01-01")}, "blocked"},
		{"paid", EntryState{PayoutID: &pid, PayoutPaidAt: &paid, HoldUntil: d("2026-01-01")}, "paid"},
		{"in payout", EntryState{PayoutID: &pid, HoldUntil: d("2026-01-01")}, "in_payout"},
		{"payable", EntryState{HoldUntil: d("2026-01-01")}, "payable"},
		{"payable at hold", EntryState{HoldUntil: now}, "payable"},
		{"pending", EntryState{HoldUntil: d("2026-03-02")}, "pending"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Status(tt.e, now); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPickOverrideWins(t *testing.T) {
	ov := Rule{Kind: "percent", ValueBP: 5000}
	rules := []DatedRule{{Rule: demoapp, ValidFrom: d("2026-01-01")}}
	got, ok := Pick(&ov, rules, d("2020-01-01"))
	if !ok || got.ValueBP != 5000 {
		t.Fatalf("got %+v %v", got, ok)
	}
}

func TestPickNewestValidFrom(t *testing.T) {
	a := Rule{Kind: "percent", ValueBP: 1000}
	b := Rule{Kind: "percent", ValueBP: 2000}
	rules := []DatedRule{{b, d("2026-06-01")}, {a, d("2026-01-01")}}
	got, ok := Pick(nil, rules, d("2026-05-31"))
	if !ok || got.ValueBP != 1000 {
		t.Fatalf("got %+v %v", got, ok)
	}
	got, ok = Pick(nil, rules, d("2026-06-01"))
	if !ok || got.ValueBP != 2000 {
		t.Fatalf("got %+v %v", got, ok)
	}
}

func TestPickNoneBeforeFirst(t *testing.T) {
	rules := []DatedRule{{demoapp, d("2026-01-01")}}
	if _, ok := Pick(nil, rules, d("2025-12-31")); ok {
		t.Fatal("want ok=false")
	}
	if _, ok := Pick(nil, nil, d("2026-01-01")); ok {
		t.Fatal("want ok=false for no rules")
	}
}
