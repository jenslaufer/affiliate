package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"sort"
	"testing"

	_ "modernc.org/sqlite"
)

// openRaw opens a database without running migrations, with the same pragmas as Open.
func openRaw(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// applyThrough applies every migration up to (and including) lastVersion, as the old schema was.
func applyThrough(t *testing.T, db *sql.DB, lastVersion string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, f := range files {
		body, err := migrationsFS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyMigration(ctx, db, f, string(body)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
		if f == lastVersion {
			return
		}
	}
}

func apply006(t *testing.T, db *sql.DB) {
	t.Helper()
	body, err := migrationsFS.ReadFile("migrations/006_programs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMigration(context.Background(), db, "migrations/006_programs.sql", string(body)); err != nil {
		t.Fatalf("apply 006: %v", err)
	}
}

var migratedTables = []string{"issuers", "products", "commission_rules", "partners", "partner_rates", "partner_codes",
	"clicks", "referrals", "attribution_misses", "payouts", "ledger_entries", "processed_events"}

func counts(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, tbl := range migratedTables {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		out[tbl] = n
	}
	return out
}

// maturedSums returns the summed unpaid, unblocked, matured balance per partner|issuer|currency,
// the quantity a payout run tallies. where is extra SQL (e.g. the program join after migration).
func maturedSums(t *testing.T, db *sql.DB, query string) map[string]int64 {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var p, i, c string
		var sum int64
		if err := rows.Scan(&p, &i, &c, &sum); err != nil {
			t.Fatal(err)
		}
		out[p+"|"+i+"|"+c] = sum
	}
	return out
}

// TestMigration006 builds the pre-multi-program schema, seeds it, runs migration 006 and checks
// that no row was lost, every product and partner moved to program 'solytics', and the matured
// balance a payout run would total is unchanged (issue #9 migration verification).
func TestMigration006(t *testing.T) {
	db := openRaw(t)
	applyThrough(t, db, "migrations/005_clicks_ts_index.sql")
	ctx := context.Background()

	// Seed old-schema rows: an issuer, a product, two partners, rules, a code, clicks, a referral,
	// a miss, ledger entries and a payout.
	mustExec := func(q string, args ...any) {
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	iss, prod, p1, p2 := NewID(), NewID(), NewID(), NewID()
	ts := "2026-11-20T10:00:00Z"
	mustExec(`INSERT INTO issuers (id, legal_name, address_line1, postal_code, city, country, credit_note_prefix, created_at)
		VALUES (?, 'Solytics GmbH', 'Weg 1', '10115', 'Berlin', 'DE', 'GS-', ?)`, iss, ts)
	mustExec(`INSERT INTO products (id, slug, name, issuer_id, stripe_account, app_key, landing_url, created_at)
		VALUES (?, 'bp', 'Demoapp', ?, 'acme', 'bp', 'https://bp.test', ?)`, prod, iss, ts)
	mustExec(`INSERT INTO partners (id, sub, email, ref, status, vat_rate_bp, created_at)
		VALUES (?, 's1', 'a@x.de', 'anna', 'active', 1900, ?)`, p1, ts)
	mustExec(`INSERT INTO partners (id, sub, email, ref, status, created_at) VALUES (?, 's2', 'b@x.de', 'bert', 'active', ?)`, p2, ts)
	mustExec(`INSERT INTO commission_rules (id, product_id, kind, value_bp, recurring, valid_from, created_at)
		VALUES (?, ?, 'percent', 3000, 1, ?, ?)`, NewID(), prod, ts, ts)
	mustExec(`INSERT INTO partner_codes (id, partner_id, product_id, code) VALUES (?, ?, ?, 'ANNA10')`, NewID(), p1, prod)
	mustExec(`INSERT INTO partner_rates (partner_id, product_id, kind, value_bp, recurring) VALUES (?, ?, 'percent', 2500, 1)`, p1, prod)
	click := NewClickID()
	mustExec(`INSERT INTO clicks (id, partner_id, product_id, visitor_id, ts) VALUES (?, ?, ?, 'v1', ?)`, click, p1, prod, ts)
	ref := NewID()
	mustExec(`INSERT INTO referrals (id, partner_id, product_id, stripe_account, stripe_customer, source, click_id, bound_at)
		VALUES (?, ?, ?, 'acme', 'cus_1', 'link', ?, ?)`, ref, p1, prod, click, ts)
	mustExec(`INSERT INTO attribution_misses (id, product_id, invoice_id, reason, amount, currency, created_at)
		VALUES (?, ?, 'in_miss', 'unknown_ref', 500, 'eur', ?)`, NewID(), prod, ts)
	mustExec(`INSERT INTO processed_events (account, event_id, type, processed_at) VALUES ('acme', 'evt_1', 'invoice.paid', ?)`, ts)
	// Two matured commission entries for p1 and one for p2.
	for _, e := range []struct {
		partner string
		amount  int64
	}{{p1, 3000}, {p1, 2000}, {p2, 1500}} {
		mustExec(`INSERT INTO ledger_entries (id, partner_id, product_id, issuer_id, kind, amount, currency, invoice_id,
			earned_at, hold_until, created_at) VALUES (?, ?, ?, ?, 'commission', ?, 'eur', ?, ?, '2026-11-25T00:00:00Z', ?)`,
			NewID(), e.partner, prod, iss, e.amount, NewID(), ts, ts)
	}

	before := counts(t, db)
	beforeSums := maturedSums(t, db, `SELECT partner_id, issuer_id, currency, SUM(amount) FROM ledger_entries
		WHERE payout_id IS NULL AND blocked = 0 AND hold_until <= '2026-12-01T00:00:00Z'
		GROUP BY partner_id, issuer_id, currency`)

	apply006(t, db)

	after := counts(t, db)
	for _, tbl := range migratedTables {
		if before[tbl] != after[tbl] {
			t.Errorf("table %s: %d rows before, %d after", tbl, before[tbl], after[tbl])
		}
	}

	// Every product and partner now belongs to program 'solytics'.
	var solytics string
	if err := db.QueryRow(`SELECT id FROM programs WHERE slug = 'solytics'`).Scan(&solytics); err != nil {
		t.Fatalf("solytics program: %v", err)
	}
	if solytics != SeedProgramID {
		t.Fatalf("solytics id = %s, want %s", solytics, SeedProgramID)
	}
	for _, tbl := range []string{"products", "partners"} {
		var off int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tbl + ` WHERE program_id <> '` + SeedProgramID + `'`).Scan(&off); err != nil {
			t.Fatal(err)
		}
		if off != 0 {
			t.Errorf("%s: %d rows not on program solytics", tbl, off)
		}
	}

	// The matured balance a payout run totals is unchanged; the per-program query matches.
	afterSums := maturedSums(t, db, `SELECT le.partner_id, le.issuer_id, le.currency, SUM(le.amount)
		FROM ledger_entries le JOIN partners pt ON pt.id = le.partner_id
		WHERE pt.program_id = '`+SeedProgramID+`' AND le.payout_id IS NULL AND le.blocked = 0
		AND le.hold_until <= '2026-12-01T00:00:00Z' GROUP BY le.partner_id, le.issuer_id, le.currency`)
	if len(afterSums) != len(beforeSums) {
		t.Fatalf("matured groups: %d before, %d after", len(beforeSums), len(afterSums))
	}
	for k, v := range beforeSums {
		if afterSums[k] != v {
			t.Errorf("matured %s: %d before, %d after", k, v, afterSums[k])
		}
	}

	// The partner ref and sub survived the rebuild.
	var sub, refCol string
	if err := db.QueryRow(`SELECT sub, ref FROM partners WHERE id = ?`, p1).Scan(&sub, &refCol); err != nil {
		t.Fatal(err)
	}
	if sub != "s1" || refCol != "anna" {
		t.Fatalf("partner after rebuild: sub=%q ref=%q", sub, refCol)
	}
}
