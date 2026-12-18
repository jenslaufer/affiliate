package store_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

const ts = "2026-11-23T10:00:00Z"

var ts0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) error {
	t.Helper()
	_, err := db.Exec(q, args...)
	return err
}

func mustOK(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if err := mustExec(t, db, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func mustUnique(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("want unique constraint error, got %v", err)
	}
}

// seed inserts an issuer, a product, and a partner and returns their ids.
func seed(t *testing.T, db *sql.DB) (issuer, product, partner string) {
	t.Helper()
	issuer, product, partner = store.NewID(), store.NewID(), store.NewID()
	mustOK(t, db, `INSERT INTO issuers (id, legal_name, address_line1, postal_code, city, country, credit_note_prefix, created_at)
		VALUES (?, 'Acme GmbH', 'Main 1', '10115', 'Berlin', 'DE', 'GS-', ?)`, issuer, ts)
	mustOK(t, db, `INSERT INTO products (id, program_id, slug, name, issuer_id, stripe_account, app_key, landing_url, created_at)
		VALUES (?, ?, 'bp', 'Demoapp', ?, 'main', 'bp', 'https://example.com', ?)`, product, store.SeedProgramID, issuer, ts)
	mustOK(t, db, `INSERT INTO partners (id, program_id, sub, email, created_at) VALUES (?, ?, 'sub-1', 'p@example.com', ?)`, partner, store.SeedProgramID, ts)
	return
}

func insertEntry(db *sql.DB, kind, invoice, issuer, product, partner string) error {
	_, err := db.Exec(`INSERT INTO ledger_entries
		(id, partner_id, product_id, issuer_id, kind, amount, currency, invoice_id, earned_at, hold_until, created_at)
		VALUES (?, ?, ?, ?, ?, 100, 'eur', ?, ?, ?, ?)`,
		store.NewID(), partner, product, issuer, kind, invoice, ts, ts, ts)
	return err
}

func TestOpenAppliesMigrationsIdempotently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migration files: %v %v", files, err)
	}
	for i := 0; i < 2; i++ {
		db, err := store.Open(path)
		if err != nil {
			t.Fatalf("open #%d: %v", i, err)
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != len(files) {
			t.Fatalf("schema_migrations rows = %d, want %d", n, len(files))
		}
		db.Close()
	}
}

func TestOpenPragmas(t *testing.T) {
	db := testutil.NewDB(t)
	var fk, bt int
	var jm string
	db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	db.QueryRow(`PRAGMA busy_timeout`).Scan(&bt)
	db.QueryRow(`PRAGMA journal_mode`).Scan(&jm)
	if fk != 1 || bt != 5000 || jm != "wal" {
		t.Fatalf("fk=%d busy_timeout=%d journal_mode=%s", fk, bt, jm)
	}
}

func TestNewIDIsUUIDv7(t *testing.T) {
	id := store.NewID()
	if len(id) != 36 || id[14] != '7' {
		t.Fatalf("not a uuid v7: %s", id)
	}
}

func TestCommissionUniquePerInvoice(t *testing.T) {
	db := testutil.NewDB(t)
	issuer, product, partner := seed(t, db)
	if err := insertEntry(db, "commission", "in_1", issuer, product, partner); err != nil {
		t.Fatal(err)
	}
	mustUnique(t, insertEntry(db, "commission", "in_1", issuer, product, partner))
	if err := insertEntry(db, "reversal", "in_1", issuer, product, partner); err != nil {
		t.Fatalf("reversal with same invoice must succeed: %v", err)
	}
}

func TestReferralUniquePerCustomerProduct(t *testing.T) {
	db := testutil.NewDB(t)
	_, product, partner := seed(t, db)
	ins := func(p any) error {
		return mustExec(t, db, `INSERT INTO referrals (id, partner_id, product_id, stripe_account, stripe_customer, source, bound_at)
			VALUES (?, ?, ?, 'main', 'cus_1', 'link', ?)`, store.NewID(), p, product, ts)
	}
	if err := ins(partner); err != nil {
		t.Fatal(err)
	}
	mustUnique(t, ins(partner))
}

func TestReferralAllowsNullPartner(t *testing.T) {
	db := testutil.NewDB(t)
	_, product, _ := seed(t, db)
	mustOK(t, db, `INSERT INTO referrals (id, partner_id, product_id, stripe_account, stripe_customer, bound_at)
		VALUES (?, NULL, ?, 'main', 'cus_9', ?)`, store.NewID(), product, ts)
}

