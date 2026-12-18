package store

import "context"

// PartnerCode is a Stripe promotion code of a partner for one product.
// Account is the Stripe account of the product.
type PartnerCode struct {
	ID, PartnerID, ProductID, Code, PromotionCodeID, Account string
	Active                                                   bool
}

// PartnerCodes returns the codes of a partner, oldest first.
func PartnerCodes(ctx context.Context, q Q, partnerID string) ([]PartnerCode, error) {
	rows, err := q.QueryContext(ctx, `SELECT c.id, c.partner_id, c.product_id, c.code,
		COALESCE(c.stripe_promotion_code_id, ''), p.stripe_account, c.active
		FROM partner_codes c JOIN products p ON p.id = c.product_id
		WHERE c.partner_id = ? ORDER BY c.id`, partnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PartnerCode
	for rows.Next() {
		var c PartnerCode
		if err := rows.Scan(&c.ID, &c.PartnerID, &c.ProductID, &c.Code, &c.PromotionCodeID, &c.Account, &c.Active); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CodeExists reports whether the product has the code.
func CodeExists(ctx context.Context, q Q, productID, code string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM partner_codes WHERE product_id = ? AND code = ?`, productID, code).Scan(&n)
	return n > 0, err
}

// InsertPartnerCode stores c, active, under a new ID, which it sets on c.
// IsUnique(err) means the product already has the code.
func InsertPartnerCode(ctx context.Context, q Q, c *PartnerCode) error {
	c.ID, c.Active = NewID(), true
	_, err := q.ExecContext(ctx, `INSERT INTO partner_codes (id, partner_id, product_id, code, stripe_promotion_code_id, active)
		VALUES (?,?,?,?,?,1)`, c.ID, c.PartnerID, c.ProductID, c.Code, c.PromotionCodeID)
	return err
}

// SetPartnerCodesActive sets the active flag of every code of a partner.
func SetPartnerCodesActive(ctx context.Context, q Q, partnerID string, active bool) error {
	_, err := q.ExecContext(ctx, `UPDATE partner_codes SET active = ? WHERE partner_id = ?`, active, partnerID)
	return err
}

// PartnerCodeByPromoID returns the code of a product with the Stripe promotion code ID, or ErrNotFound.
func PartnerCodeByPromoID(ctx context.Context, q Q, productID, promoID string) (PartnerCode, error) {
	var c PartnerCode
	err := q.QueryRowContext(ctx, `SELECT c.id, c.partner_id, c.product_id, c.code, c.stripe_promotion_code_id,
		p.stripe_account, c.active FROM partner_codes c JOIN products p ON p.id = c.product_id
		WHERE c.product_id = ? AND c.stripe_promotion_code_id = ?`, productID, promoID).
		Scan(&c.ID, &c.PartnerID, &c.ProductID, &c.Code, &c.PromotionCodeID, &c.Account, &c.Active)
	return c, notFound(err)
}
