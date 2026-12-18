package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/program"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

const (
	clickRatePerMin = 60
	limiterIdle     = 10 * time.Minute
	clickDedupe     = 24 * time.Hour
	maxClickText    = 255
)

var visitorRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// clickMeta carries what the strict handler cannot see: the request's Origin, the client IP and the
// response headers. The IP lives only in memory, for the rate limiter.
type clickMeta struct {
	origin, ip string
	h          http.Header
}

type clickMetaKey struct{}

// withClickMeta puts the click metadata of POST /v1/clicks into the request context.
func withClickMeta(s *Server, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/clicks" && r.Method == http.MethodPost {
			m := &clickMeta{origin: r.Header.Get("Origin"), ip: s.clientIP(r), h: w.Header()}
			r = r.WithContext(context.WithValue(r.Context(), clickMetaKey{}, m))
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP is the last X-Forwarded-For entry when the peer is a trusted proxy, else the peer address.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if peer, err := netip.ParseAddr(host); err == nil {
		peer = peer.Unmap()
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" && slices.ContainsFunc(s.deps.TrustedProxies,
			func(p netip.Prefix) bool { return p.Contains(peer) }) {
			parts := strings.Split(xff, ",")
			if a, err := netip.ParseAddr(strings.TrimSpace(parts[len(parts)-1])); err == nil {
				return a.Unmap().String()
			}
		}
	}
	return host
}

func setCORS(h http.Header, origin string) {
	h.Set("Access-Control-Allow-Origin", origin)
	h.Add("Vary", "Origin")
}

// preflight answers the CORS preflight of the snippet's POST. The body names no product,
// so any origin of an active product passes.
func (s *Server) preflight(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	w.Header().Add("Vary", "Origin")
	prog, ok := program.From(r.Context())
	if !ok {
		writeError(w, errNotFound())
		return
	}
	products, err := store.Products(r.Context(), s.deps.DB, prog.ID, true)
	if err != nil {
		writeError(w, err)
		return
	}
	if origin == "" || !slices.ContainsFunc(products, func(p store.Product) bool { return slices.Contains(p.AllowedOrigins, origin) }) {
		writeError(w, Problem(http.StatusForbidden, "origin_not_allowed", ""))
		return
	}
	setCORS(w.Header(), origin)
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) CreateClick(ctx context.Context, req api.CreateClickRequestObject) (api.CreateClickResponseObject, error) {
	m, _ := ctx.Value(clickMetaKey{}).(*clickMeta)
	if m == nil || m.origin == "" {
		return nil, Problem(http.StatusForbidden, "origin_not_allowed", "")
	}
	now := s.deps.Now()
	if !s.limits.allow(m.ip, now) {
		return nil, Problem(http.StatusTooManyRequests, "rate_limited", "")
	}
	b := req.Body
	if b == nil || b.Product == "" || !refRE.MatchString(b.Ref) || !visitorRE.MatchString(b.VisitorId) {
		return nil, Problem(http.StatusBadRequest, "invalid_request", "product, ref and visitor_id are required and must be well-formed")
	}
	prog, ok := program.From(ctx)
	if !ok {
		return nil, errNotFound()
	}
	unknown := Problem(http.StatusNotFound, "unknown_partner_or_product", "")
	prod, err := store.ProductBySlug(ctx, s.deps.DB, prog.ID, b.Product)
	if err == store.ErrNotFound || err == nil && !prod.Active {
		return nil, unknown
	} else if err != nil {
		return nil, err
	}
	if !slices.Contains(prod.AllowedOrigins, m.origin) {
		return nil, Problem(http.StatusForbidden, "origin_not_allowed", "")
	}
	setCORS(m.h, m.origin)
	partner, err := store.PartnerByRef(ctx, s.deps.DB, prog.ID, b.Ref)
	if err == store.ErrNotFound || err == nil && partner.Status != "active" {
		return nil, unknown
	} else if err != nil {
		return nil, err
	}
	id, err := store.RecordClick(ctx, s.deps.DB, partner.ID, prod.ID, b.VisitorId,
		clip(landingPath(deref(b.Path))), clip(refererHost(deref(b.Referrer))), now, clickDedupe)
	if err != nil {
		return nil, err
	}
	return api.CreateClick201JSONResponse{ClickId: id, CookieDays: prod.CookieDays}, nil
}

// landingPath drops query string and fragment: they can carry personal data.
func landingPath(p string) string {
	p, _, _ = strings.Cut(p, "#")
	p, _, _ = strings.Cut(p, "?")
	return p
}

// refererHost returns the host of a referrer URL, or "" when it has none.
func refererHost(ref string) string {
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func clip(s string) string {
	if r := []rune(s); len(r) > maxClickText {
		return string(r[:maxClickText])
	}
	return s
}

// ipLimiter rate-limits clicks per client IP and forgets idle IPs.
type ipLimiter struct {
	mu        sync.Mutex
	entries   map[string]*ipEntry
	lastSweep time.Time
}

type ipEntry struct {
	lim  *rate.Limiter
	seen time.Time
}

func newIPLimiter() *ipLimiter { return &ipLimiter{entries: map[string]*ipEntry{}} }

func (l *ipLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) > time.Minute {
		for k, e := range l.entries {
			if now.Sub(e.seen) > limiterIdle {
				delete(l.entries, k)
			}
		}
		l.lastSweep = now
	}
	e := l.entries[ip]
	if e == nil {
		e = &ipEntry{lim: rate.NewLimiter(rate.Every(time.Minute/clickRatePerMin), clickRatePerMin)}
		l.entries[ip] = e
	}
	e.seen = now
	return e.lim.AllowN(now, 1)
}
