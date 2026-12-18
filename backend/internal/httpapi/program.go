package httpapi

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/jenslaufer/affiliate/backend/internal/api"
	"github.com/jenslaufer/affiliate/backend/internal/store"
)

var programSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func toBranding(p store.Program) api.Branding {
	return api.Branding{Font: api.BrandingFont(p.Font), LogoUrl: strPtr(p.LogoURL),
		PrimaryColor: strPtr(p.PrimaryColor), BackgroundColor: strPtr(p.BackgroundColor), TextColor: strPtr(p.TextColor)}
}

func toProgramOIDC(p store.Program) api.ProgramOIDC {
	return api.ProgramOIDC{Issuer: p.OIDCIssuer, ClientId: p.OIDCClientID, Audience: p.OIDCAudience}
}

// toProgramInfo is the public view read by the SPA at runtime.
func toProgramInfo(p store.Program) api.ProgramInfo {
	return api.ProgramInfo{Slug: p.Slug, Name: p.Name, Oidc: toProgramOIDC(p), TermsVersion: p.TermsVersion,
		TermsText: strPtr(p.TermsText), Branding: toBranding(p)}
}

// toAdminProgram is the admin view; it also carries the JWKS URI.
func toAdminProgram(p store.Program) api.Program {
	return api.Program{Id: p.ID, Slug: p.Slug, Name: p.Name, Hosts: p.Hosts, Oidc: toProgramOIDC(p),
		OidcJwksUri: strPtr(p.OIDCJWKSURI), TermsVersion: p.TermsVersion, TermsText: strPtr(p.TermsText),
		Branding: toBranding(p), CreatedAt: p.CreatedAt}
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// validProgramInput validates in and maps it to a store.Program (without ID).
func validProgramInput(in api.ProgramInput) (store.Program, error) {
	p := store.Program{Slug: strings.TrimSpace(in.Slug), Name: strings.TrimSpace(in.Name), Hosts: in.Hosts,
		OIDCIssuer: strings.TrimSpace(in.OidcIssuer), OIDCJWKSURI: strings.TrimSpace(in.OidcJwksUri),
		OIDCClientID: strings.TrimSpace(in.OidcClientId), OIDCAudience: strings.TrimSpace(in.OidcAudience),
		TermsVersion: strings.TrimSpace(in.TermsVersion), TermsText: deref(in.TermsText), Font: string(in.Branding.Font),
		LogoURL: strings.TrimSpace(deref(in.Branding.LogoUrl)), PrimaryColor: strings.TrimSpace(deref(in.Branding.PrimaryColor)),
		BackgroundColor: strings.TrimSpace(deref(in.Branding.BackgroundColor)), TextColor: strings.TrimSpace(deref(in.Branding.TextColor))}
	if !programSlugRE.MatchString(p.Slug) {
		return p, errInvalid("slug must match " + programSlugRE.String())
	}
	if p.Name == "" || p.TermsVersion == "" || p.OIDCClientID == "" || p.OIDCAudience == "" {
		return p, errInvalid("name, oidc_client_id, oidc_audience and terms_version are required")
	}
	if !httpsURL(p.OIDCIssuer) || !httpsURL(p.OIDCJWKSURI) {
		return p, errInvalid("oidc_issuer and oidc_jwks_uri must be https URLs")
	}
	hosts := make([]string, 0, len(in.Hosts))
	for _, h := range in.Hosts {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return p, errInvalid("at least one host is required")
	}
	p.Hosts = hosts
	if !store.FontAllowed(p.Font) {
		return p, Problem(http.StatusUnprocessableEntity, "invalid_font", "font must be one of the self-hosted fonts")
	}
	for _, c := range []string{p.PrimaryColor, p.BackgroundColor, p.TextColor} {
		if c != "" && !brandColorRE.MatchString(c) {
			return p, errInvalid("branding colours must be #RRGGBB")
		}
	}
	return p, nil
}

// hostConflict reports whether a host of the input already belongs to another program (not excludeID).
func (s *Server) hostConflict(ctx context.Context, hosts []string, excludeID string) (bool, error) {
	all, err := store.Programs(ctx, s.deps.DB)
	if err != nil {
		return false, err
	}
	taken := map[string]bool{}
	for _, p := range all {
		if p.ID == excludeID {
			continue
		}
		for _, h := range p.Hosts {
			taken[strings.ToLower(h)] = true
		}
	}
	for _, h := range hosts {
		if taken[strings.ToLower(h)] {
			return true, nil
		}
	}
	return false, nil
}

func (s *Server) reloadPrograms() error {
	if s.deps.Programs == nil {
		return nil
	}
	return s.deps.Programs.Load(s.deps.DB)
}

// GetProgram returns the public settings of the request host's program.
func (s *Server) GetProgram(ctx context.Context, _ api.GetProgramRequestObject) (api.GetProgramResponseObject, error) {
	prog, err := s.hostProgram(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetProgram200JSONResponse(toProgramInfo(prog)), nil
}

func (s *Server) ListPrograms(ctx context.Context, _ api.ListProgramsRequestObject) (api.ListProgramsResponseObject, error) {
	progs, err := store.Programs(ctx, s.deps.DB)
	if err != nil {
		return nil, err
	}
	out := make(api.ListPrograms200JSONResponse, len(progs))
	for i, p := range progs {
		out[i] = toAdminProgram(p)
	}
	return out, nil
}

func (s *Server) CreateProgram(ctx context.Context, req api.CreateProgramRequestObject) (api.CreateProgramResponseObject, error) {
	if req.Body == nil {
		return nil, errInvalid("body is required")
	}
	p, err := validProgramInput(*req.Body)
	if err != nil {
		return nil, err
	}
	if conflict, err := s.hostConflict(ctx, p.Hosts, ""); err != nil {
		return nil, err
	} else if conflict {
		return nil, Problem(http.StatusConflict, "host_taken", "a host already belongs to another program")
	}
	if err := store.InsertProgram(ctx, s.deps.DB, &p, s.deps.Now()); err != nil {
		if store.IsUnique(err) {
			return nil, Problem(http.StatusConflict, "slug_taken", "")
		}
		return nil, err
	}
	if err := s.reloadPrograms(); err != nil {
		return nil, err
	}
	return api.CreateProgram201JSONResponse(toAdminProgram(p)), nil
}

func (s *Server) GetProgramById(ctx context.Context, req api.GetProgramByIdRequestObject) (api.GetProgramByIdResponseObject, error) {
	p, err := store.ProgramByID(ctx, s.deps.DB, req.Id)
	if err != nil {
		return nil, orNotFound(err)
	}
	return api.GetProgramById200JSONResponse(toAdminProgram(p)), nil
}

func (s *Server) UpdateProgram(ctx context.Context, req api.UpdateProgramRequestObject) (api.UpdateProgramResponseObject, error) {
	if req.Body == nil {
		return nil, errInvalid("body is required")
	}
	existing, err := store.ProgramByID(ctx, s.deps.DB, req.Id)
	if err != nil {
		return nil, orNotFound(err)
	}
	p, err := validProgramInput(*req.Body)
	if err != nil {
		return nil, err
	}
	p.ID, p.CreatedAt = existing.ID, existing.CreatedAt
	if conflict, err := s.hostConflict(ctx, p.Hosts, p.ID); err != nil {
		return nil, err
	} else if conflict {
		return nil, Problem(http.StatusConflict, "host_taken", "a host already belongs to another program")
	}
	if err := store.UpdateProgram(ctx, s.deps.DB, p); err != nil {
		if store.IsUnique(err) {
			return nil, Problem(http.StatusConflict, "slug_taken", "")
		}
		return nil, orNotFound(err)
	}
	if err := s.reloadPrograms(); err != nil {
		return nil, err
	}
	return api.UpdateProgram200JSONResponse(toAdminProgram(p)), nil
}
