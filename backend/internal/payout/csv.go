package payout

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

var csvHeader = []string{"credit_note_number", "partner_ref", "account_holder", "iban", "bic", "amount", "currency", "reference"}

// CSV writes one row per payout for the manual bank transfer: the gross amount in decimal
// notation, and "Gutschrift <number>" as the transfer reference. Quoting follows RFC 4180.
func CSV(w io.Writer, payouts []Payout) error {
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	if err := cw.Write(csvHeader); err != nil {
		return err
	}
	for _, p := range payouts {
		if err := cw.Write([]string{p.CreditNoteNumber, p.Bank.PartnerRef, p.Bank.AccountHolder, p.Bank.IBAN, p.Bank.BIC,
			FormatAmount(p.Gross, p.Currency), p.Currency, "Gutschrift " + p.CreditNoteNumber}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// Currencies whose minor unit is not 1/100, as Stripe counts them.
var minorDigits = map[string]int{
	"bif": 0, "clp": 0, "djf": 0, "gnf": 0, "jpy": 0, "kmf": 0, "krw": 0, "mga": 0, "pyg": 0, "rwf": 0, "ugx": 0,
	"vnd": 0, "vuv": 0, "xaf": 0, "xof": 0, "xpf": 0,
	"bhd": 3, "jod": 3, "kwd": 3, "omr": 3, "tnd": 3,
}

// FormatAmount renders minor units as a decimal with a dot, e.g. 16590 eur → "165.90". Integer math only.
func FormatAmount(amount int64, currency string) string {
	digits, ok := minorDigits[currency]
	if !ok {
		digits = 2
	}
	if digits == 0 {
		return strconv.FormatInt(amount, 10)
	}
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	unit := int64(1)
	for range digits {
		unit *= 10
	}
	return fmt.Sprintf("%s%d.%0*d", sign, amount/unit, digits, amount%unit)
}
