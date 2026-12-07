package httpapi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/onboarding"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

func seedSecurityWorkspaceUser(t *testing.T, deps *Dependencies) (string, uint) {
	t.Helper()
	ws := &gormrepo.Workspace{Slug: "acme", CreatedAt: time.Now()}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	hash, _ := auth.HashPassword("secretpass123")
	u := &gormrepo.User{
		WorkspaceID:  ws.ID,
		Email:        "admin@acme.com",
		Name:         "Admin",
		PasswordHash: hash,
		Timezone:     "UTC",
		IsAdmin:      true,
		Active:       true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := deps.DB.WithContext(ctxWs).Create(u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return ws.Slug, u.ID
}

func TestClientIPAndHTTPSLoopbackTrust(t *testing.T) {
	cases := []struct {
		name      string
		remote    string
		xff       string
		xfp       string
		tls       bool
		wantIP    string
		wantHTTPS bool
	}{
		{
			name:      "loopback ipv4 trusts last xff hop and xfp",
			remote:    "127.0.0.1:43210",
			xff:       "203.0.113.1, 198.51.100.7",
			xfp:       "https",
			wantIP:    "198.51.100.7",
			wantHTTPS: true,
		},
		{
			name:      "loopback ipv6 trusts last xff hop and xfp",
			remote:    "[::1]:43210",
			xff:       "203.0.113.9, 198.51.100.42",
			xfp:       "http, https",
			wantIP:    "198.51.100.42",
			wantHTTPS: true,
		},
		{
			name:      "non-loopback ignores xff and xfp",
			remote:    "192.0.2.5:1234",
			xff:       "198.51.100.7",
			xfp:       "https",
			wantIP:    "192.0.2.5",
			wantHTTPS: false,
		},
		{
			name:      "direct tls is https regardless of peer",
			remote:    "192.0.2.5:1234",
			tls:       true,
			wantIP:    "192.0.2.5",
			wantHTTPS: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			if tc.xff != "" {
				req.Header.Set("X-Forwarded-For", tc.xff)
			}
			if tc.xfp != "" {
				req.Header.Set("X-Forwarded-Proto", tc.xfp)
			}
			if tc.tls {
				req.TLS = &tls.ConnectionState{}
			}
			if got := clientIP(req); got != tc.wantIP {
				t.Fatalf("clientIP() = %q, want %q", got, tc.wantIP)
			}
			if got := isHTTPS(req); got != tc.wantHTTPS {
				t.Fatalf("isHTTPS() = %v, want %v", got, tc.wantHTTPS)
			}
		})
	}
}

func TestSessionCookieNamesAndFlags(t *testing.T) {
	handler, deps := setupTestServer(t)
	seedSecurityWorkspaceUser(t, deps)

	loginReq := func(remoteAddr, xfp string, useTLS bool) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/auth/login",
			strings.NewReader(`{"email":"admin@acme.com","password":"secretpass123"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remoteAddr
		if xfp != "" {
			req.Header.Set("X-Forwarded-Proto", xfp)
		}
		if useTLS {
			req.TLS = &tls.ConnectionState{}
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login status = %d, body = %s", rec.Code, rec.Body.String())
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("login cookies = %d, want 1", len(cookies))
		}
		return cookies[0]
	}

	// Plain HTTP sets tstamps_session without Secure.
	plain := loginReq("127.0.0.1:1234", "", false)
	if plain.Name != sessionCookie || plain.Secure {
		t.Fatalf("plain cookie = %+v, want %q with Secure=false", plain, sessionCookie)
	}

	// Non-loopback X-Forwarded-Proto: https is ignored.
	spoofed := loginReq("192.0.2.10:1234", "https", false)
	if spoofed.Name != sessionCookie || spoofed.Secure {
		t.Fatalf("spoofed cookie = %+v, want %q with Secure=false", spoofed, sessionCookie)
	}

	// Direct TLS sets __Host-tstamps_session with Secure.
	directTLS := loginReq("192.0.2.10:1234", "", true)
	if directTLS.Name != secureSessionCookie || !directTLS.Secure || !directTLS.HttpOnly || directTLS.Path != "/" || directTLS.SameSite != http.SameSiteLaxMode {
		t.Fatalf("direct TLS cookie = %+v, want %q Secure HttpOnly Path=/ Lax", directTLS, secureSessionCookie)
	}

	// Loopback proxy with X-Forwarded-Proto: https sets __Host-tstamps_session with Secure.
	proxied := loginReq("127.0.0.1:1234", "https", false)
	if proxied.Name != secureSessionCookie || !proxied.Secure || !proxied.HttpOnly || proxied.Path != "/" || proxied.SameSite != http.SameSiteLaxMode {
		t.Fatalf("proxied TLS cookie = %+v, want %q Secure HttpOnly Path=/ Lax", proxied, secureSessionCookie)
	}

	// Logout over proxied HTTPS clears __Host-tstamps_session with Secure.
	logoutReq := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/auth/logout", nil)
	logoutReq.RemoteAddr = "127.0.0.1:1234"
	logoutReq.Host = "time.example.com"
	logoutReq.Header.Set("X-Forwarded-Proto", "https")
	logoutReq.Header.Set("Origin", "https://time.example.com")
	logoutReq.AddCookie(&http.Cookie{Name: proxied.Name, Value: proxied.Value})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, logoutReq)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, body = %s", rec.Code, rec.Body.String())
	}
	logoutCookies := rec.Result().Cookies()
	if len(logoutCookies) != 1 {
		t.Fatalf("logout cookies = %d, want 1", len(logoutCookies))
	}
	cleared := logoutCookies[0]
	if cleared.Name != secureSessionCookie || !cleared.Secure || cleared.MaxAge >= 0 || cleared.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cleared cookie = %+v, want %q Secure MaxAge<0 Lax", cleared, secureSessionCookie)
	}
}

func TestSignupCookieOverHTTPS(t *testing.T) {
	handler, deps := setupTestServer(t)
	mailer := &signupMailer{}
	deps.OnboardingService = onboarding.NewService(gormrepo.NewOnboardingRepository(deps.DB)).
		WithMailer(mailer, "https://time.example.com")
	handler = New(*deps)

	startReq := httptest.NewRequest(http.MethodPost, "/api/v1/signup", strings.NewReader(`{"email":"ada@example.com"}`))
	startReq.Header.Set("Content-Type", "application/json")
	startRec := httptest.NewRecorder()
	handler.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusAccepted {
		t.Fatalf("start signup = %d, want 202: %s", startRec.Code, startRec.Body.String())
	}

	var token string
	for _, field := range strings.Fields(mailer.text) {
		u, err := url.Parse(field)
		if err == nil && u.Path == "/signup/verify" {
			token = u.Query().Get("token")
		}
	}
	if token == "" {
		t.Fatalf("missing token in mail %q", mailer.text)
	}

	verifyReq := httptest.NewRequest(http.MethodPost, "/api/v1/signup/verify",
		strings.NewReader(`{"token":"`+token+`","slug":"beta","name":"Ada","password":"correct horse"}`))
	verifyReq.Header.Set("Content-Type", "application/json")
	verifyReq.RemoteAddr = "127.0.0.1:5000"
	verifyReq.Header.Set("X-Forwarded-Proto", "https")
	verifyRec := httptest.NewRecorder()
	handler.ServeHTTP(verifyRec, verifyReq)
	if verifyRec.Code != http.StatusCreated {
		t.Fatalf("verify signup = %d, want 201: %s", verifyRec.Code, verifyRec.Body.String())
	}
	cookies := verifyRec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != secureSessionCookie || !cookies[0].Secure {
		t.Fatalf("signup cookies = %+v, want %q Secure=true", cookies, secureSessionCookie)
	}
}

func TestCookieMutationsRequireSameOriginHeader(t *testing.T) {
	handler, deps := setupTestServer(t)
	seedSecurityWorkspaceUser(t, deps)

	// Log in over plain HTTP.
	loginReq := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/auth/login",
		strings.NewReader(`{"email":"admin@acme.com","password":"secretpass123"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login status = %d", loginRec.Code)
	}
	sess := loginRec.Result().Cookies()[0]

	doCookiePost := func(remote, xfp, orig, referer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/teams", strings.NewReader(`{"name":"Ops"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Host = "time.example.com"
		req.RemoteAddr = remote
		if xfp != "" {
			req.Header.Set("X-Forwarded-Proto", xfp)
		}
		if orig != "" {
			req.Header.Set("Origin", orig)
		}
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		req.AddCookie(sess)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Missing Origin with matching Referer must be rejected.
	if rec := doCookiePost("127.0.0.1:1234", "", "", "http://time.example.com/teams"); rec.Code != http.StatusForbidden {
		t.Fatalf("Referer-only cookie mutation = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	// Cross-origin Origin must be rejected.
	if rec := doCookiePost("127.0.0.1:1234", "", "http://evil.example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin cookie mutation = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	// Non-loopback X-Forwarded-Proto: https with https Origin must be rejected.
	if rec := doCookiePost("192.0.2.9:1234", "https", "https://time.example.com", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback https Origin = %d, want 403: %s", rec.Code, rec.Body.String())
	}

	// Loopback X-Forwarded-Proto: https with https Origin succeeds.
	if rec := doCookiePost("127.0.0.1:1234", "https", "https://time.example.com", ""); rec.Code != http.StatusCreated {
		t.Fatalf("loopback https Origin = %d, want 201: %s", rec.Code, rec.Body.String())
	}

	// Mint a personal API token using cookie + valid Origin, then mutate via Bearer without Origin.
	tokReq := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/me/tokens", strings.NewReader(`{"name":"cli"}`))
	tokReq.Header.Set("Content-Type", "application/json")
	tokReq.Host = "time.example.com"
	tokReq.Header.Set("Origin", "http://time.example.com")
	tokReq.AddCookie(sess)
	tokRec := httptest.NewRecorder()
	handler.ServeHTTP(tokRec, tokReq)
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token = %d, want 201: %s", tokRec.Code, tokRec.Body.String())
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(tokRec.Body).Decode(&tokResp); err != nil {
		t.Fatalf("decode token: %v", err)
	}

	bearerReq := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/teams", strings.NewReader(`{"name":"Platform"}`))
	bearerReq.Header.Set("Content-Type", "application/json")
	bearerReq.Header.Set("Authorization", "Bearer "+tokResp.Token)
	bearerRec := httptest.NewRecorder()
	handler.ServeHTTP(bearerRec, bearerReq)
	if bearerRec.Code != http.StatusCreated {
		t.Fatalf("bearer mutation without Origin = %d, want 201: %s", bearerRec.Code, bearerRec.Body.String())
	}
}
