package store_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/commission"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

var statusNow = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

// insertState inserts an entry in the given state and returns its id.
func insertState(t *testing.T, db *sql.DB, partner, product, issuer string, st commission.EntryState, referral string) string {
	t.Helper()
	id := store.NewID()
	var payout *string
	if st.PayoutID != nil {
		p := store.NewID()
		payout = &p
		var paid *string
		if st.PayoutPaidAt != nil {
			s := store.FormatTime(*st.PayoutPaidAt)
			paid = &s
		}
		mustOK(t, db, `INSERT INTO payouts (id, partner_id, issuer_id, currency, period, credit_note_number, net, vat_rate_bp,
			vat_amount, gross, issuer_snapshot, billing_snapshot, payout_snapshot, entries_count, created_at, paid_at)
			VALUES (?,?,?,'eur',?,?,100,0,0,100,'{}','{}','{}',1,?,?)`, p, partner, issuer, p, p, ts, paid)
	}
	mustOK(t, db, `INSERT INTO ledger_entries (id, partner_id, product_id, issuer_id, referral_id, kind, amount, currency,
		earned_at, hold_until, payout_id, blocked, created_at) VALUES (?,?,?,?,?, 'commission', 100, 'eur', ?, ?, ?, ?, ?)`,
		id, partner, product, issuer, nullStr(referral), ts, store.FormatTime(st.HoldUntil), payout, st.Blocked, ts)
	return id
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func sqlStatuses(t *testing.T, db *sql.DB, now time.Time) map[string]string {
	t.Helper()
	rows, err := db.Query(`SELECT le.id, `+store.StatusSQL+` FROM `+store.LedgerFrom, store.FormatTime(now))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, st string
		if err := rows.Scan(&id, &st); err != nil {
			t.Fatal(err)
		}
		out[id] = st
	}
	return out
}

func TestStatusSQLMatchesGo(t *testing.T) {
	db := testutil.NewDB(t)
	issuer, product, partner := seed(t, db)
	past, future := statusNow.Add(-time.Hour), statusNow.Add(time.Hour)
	payout, paidAt := "x", statusNow.Add(-time.Minute)
	cases := map[string]commission.EntryState{
		"blocked":          {Blocked: true, HoldUntil: past},
		"blocked+paid":     {Blocked: true, PayoutID: &payout, PayoutPaidAt: &paidAt, HoldUntil: past},
		"paid":             {PayoutID: &payout, PayoutPaidAt: &paidAt, HoldUntil: past},
		"in_payout":        {PayoutID: &payout, HoldUntil: future},
		"payable":          {HoldUntil: past},
		"payable boundary": {HoldUntil: statusNow},
		"pending":          {HoldUntil: future},
	}
	ids := map[string]string{}
	for name, st := range cases {
		ids[name] = insertState(t, db, partner, product, issuer, st, "")
	}
	got := sqlStatuses(t, db, statusNow)
	for name, st := range cases {
		if want := commission.Status(st, statusNow); got[ids[name]] != want {
			t.Errorf("%s: sql %q, go %q", name, got[ids[name]], want)
		}
	}
	if got[ids["payable boundary"]] != commission.StatusPayable {
		t.Errorf("boundary: %q", got[ids["payable boundary"]])
	}
}

// After an unblock the status follows hold_until again (Task 11 left this unchecked).
func TestStatusAfterUnblock(t *testing.T) {
	db := testutil.NewDB(t)
	issuer, product, partner := seed(t, db)
	ref := store.Referral{PartnerID: partner, ProductID: product, Account: "acme", Customer: "cus_1", Source: "code",
		BoundAt: statusNow, Blocked: true, BlockedReason: "self_referral"}
	if err := store.InsertReferral(t.Context(), db, &ref); err != nil {
		t.Fatal(err)
	}
	due := insertState(t, db, partner, product, issuer, commission.EntryState{Blocked: true, HoldUntil: statusNow.Add(-time.Hour)}, ref.ID)
	held := insertState(t, db, partner, product, issuer, commission.EntryState{Blocked: true, HoldUntil: statusNow.Add(time.Hour)}, ref.ID)
	got := sqlStatuses(t, db, statusNow)
	if got[due] != "blocked" || got[held] != "blocked" {
		t.Fatalf("before unblock: %v", got)
	}
	if err := store.UnblockReferral(t.Context(), db, ref.ID); err != nil {
		t.Fatal(err)
	}
	got = sqlStatuses(t, db, statusNow)
	if got[due] != "payable" || got[held] != "pending" {
		t.Fatalf("after unblock: %v", got)
	}
}

func TestStatusTotals(t *testing.T) {
	db := testutil.NewDB(t)
	issuer, product, partner := seed(t, db)
	past, future := statusNow.Add(-time.Hour), statusNow.Add(time.Hour)
	insertState(t, db, partner, product, issuer, commission.EntryState{HoldUntil: past}, "")
	insertState(t, db, partner, product, issuer, commission.EntryState{HoldUntil: past}, "")
	insertState(t, db, partner, product, issuer, commission.EntryState{HoldUntil: future}, "")
	got, err := store.StatusTotals(t.Context(), db, store.TotalsFilter{PartnerID: partner}, statusNow)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Totals{Currency: "eur", Payable: 200, Pending: 100}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	from, to := statusNow, statusNow.Add(time.Second)
	got, _ = store.StatusTotals(t.Context(), db, store.TotalsFilter{From: &to, To: &from}, statusNow)
	if len(got) != 0 {
		t.Fatalf("empty range: %+v", got)
	}
}
