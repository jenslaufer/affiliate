// Package program resolves the request host to a program (the tenant) and verifies tokens
// against that program's Launch Kit client. It holds a registry of programs with one JWKS
// verifier each, rebuilt from the database whenever a program is created or changed.
package program

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"sync"

	"github.com/jenslaufer/affiliate/backend/internal/auth"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

type ctxKey struct{}

// From returns the program resolved by Middleware for the request host, if any.
func From(ctx context.Context) (store.Program, bool) {
	p, ok := ctx.Value(ctxKey{}).(store.Program)
	return p, ok
}

// With returns ctx carrying p (used in tests and by Middleware).
func With(ctx context.Context, p store.Program) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// VerifierFactory builds a token verifier for a program's OIDC settings. machineAdmins is set
// only for the admin program. The default uses the real JWKS verifier; tests inject a fake so
// they never reach Launch Kit.
type VerifierFactory func(ctx context.Context, issuer, jwksURI, audience string, machineAdmins []string) (auth.TokenVerifier, error)

func defaultFactory(ctx context.Context, issuer, jwksURI, audience string, machineAdmins []string) (auth.TokenVerifier, error) {
	return auth.NewVerifier(ctx, issuer, jwksURI, audience, machineAdmins...)
}

type entry struct {
	prog     store.Program
	verifier auth.TokenVerifier // nil when the program's OIDC settings are incomplete
	key      string             // issuer|jwks|audience, to reuse a verifier across reloads
}

// Registry maps hosts to programs and their verifiers. Safe for concurrent use.
type Registry struct {
	ctx           context.Context
	factory       VerifierFactory
	machineAdmins []string // service clients admitted as admins by the admin program's verifier
	mu            sync.RWMutex
	byHost        map[string]*entry
	byID          map[string]*entry
}

// New returns an empty registry. ctx bounds the lifetime of the JWKS refreshers it starts.
// machineAdmins (env ADMIN_CLIENT_IDS) are Launch Kit service clients of the admin program's
// tenant whose client_credentials tokens count as admins.
func New(ctx context.Context, factory VerifierFactory, machineAdmins ...string) *Registry {
	if factory == nil {
		factory = defaultFactory
	}
	return &Registry{ctx: ctx, factory: factory, machineAdmins: machineAdmins, byHost: map[string]*entry{}, byID: map[string]*entry{}}
}

// Load (re)builds the registry from the programs in db. A verifier whose OIDC key is unchanged
// is reused, so a reload does not spawn a second JWKS refresher for the same client.
func (r *Registry) Load(db *sql.DB) error {
	progs, err := store.Programs(r.ctx, db)
	if err != nil {
		return err
	}
	r.mu.RLock()
	old := r.byID
	r.mu.RUnlock()

	byHost := map[string]*entry{}
	byID := map[string]*entry{}
	for _, p := range progs {
		key := p.OIDCIssuer + "|" + p.OIDCJWKSURI + "|" + p.OIDCAudience
		e := &entry{prog: p, key: key}
		if prev := old[p.ID]; prev != nil && prev.key == key && prev.verifier != nil {
			e.verifier = prev.verifier
		} else if p.OIDCIssuer != "" && p.OIDCJWKSURI != "" && p.OIDCAudience != "" {
			var admins []string
			if p.ID == store.SeedProgramID {
				admins = r.machineAdmins
			}
			v, err := r.factory(r.ctx, p.OIDCIssuer, p.OIDCJWKSURI, p.OIDCAudience, admins)
			if err != nil {
				return err
			}
			e.verifier = v
		}
		byID[p.ID] = e
		for _, h := range p.Hosts {
			byHost[strings.ToLower(h)] = e
		}
	}
	r.mu.Lock()
	r.byHost, r.byID = byHost, byID
	r.mu.Unlock()
	return nil
}

// lookup returns the host's program and the admin program (the seed program, tenant
// 'affiliate'), whose verifier alone may grant the admin role.
func (r *Registry) lookup(host string) (e, adminProg *entry, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok = r.byHost[hostname(host)]
	return e, r.byID[store.SeedProgramID], ok
}

// hostname lowercases a Host header and drops any port.
func hostname(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.Contains(host[i:], "]") {
		host = host[:i]
	}
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}

// requiresProgram reports whether path is served per program. Webhooks (resolved by Stripe
// account) and the spec document do not need a host program; neither do /healthz, /s.js and
// /llms.txt, which are not under /v1/.
func requiresProgram(path string) bool {
	return strings.HasPrefix(path, "/v1/") && !strings.HasPrefix(path, "/v1/webhooks/") && path != "/v1/openapi.yaml"
}

func requiresToken(path string) bool {
	return hasPrefix(path, "/v1/me") || hasPrefix(path, "/v1/admin")
}

func hasPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

// Middleware resolves the request host to a program and verifies the bearer token: partner
// routes against the host program's verifier, admin routes against the admin program's verifier
// on any host. An unknown host on a program route is 404; a token that fails its verifier is 401.
// The admin role counts only in admin-program tokens, so another program's tenant admin is none.
func (r *Registry) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			path := req.URL.Path
			e, adminProg, ok := r.lookup(req.Host)
			if !ok {
				if requiresProgram(path) {
					auth.WriteProblem(w, http.StatusNotFound, "not_found")
					return
				}
				next.ServeHTTP(w, req)
				return
			}
			ctx := With(req.Context(), e.prog)
			if !requiresToken(path) {
				next.ServeHTTP(w, req.WithContext(ctx))
				return
			}
			admin := hasPrefix(path, "/v1/admin")
			verifier := e.verifier
			if admin {
				verifier = nil
				if adminProg != nil {
					verifier = adminProg.verifier
				}
			}
			token, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" || verifier == nil {
				auth.WriteProblem(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			p, err := verifier.Verify(token)
			if err != nil {
				auth.WriteProblem(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if !admin && e != adminProg {
				p.Role = "" // another program's tenant cannot grant admin
			}
			// Admin needs role admin; partner self-service needs a person (email claim).
			if admin && !p.IsAdmin() || !admin && p.Email == "" {
				auth.WriteProblem(w, http.StatusForbidden, "forbidden")
				return
			}
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(ctx, p)))
		})
	}
}
