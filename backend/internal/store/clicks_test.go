package store_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func TestPruneClicksUsesTimeIndex(t *testing.T) {
	db := testutil.NewDB(t)
	var plan string
	rows, err := db.Query(`EXPLAIN QUERY PLAN SELECT id FROM clicks WHERE ts < ?`, "x")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if !strings.Contains(plan, "clicks_ts") {
		t.Fatalf("prune scans the table:\n%s", plan)
	}
}

func TestPruneClicks(t *testing.T) {
	ctx, db := t.Context(), testutil.NewDB(t)
	_, product, partner := seed(t, db)
	cutoff := statusNow.AddDate(0, -13, 0)
	click := func(at time.Time) string {
		id, err := store.InsertClick(ctx, db, partner, product, "visitor", "/landing", "example.com", at)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldFree, oldBound, fresh := click(cutoff.Add(-time.Hour)), click(cutoff.Add(-time.Hour)), click(cutoff.Add(time.Hour))
	mustOK(t, db, `INSERT INTO referrals (id, partner_id, product_id, stripe_account, stripe_customer, source, click_id, bound_at)
		VALUES ('r1', ?, ?, 'acct', 'cus_1', 'link', ?, ?)`, partner, product, oldBound, store.FormatTime(cutoff))

	deleted, anonymized, err := store.PruneClicks(ctx, db, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 || anonymized != 1 {
		t.Fatalf("deleted %d, anonymized %d; want 1, 1", deleted, anonymized)
	}
	if _, err := store.ClickByID(ctx, db, oldFree); err != store.ErrNotFound {
		t.Errorf("old unreferenced click kept: %v", err)
	}
	var visitor string
	var path, referrer sql.NullString
	if err := db.QueryRow(`SELECT visitor_id, path, referrer FROM clicks WHERE id = ?`, oldBound).Scan(&visitor, &path, &referrer); err != nil {
		t.Fatalf("referenced click gone: %v", err)
	}
	if visitor != "" || path.Valid || referrer.Valid {
		t.Errorf("referenced click not anonymized: %q %v %v", visitor, path, referrer)
	}
	if err := db.QueryRow(`SELECT visitor_id FROM clicks WHERE id = ?`, fresh).Scan(&visitor); err != nil || visitor != "visitor" {
		t.Errorf("fresh click changed: %q %v", visitor, err)
	}
	if d, a, err := store.PruneClicks(ctx, db, cutoff); err != nil || d != 0 || a != 0 {
		t.Errorf("second run: %d %d %v; want 0 0", d, a, err)
	}
}
