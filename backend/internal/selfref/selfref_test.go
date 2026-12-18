package selfref

import "testing"

func TestNormalizeEmail(t *testing.T) {
	for in, want := range map[string]string{
		" Max.Muster+aff@GMail.com ": "maxmuster@gmail.com",
		"max.muster@googlemail.com":  "maxmuster@gmail.com",
		"a.b+x@firma.de":             "a.b+x@firma.de",
		"A.B+X@Firma.DE":             "a.b+x@firma.de",
		"":                           "",
		"no-at-sign":                 "no-at-sign",
	} {
		if got := NormalizeEmail(in); got != want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchByEmail(t *testing.T) {
	if !Match("max.m+a@gmail.com", "MaxM@googlemail.com", nil, "") {
		t.Error("normalized emails should match")
	}
	if Match("a@firma.de", "b@firma.de", nil, "") {
		t.Error("different emails must not match")
	}
	if Match("", "", nil, "") {
		t.Error("empty emails must not match")
	}
}

func TestMatchByFingerprint(t *testing.T) {
	if !Match("a@x.de", "b@y.de", []string{"fp1", "fp2"}, "fp2") {
		t.Error("shared fingerprint should match")
	}
	if Match("a@x.de", "b@y.de", []string{"fp1"}, "fp9") {
		t.Error("other fingerprint must not match")
	}
	if Match("a@x.de", "b@y.de", []string{""}, "") {
		t.Error("empty card fingerprint (SEPA) never matches")
	}
}
