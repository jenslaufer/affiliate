// Package config reads the service configuration from environment variables.
package config

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// StripeAccount holds the credentials of one Stripe account. They come from env only.
type StripeAccount struct{ Name, WebhookSecret, APIKey string }

// Config is the service configuration.
type Config struct {
	ListenAddr, DatabasePath, PublicBaseURL             string
	OIDCIssuer, OIDCJWKSURI, OIDCAudience, OIDCClientID string
	TermsVersion                                        string
	PayoutMinimum                                       int64
	StripeAccounts                                      map[string]StripeAccount
	// TrustedProxies are the CIDRs whose X-Forwarded-For header is believed (TRUSTED_PROXIES).
	TrustedProxies []netip.Prefix
	// AdminClientIDs are Launch Kit service clients of the admin tenant whose client_credentials
	// tokens act as admins (ADMIN_CLIENT_IDS, comma-separated). Empty: users only.
	AdminClientIDs []string
	// AdminProgramSlug and AdminProgramName rename the default admin program on a fresh database
	// (ADMIN_PROGRAM_SLUG, ADMIN_PROGRAM_NAME). Empty: keep the migration's values.
	AdminProgramSlug, AdminProgramName string
}

// Load reads the configuration through getenv. Errors name variables, never values.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		ListenAddr:    or(getenv("LISTEN_ADDR"), ":8080"),
		DatabasePath:  getenv("DATABASE_PATH"),
		PublicBaseURL: getenv("PUBLIC_BASE_URL"),
		OIDCIssuer:    getenv("OIDC_ISSUER"),
		OIDCJWKSURI:   getenv("OIDC_JWKS_URI"),
		OIDCAudience:  getenv("OIDC_AUDIENCE"),
		OIDCClientID:  getenv("OIDC_CLIENT_ID"),
		TermsVersion:  getenv("TERMS_VERSION"),

		AdminProgramSlug: getenv("ADMIN_PROGRAM_SLUG"),
		AdminProgramName: getenv("ADMIN_PROGRAM_NAME"),
		PayoutMinimum:    5000,
		StripeAccounts:   map[string]StripeAccount{},
	}
	for _, id := range strings.Split(getenv("ADMIN_CLIENT_IDS"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			c.AdminClientIDs = append(c.AdminClientIDs, id)
		}
	}
	if c.TermsVersion == "" {
		return Config{}, fmt.Errorf("missing env TERMS_VERSION")
	}
	if v := getenv("PAYOUT_MINIMUM"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("PAYOUT_MINIMUM must be a non-negative integer")
		}
		c.PayoutMinimum = n
	}
	for _, cidr := range strings.Split(getenv("TRUSTED_PROXIES"), ",") {
		if cidr = strings.TrimSpace(cidr); cidr == "" {
			continue
		}
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			return Config{}, fmt.Errorf("TRUSTED_PROXIES must be comma-separated CIDRs")
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	for _, name := range strings.Split(getenv("STRIPE_ACCOUNTS"), ",") {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		prefix := "STRIPE_" + strings.ToUpper(name) + "_"
		acc := StripeAccount{Name: name, WebhookSecret: getenv(prefix + "WEBHOOK_SECRET"), APIKey: getenv(prefix + "API_KEY")}
		for _, f := range [][2]string{{"WEBHOOK_SECRET", acc.WebhookSecret}, {"API_KEY", acc.APIKey}} {
			if f[1] == "" {
				return Config{}, fmt.Errorf("missing env %s%s", prefix, f[0])
			}
		}
		c.StripeAccounts[name] = acc
	}
	return c, nil
}

// CheckServe reports the env variables serve needs but are empty. OIDC_AUDIENCE is
// required: without it, tokens the issuer minted for any other client would pass.
func (c Config) CheckServe() error {
	var missing []string
	for _, f := range [][2]string{{"DATABASE_PATH", c.DatabasePath}, {"OIDC_ISSUER", c.OIDCIssuer},
		{"OIDC_JWKS_URI", c.OIDCJWKSURI}, {"OIDC_AUDIENCE", c.OIDCAudience}} {
		if f[1] == "" {
			missing = append(missing, f[0])
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("serve needs env %s", strings.Join(missing, ", "))
	}
	return nil
}

// Warnings lists settings that serve accepts but that likely misbehave in production.
func (c Config) Warnings() []string {
	if len(c.TrustedProxies) == 0 {
		return []string{"TRUSTED_PROXIES is empty: X-Forwarded-For is ignored, so behind a reverse proxy " +
			"all clicks share the proxy's IP and one 60/min rate limit. Set it to the proxy's network CIDR."}
	}
	return nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
