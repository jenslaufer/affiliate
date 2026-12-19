package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadStripeAccounts(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"TERMS_VERSION":                  "2026-11",
		"STRIPE_ACCOUNTS":                "solytics,acme",
		"STRIPE_SOLYTICS_WEBHOOK_SECRET": "whsec_a",
		"STRIPE_SOLYTICS_API_KEY":        "sk_a",
		"STRIPE_ACME_WEBHOOK_SECRET":     "whsec_b",
		"STRIPE_ACME_API_KEY":            "sk_b",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.StripeAccounts) != 2 || cfg.StripeAccounts["acme"].WebhookSecret != "whsec_b" ||
		cfg.StripeAccounts["solytics"].APIKey != "sk_a" || cfg.StripeAccounts["acme"].Name != "acme" {
		t.Fatalf("accounts: %+v", cfg.StripeAccounts)
	}
	if cfg.ListenAddr != ":8080" || cfg.PayoutMinimum != 5000 {
		t.Fatalf("defaults: %+v", cfg)
	}
}

func TestLoadMissingSecretNamesVariableOnly(t *testing.T) {
	_, err := Load(env(map[string]string{
		"TERMS_VERSION":                  "2026-11",
		"STRIPE_ACCOUNTS":                "solytics",
		"STRIPE_SOLYTICS_WEBHOOK_SECRET": "whsec_topsecret",
	}))
	if err == nil || !strings.Contains(err.Error(), "STRIPE_SOLYTICS_API_KEY") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "whsec_topsecret") {
		t.Fatal("error leaks a secret value")
	}
}

func TestLoadPayoutMinimumInvalid(t *testing.T) {
	if _, err := Load(env(map[string]string{"TERMS_VERSION": "2026-11", "PAYOUT_MINIMUM": "abc"})); err == nil {
		t.Fatal("want error")
	}
}

func TestLoadRequiresTermsVersion(t *testing.T) {
	_, err := Load(env(map[string]string{}))
	if err == nil || !strings.Contains(err.Error(), "TERMS_VERSION") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadTrustedProxies(t *testing.T) {
	base := map[string]string{"TERMS_VERSION": "2026-11"}
	cfg, err := Load(env(base))
	if err != nil || len(cfg.TrustedProxies) != 0 {
		t.Fatalf("default: %v %v", cfg.TrustedProxies, err)
	}
	base["TRUSTED_PROXIES"] = "10.0.0.0/8, 172.18.0.0/16"
	cfg, err = Load(env(base))
	if err != nil || len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[1].String() != "172.18.0.0/16" {
		t.Fatalf("parsed: %v %v", cfg.TrustedProxies, err)
	}
	base["TRUSTED_PROXIES"] = "nonsense"
	if _, err := Load(env(base)); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
		t.Fatalf("err = %v", err)
	}
}

func TestServeRequiresOIDCAudience(t *testing.T) {
	full := map[string]string{"TERMS_VERSION": "2026-11", "DATABASE_PATH": "/data/a.db",
		"OIDC_ISSUER": "https://auth.test", "OIDC_JWKS_URI": "https://auth.test/jwks", "OIDC_AUDIENCE": "affiliate"}
	cfg, err := Load(env(full))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckServe(); err != nil {
		t.Fatalf("complete config: %v", err)
	}
	for _, k := range []string{"DATABASE_PATH", "OIDC_ISSUER", "OIDC_JWKS_URI", "OIDC_AUDIENCE"} {
		m := map[string]string{}
		for kk, v := range full {
			if kk != k {
				m[kk] = v
			}
		}
		cfg, err := Load(env(m))
		if err != nil {
			t.Fatal(err)
		}
		if err := cfg.CheckServe(); err == nil || !strings.Contains(err.Error(), k) {
			t.Fatalf("without %s: err = %v", k, err)
		}
	}
}

func TestWarningsNameEmptyTrustedProxies(t *testing.T) {
	base := map[string]string{"TERMS_VERSION": "2026-11"}
	cfg, _ := Load(env(base))
	if w := cfg.Warnings(); len(w) != 1 || !strings.Contains(w[0], "TRUSTED_PROXIES") {
		t.Fatalf("warnings %v, want one naming TRUSTED_PROXIES", w)
	}
	base["TRUSTED_PROXIES"] = "172.18.0.0/16"
	cfg, _ = Load(env(base))
	if w := cfg.Warnings(); len(w) != 0 {
		t.Fatalf("warnings %v, want none", w)
	}
}

func TestLoadAdminClientIDs(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TERMS_VERSION": "v", "ADMIN_CLIENT_IDS": " a , ,b"}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.AdminClientIDs, "|") != "a|b" {
		t.Fatalf("AdminClientIDs = %q, want [a b]", cfg.AdminClientIDs)
	}
}

func TestLoadAdminProgram(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TERMS_VERSION": "v", "ADMIN_PROGRAM_SLUG": "acme", "ADMIN_PROGRAM_NAME": "Acme Partners"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminProgramSlug != "acme" || cfg.AdminProgramName != "Acme Partners" {
		t.Fatalf("got %q %q", cfg.AdminProgramSlug, cfg.AdminProgramName)
	}
}
