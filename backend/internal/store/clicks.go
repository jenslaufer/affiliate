package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"strings"
	"time"
)

// Click is a recorded visit on a partner link. It holds no IP and no user agent.
type Click struct {
	ID, PartnerID, ProductID string
	TS                       time.Time
}

var clickEnc = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewClickID returns a random 12-character base32 lowercase click ID.
func NewClickID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToLower(clickEnc.EncodeToString(b))[:12]
}

// ClickByID returns the click with id, or ErrNotFound.
func ClickByID(ctx context.Context, q Q, id string) (Click, error) {
	var c Click
	var ts string
	err := q.QueryRowContext(ctx, `SELECT id, partner_id, product_id, ts FROM clicks WHERE id = ?`, id).
		Scan(&c.ID, &c.PartnerID, &c.ProductID, &ts)
	if err != nil {
		return Click{}, notFound(err)
	}
	c.TS, err = ParseTime(ts)
	return c, err
}

// RecentClickID returns the newest click of the visitor on the partner and product at or after since,
// or "" when there is none.
func RecentClickID(ctx context.Context, q Q, visitorID, partnerID, productID string, since time.Time) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM clicks WHERE visitor_id = ? AND partner_id = ? AND product_id = ? AND ts >= ?
		ORDER BY ts DESC, id LIMIT 1`, visitorID, partnerID, productID, FormatTime(since)).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

// InsertClick stores a click under a new ID and returns it. path and referrer may be empty.
func InsertClick(ctx context.Context, q Q, partnerID, productID, visitorID, path, referrer string, now time.Time) (string, error) {
	id := NewClickID()
	_, err := q.ExecContext(ctx, `INSERT INTO clicks (id, partner_id, product_id, visitor_id, path, referrer, ts) VALUES (?,?,?,?,?,?,?)`,
		id, partnerID, productID, visitorID, nullIfEmpty(path), nullIfEmpty(referrer), FormatTime(now))
	return id, err
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// RecordClick returns the id of the visitor's click on the partner and product within the dedup
// window ending at now, or stores a new one. Lookup and insert share one transaction, so
// concurrent identical clicks yield one row.
func RecordClick(ctx context.Context, db *sql.DB, partnerID, productID, visitorID, path, referrer string, now time.Time, window time.Duration) (string, error) {
	var id string
	err := InTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		if id, err = RecentClickID(ctx, tx, visitorID, partnerID, productID, now.Add(-window)); err != nil || id != "" {
			return err
		}
		id, err = InsertClick(ctx, tx, partnerID, productID, visitorID, path, referrer, now)
		return err
	})
	return id, err
}

// ClickRetention is how long click records keep their data; the product privacy pages promise it.
const ClickRetention = 13 // months

// PruneClicks removes the data of clicks older than before. A click a referral points to keeps its
// row (partner, product, time) as proof of the attribution, but loses visitor id, path and referrer.
// It returns the number of deleted and of anonymized clicks.
func PruneClicks(ctx context.Context, db *sql.DB, before time.Time) (deleted, anonymized int64, err error) {
	cutoff := FormatTime(before)
	err = InTx(ctx, db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM clicks WHERE ts < ?
			AND id NOT IN (SELECT click_id FROM referrals WHERE click_id IS NOT NULL)`, cutoff)
		if err != nil {
			return err
		}
		if deleted, err = res.RowsAffected(); err != nil {
			return err
		}
		res, err = tx.ExecContext(ctx, `UPDATE clicks SET visitor_id = '', path = NULL, referrer = NULL
			WHERE ts < ? AND (visitor_id <> '' OR path IS NOT NULL OR referrer IS NOT NULL)`, cutoff)
		if err != nil {
			return err
		}
		anonymized, err = res.RowsAffected()
		return err
	})
	return deleted, anonymized, err
}
