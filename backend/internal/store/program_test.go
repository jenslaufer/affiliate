package store_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/testutil"
)

func seedProgram(t *testing.T, db store.Q) store.Program {
	t.Helper()
	p, err := store.ProgramByID(t.Context(), db, store.SeedProgramID)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func wantSeed(t *testing.T, p store.Program, slug, name, hosts string) {
	t.Helper()
	if p.Slug != slug || p.Name != name || strings.Join(p.Hosts, "|") != hosts {
		t.Fatalf("program = %q %q %q, want %q %q %q", p.Slug, p.Name, strings.Join(p.Hosts, "|"), slug, name, hosts)
	}
}

func TestConfigureAdminProgramNoEnvNoChange(t *testing.T) {
	db := testutil.NewDB(t)
	if err := store.ConfigureAdminProgram(t.Context(), db, "", "", ""); err != nil {
		t.Fatal(err)
	}
	wantSeed(t, seedProgram(t, db), "solytics", "Solytics", "affiliate.solytics.de")
}

func TestConfigureAdminProgramRenamesPristine(t *testing.T) {
	db := testutil.NewDB(t)
	if err := store.ConfigureAdminProgram(t.Context(), db, "acme", "Acme Partners", "partners.acme.com"); err != nil {
		t.Fatal(err)
	}
	p := seedProgram(t, db)
	wantSeed(t, p, "acme", "Acme Partners", "partners.acme.com")
	if p.ID != store.SeedProgramID {
		t.Fatalf("id = %q", p.ID)
	}
}

func TestConfigureAdminProgramPartialEnv(t *testing.T) {
	db := testutil.NewDB(t)
	if err := store.ConfigureAdminProgram(t.Context(), db, "", "", "partners.acme.com"); err != nil {
		t.Fatal(err)
	}
	wantSeed(t, seedProgram(t, db), "solytics", "Solytics", "partners.acme.com")
}

func TestConfigureAdminProgramSkipsEditedProgram(t *testing.T) {
	db := testutil.NewDB(t)
	p := seedProgram(t, db)
	p.Hosts = []string{"x.test"}
	if err := store.UpdateProgram(t.Context(), db, p); err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigureAdminProgram(t.Context(), db, "acme", "Acme", "partners.acme.com"); err != nil {
		t.Fatal(err)
	}
	wantSeed(t, seedProgram(t, db), "solytics", "Solytics", "x.test")
}

func TestConfigureAdminProgramLiveValues(t *testing.T) {
	db := testutil.NewDB(t)
	if err := store.ConfigureAdminProgram(t.Context(), db, "", "", "affiliate.solytics.de"); err != nil {
		t.Fatal(err)
	}
	wantSeed(t, seedProgram(t, db), "solytics", "Solytics", "affiliate.solytics.de")
}

func TestConfigureAdminProgramSlugConflict(t *testing.T) {
	db := testutil.NewDB(t)
	other := store.Program{Slug: "acme", Name: "Other", Hosts: []string{"o.test"}, Font: "system"}
	if err := store.InsertProgram(t.Context(), db, &other, time.Now()); err != nil {
		t.Fatal(err)
	}
	err := store.ConfigureAdminProgram(t.Context(), db, "acme", "", "")
	if err == nil || !strings.Contains(err.Error(), "acme") {
		t.Fatalf("err = %v, want error naming slug", err)
	}
}

func TestConfigureAdminProgramHostConflict(t *testing.T) {
	db := testutil.NewDB(t)
	other := store.Program{Slug: "acme", Name: "Other", Hosts: []string{"o.test"}, Font: "system"}
	if err := store.InsertProgram(t.Context(), db, &other, time.Now()); err != nil {
		t.Fatal(err)
	}
	err := store.ConfigureAdminProgram(t.Context(), db, "", "", "O.test")
	if err == nil || !strings.Contains(err.Error(), "o.test") {
		t.Fatalf("err = %v, want error naming host", err)
	}
	wantSeed(t, seedProgram(t, db), "solytics", "Solytics", "affiliate.solytics.de")
}

func TestConfigureAdminProgramLogsIgnoredEnv(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	db := testutil.NewDB(t)
	p := seedProgram(t, db)
	p.Hosts = []string{"x.test"}
	if err := store.UpdateProgram(t.Context(), db, p); err != nil {
		t.Fatal(err)
	}
	if err := store.ConfigureAdminProgram(t.Context(), db, "acme", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); strings.Count(got, "ignored") != 1 || !strings.Contains(got, "level=INFO") || !strings.Contains(got, "fields=slug") || strings.Contains(got, "acme") {
		t.Fatalf("log = %q, want one INFO line", got)
	}
	buf.Reset()
	if err := store.ConfigureAdminProgram(t.Context(), db, "", "", "x.test"); err != nil || buf.Len() != 0 {
		t.Fatalf("matching env: err=%v log=%q, want silence", err, buf.String())
	}
}

func TestAdminHostFromBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://Aff.Example.com:8443/x/": "aff.example.com",
		"http://localhost:8080":           "localhost",
		"https://a.test":                  "a.test",
		"":                                "",
		"not a url":                       "",
	} {
		if got := store.AdminHost(in); got != want {
			t.Errorf("AdminHost(%q) = %q, want %q", in, got, want)
		}
	}
}
