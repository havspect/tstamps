package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/havspect/tstamps/internal/auth"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

const (
	sessionCookie       = "tstamps_session"
	secureSessionCookie = "__Host-" + sessionCookie
	maxRequestBody      = 1 << 20
)

type httpsContextKey struct{}

func withHTTPS(ctx context.Context, secure bool) context.Context {
	return context.WithValue(ctx, httpsContextKey{}, secure)
}

func isHTTPSContext(ctx context.Context) bool {
	secure, _ := ctx.Value(httpsContextKey{}).(bool)
	return secure
}

func sessionCookieName(secure bool) string {
	if secure {
		return secureSessionCookie
	}
	return sessionCookie
}

func buildSessionCookie(secure bool, value string, expiresAt time.Time) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName(secure),
		Value:    value,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL / time.Second),
		Expires:  expiresAt.UTC(),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

func clearSessionCookie(secure bool) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName(secure),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// SecurityHeaders sets standard web security headers.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		csp := "default-src 'self'; connect-src 'self' data:; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
		if r.URL.Path == "/docs" || strings.HasPrefix(r.URL.Path, "/docs/") || strings.HasSuffix(r.URL.Path, "/api/v1/docs") {
			csp = "default-src 'self'; script-src 'self' 'unsafe-inline'; connect-src 'self' data:; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'"
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func peerHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return strings.Trim(remoteAddr, "[]")
	}
	return host
}

func isLoopbackPeer(r *http.Request) bool {
	ip := net.ParseIP(peerHost(r.RemoteAddr))
	return ip != nil && ip.IsLoopback()
}

func lastCSVValue(h string) string {
	if h == "" {
		return ""
	}
	parts := strings.Split(h, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		if v := strings.TrimSpace(parts[i]); v != "" {
			return v
		}
	}
	return ""
}

func clientIP(r *http.Request) string {
	if isLoopbackPeer(r) {
		if hop := lastCSVValue(r.Header.Get("X-Forwarded-For")); hop != "" {
			return hop
		}
	}
	return peerHost(r.RemoteAddr)
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return isLoopbackPeer(r) && strings.EqualFold(lastCSVValue(r.Header.Get("X-Forwarded-Proto")), "https")
}

func origin(r *http.Request) string {
	if isHTTPS(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

func sameOrigin(r *http.Request) bool {
	orig := r.Header.Get("Origin")
	if orig == "" {
		return false
	}
	return strings.EqualFold(orig, origin(r))
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}

func sessionToken(r *http.Request) (string, string, bool) {
	if c, err := r.Cookie(secureSessionCookie); err == nil && c.Value != "" {
		return secureSessionCookie, c.Value, true
	}
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		return sessionCookie, c.Value, true
	}
	return "", "", false
}

// withAccessLog records request duration, status, and actor details.
func (s *Server) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}

		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", status,
			"duration_ms", time.Since(start).Milliseconds(),
			"bytes", rec.bytes,
			"ip", clientIP(r),
		}

		if p, ok := auth.PrincipalFrom(r.Context()); ok && p != nil {
			attrs = append(attrs, "user_id", p.UserID, "workspace_id", p.WorkspaceID)
		}
		slog.Info("request", attrs...)
	})
}

// withAuth presents the caller's credential to the identity module and sets auth.Principal and workspace ID in ctx.
func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		ctx := r.Context()
		var principal *auth.Principal
		fromCookie := false

		if rawToken, ok := bearerToken(r); ok {
			principal = s.resolveCredential(ctx, auth.Credential{Kind: auth.CredentialBearer, Secret: rawToken})
		} else if _, cookieVal, ok := sessionToken(r); ok {
			principal = s.resolveCredential(ctx, auth.Credential{Kind: auth.CredentialSession, Secret: cookieVal})
			fromCookie = principal != nil
		}

		if principal != nil {
			ctx = auth.WithPrincipal(ctx, principal)
			ctx = gormrepo.WithWorkspaceID(ctx, principal.WorkspaceID)
			r = r.WithContext(ctx)
		}

		// CSRF check for cookie-authenticated mutations
		if fromCookie && !safeMethod(r.Method) && !sameOrigin(r) {
			writeProblem(w, problem(http.StatusForbidden, urnInvalidOrigin, "cross-origin request rejected"))
			return
		}

		// Scope verification: reads and MCP need tstamps.read, mutations need tstamps.write.
		if principal != nil {
			hasRead := principal.HasScope(auth.ScopeRead)
			hasWrite := principal.HasScope(auth.ScopeWrite)
			isMCP := r.URL.Path == "/mcp" || r.URL.Path == apiPrefix+"/mcp"
			if safeMethod(r.Method) || isMCP {
				if !hasRead && !hasWrite {
					writeProblem(w, problem(http.StatusForbidden, urnForbidden, "missing tstamps.read scope"))
					return
				}
			} else {
				if !hasWrite {
					writeProblem(w, problem(http.StatusForbidden, urnForbidden, "missing tstamps.write scope"))
					return
				}
			}
		}

		// Enforce password change restriction
		if principal != nil && principal.MustChangePassword && !isPasswordChangeAllowedPath(r) {
			writeProblem(w, problem(http.StatusForbidden, urnPasswordChangeRequired, "change your password first"))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// withMCPChallenge answers an anonymous MCP request with the RFC 9728 challenge
// that points at the workspace's protected-resource metadata. A bearer token
// that did not resolve is named invalid_token; a plain anonymous request is not.
func (s *Server) withMCPChallenge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.PrincipalFrom(r.Context()); ok && p != nil {
			next.ServeHTTP(w, r)
			return
		}

		metadata := origin(r) + "/.well-known/oauth-protected-resource"
		if slug := workspaceSlugFrom(r.Context()); slug != "" {
			metadata += "/w/" + slug
		}
		challenge := `Bearer resource_metadata="` + metadata + `", scope="tstamps.read tstamps.write"`
		if _, presented := bearerToken(r); presented {
			challenge += `, error="invalid_token"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
		writeProblem(w, problem(http.StatusUnauthorized, urnUnauthorized, "authentication required"))
	})
}

// resolveCredential asks the identity module who presented cred. A credential
// that does not authenticate, and a lookup that fails, both leave the request
// anonymous and let the handler answer with the usual 401: the transport never
// names a caller of its own.
func (s *Server) resolveCredential(ctx context.Context, cred auth.Credential) *auth.Principal {
	if s.deps.Identity == nil {
		return nil
	}
	p, err := s.deps.Identity.Resolve(ctx, cred)
	if err != nil {
		if !errors.Is(err, auth.ErrUnauthenticated) {
			slog.ErrorContext(ctx, "resolve credential", "kind", cred.Kind, "error", err)
		}
		return nil
	}
	return p
}

func isPasswordChangeAllowedPath(r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "GET " + apiPrefix + "/me",
		"POST " + apiPrefix + "/me/password",
		"POST " + apiPrefix + "/auth/logout",
		"POST " + apiPrefix + "/auth/login":
		return true
	}
	return false
}