func TestPayoutUniquePerPeriod(t *testing.T) {
	db := testutil.NewDB(t)
	issuer, _, partner := seed(t, db)
	ins := func(number string) error {
		return mustExec(t, db, `INSERT INTO payouts
			(id, partner_id, issuer_id, currency, period, credit_note_number, net, vat_rate_bp, vat_amount, gross,
			 issuer_snapshot, billing_snapshot, payout_snapshot, entries_count, created_at)
			VALUES (?, ?, ?, 'eur', '2026-11', ?, 1000, 1900, 190, 1190, '{}', '{}', '{}', 1, ?)`,
			store.NewID(), partner, issuer, number, ts)
	}
	if err := ins("GS-1"); err != nil {
		t.Fatal(err)
	}
	mustUnique(t, ins("GS-2"))
}

func TestPartnerRefAndSubUnique(t *testing.T) {
	db := testutil.NewDB(t)
	a := store.SeedProgramID
	b := store.Program{Slug: "b", Name: "B", Hosts: []string{"b.test"}, OIDCIssuer: "https://b.test",
		OIDCJWKSURI: "https://b.test/jwks", OIDCClientID: "b", OIDCAudience: "b", TermsVersion: "v1", Font: "system"}
	if err := store.InsertProgram(t.Context(), db, &b, ts0); err != nil {
		t.Fatal(err)
	}
	ins := func(prog, sub, ref string) error {
		var r any
		if ref != "" {
			r = ref
		}
		_, err := db.Exec(`INSERT INTO partners (id, program_id, sub, email, ref, created_at) VALUES (?, ?, ?, 'x@x.de', ?, ?)`,
			store.NewID(), prog, sub, r, ts)
		return err
	}
	mustOK2(t, ins(a, "s1", "anna"))
	// Same program: a duplicate sub or ref conflicts.
	mustUnique(t, ins(a, "s2", "anna"))
	mustUnique(t, ins(a, "s1", "carla"))
	// Other program: the same sub and ref are allowed (uniqueness is per program).
	mustOK2(t, ins(b.ID, "s1", "anna"))
	// ref is nullable: many partners without ref are fine, even in one program.
	mustOK2(t, ins(a, "s3", ""))
	mustOK2(t, ins(a, "s4", ""))
}

func mustOK2(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestClicksStoreNoIPOrUserAgent(t *testing.T) {
	db := testutil.NewDB(t)
	rows, err := db.Query(`SELECT name FROM pragma_table_info('clicks')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		rows.Scan(&c)
		cols = append(cols, c)
		l := strings.ToLower(c)
		if strings.Contains(l, "ip") || strings.Contains(l, "agent") || l == "ua" {
			t.Errorf("clicks must not store %q", c)
		}
	}
	want := "id partner_id product_id visitor_id path referrer ts"
	if got := strings.Join(cols, " "); got != want {
		t.Errorf("clicks columns = %q, want %q", got, want)
	}
}

func TestProcessedEventsPrimaryKey(t *testing.T) {
	db := testutil.NewDB(t)
	ins := `INSERT INTO processed_events (account, event_id, type, processed_at) VALUES ('main', 'evt_1', 'invoice.paid', ?)`
	mustOK(t, db, ins, ts)
	mustUnique(t, mustExec(t, db, ins, ts))
}

func TestAttributionMissUniquePerInvoice(t *testing.T) {
	db := testutil.NewDB(t)
	_, product, _ := seed(t, db)
	ins := func() error {
		return mustExec(t, db, `INSERT INTO attribution_misses (id, product_id, invoice_id, reason, amount, currency, created_at)
			VALUES (?, ?, 'in_1', 'unknown_ref', 100, 'eur', ?)`, store.NewID(), product, ts)
	}
	if err := ins(); err != nil {
		t.Fatal(err)
	}
	mustUnique(t, ins())
}

func TestForeignKeysEnforced(t *testing.T) {
	db := testutil.NewDB(t)
	err := mustExec(t, db, `INSERT INTO partner_codes (id, partner_id, product_id, code) VALUES (?, 'nope', 'nope', 'X')`, store.NewID())
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("want FK error, got %v", err)
	}
}

// A '#' or '?' in the path would cut the file: DSN short and open a different file.
func TestOpenRejectsURLCharsInPath(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a#1.db", "a?x=1.db"} {
		if db, err := store.Open(filepath.Join(dir, name)); err == nil {
			db.Close()
			t.Errorf("%s: opened", name)
		}
	}
}

func TestMigrationAddsBrandingToExistingProducts(t *testing.T) {
	db := testutil.NewDB(t)
	_, product, _ := seed(t, db)
	var pitch string
	var headline, logo, color sql.NullString
	if err := db.QueryRow(`SELECT partner_headline, partner_pitch, logo_url, brand_color FROM products WHERE id = ?`, product).
		Scan(&headline, &pitch, &logo, &color); err != nil {
		t.Fatal(err)
	}
	if headline.Valid || logo.Valid || color.Valid || pitch != "[]" {
		t.Fatalf("defaults: %v %q %v %v", headline, pitch, logo, color)
	}
}
