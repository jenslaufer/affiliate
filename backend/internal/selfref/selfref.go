// Package selfref detects a partner who refers themselves.
package selfref

import "strings"

// NormalizeEmail lowercases and trims s. Gmail addresses (gmail.com, googlemail.com) also
// lose dots and a +tag in the local part and map to gmail.com; other domains keep both,
// because there they can address different mailboxes.
func NormalizeEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	local, domain, ok := strings.Cut(s, "@")
	if !ok {
		return s
	}
	if domain == "googlemail.com" {
		domain = "gmail.com"
	}
	if domain == "gmail.com" {
		local, _, _ = strings.Cut(local, "+")
		local = strings.ReplaceAll(local, ".", "")
	}
	return local + "@" + domain
}

// Match reports whether the customer is the partner: same normalized email, or the card
// fingerprint of the payment is among the partner's. An empty email or fingerprint
// (SEPA has no card) never matches.
func Match(partnerEmail, customerEmail string, partnerFingerprints []string, cardFingerprint string) bool {
	if p := NormalizeEmail(partnerEmail); p != "" && p == NormalizeEmail(customerEmail) {
		return true
	}
	if cardFingerprint == "" {
		return false
	}
	for _, fp := range partnerFingerprints {
		if fp == cardFingerprint {
			return true
		}
	}
	return false
}
