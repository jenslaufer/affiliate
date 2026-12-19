// Command affiliate runs the affiliate service: serve, migrate, healthcheck, reconcile, seed.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/jenslaufer/affiliate/backend/internal/config"
	"github.com/jenslaufer/affiliate/backend/internal/httpapi"
	"github.com/jenslaufer/affiliate/backend/internal/program"
	"github.com/jenslaufer/affiliate/backend/internal/store"
	"github.com/jenslaufer/affiliate/backend/internal/stripex"
	"github.com/jenslaufer/affiliate/backend/internal/webhook"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: affiliate serve|migrate|healthcheck|reconcile|seed")
		os.Exit(2)
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		fatal(err)
	}
	switch os.Args[1] {
	case "serve":
		err = serve(cfg)
	case "migrate":
		err = migrate(cfg)
	case "healthcheck":
		err = healthcheck(cfg)
	case "reconcile":
		err = reconcile(cfg, os.Args[2:])
	case "seed":
		err = seed(cfg, os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func migrate(cfg config.Config) error {
	if cfg.DatabasePath == "" {
		return errors.New("missing env DATABASE_PATH")
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return err
	}
	return db.Close()
}

func serve(cfg config.Config) error {
	if err := cfg.CheckServe(); err != nil {
		return err
	}
	for _, w := range cfg.Warnings() {
		slog.Warn(w)
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// Seed the legacy single-tenant env into the admin program created by migration 006.
	if err := store.ConfigureLegacyProgram(ctx, db, cfg.OIDCIssuer, cfg.OIDCJWKSURI, cfg.OIDCClientID,
		cfg.OIDCAudience, cfg.TermsVersion); err != nil {
		return fmt.Errorf("configure admin program OIDC: %w", err)
	}
	if err := store.ConfigureAdminProgram(ctx, db, cfg.AdminProgramSlug, cfg.AdminProgramName,
		store.AdminHost(cfg.PublicBaseURL)); err != nil {
		return fmt.Errorf("configure admin program: %w", err)
	}
	reg := program.New(ctx, nil, cfg.AdminClientIDs...)
	if err := reg.Load(db); err != nil {
		return fmt.Errorf("load programs: %w", err)
	}
	deps := httpapi.Deps{DB: db, Now: time.Now, StripeAccounts: cfg.StripeAccounts,
		TermsVersion: cfg.TermsVersion, Stripe: stripex.New(cfg.StripeAccounts), TrustedProxies: cfg.TrustedProxies,
		PayoutMinimum: cfg.PayoutMinimum, Programs: reg}
	api := httpapi.Handler(httpapi.New(deps), httpapi.HandRoutes(deps))
	srv := &http.Server{
		Addr:         cfg.ListenAddr,
		Handler:      reg.Middleware()(api),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	go pruneClicksDaily(ctx, db)
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", cfg.ListenAddr)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

// pruneClicksDaily enforces the click retention at start and then once a day until ctx ends.
func pruneClicksDaily(ctx context.Context, db *sql.DB) {
	for {
		deleted, anonymized, err := store.PruneClicks(ctx, db, time.Now().AddDate(0, -store.ClickRetention, 0))
		if err != nil && ctx.Err() == nil {
			slog.Error("prune clicks", "err", err)
		} else if deleted+anonymized > 0 {
			slog.Info("pruned clicks", "deleted", deleted, "anonymized", anonymized)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

// healthcheck probes GET /healthz on the listen address; used by the container HEALTHCHECK.
func healthcheck(cfg config.Config) error {
	host, port, err := net.SplitHostPort(cfg.ListenAddr)
	if err != nil {
		return err
	}
	if host == "" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: status %d", resp.StatusCode)
	}
	return nil
}

// reconcile replays one account's Stripe events since --from through the webhook processor.
func reconcile(cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("reconcile", flag.ContinueOnError)
	account := fs.String("account", "", "Stripe account name")
	from := fs.String("from", "", "first day to replay, YYYY-MM-DD (UTC)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	since, err := time.Parse(time.DateOnly, *from)
	if err != nil {
		return fmt.Errorf("--from must be YYYY-MM-DD: %w", err)
	}
	if _, ok := cfg.StripeAccounts[*account]; !ok {
		names := make([]string, 0, len(cfg.StripeAccounts))
		for n := range cfg.StripeAccounts {
			names = append(names, n)
		}
		sort.Strings(names)
		return fmt.Errorf("unknown --account %q; known accounts: %s", *account, strings.Join(names, ", "))
	}
	if cfg.DatabasePath == "" {
		return errors.New("missing env DATABASE_PATH")
	}
	db, err := store.Open(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	p := &webhook.Processor{DB: db, Stripe: stripex.New(cfg.StripeAccounts), Now: time.Now}
	res, err := webhook.Reconcile(context.Background(), p, *account, since)
	if err != nil {
		return err
	}
	fmt.Printf("account=%s from=%s seen=%d processed=%d skipped=%d\n", *account, *from, res.Seen, res.Processed, res.Skipped)
	return nil
}
