package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/havspect/tstamps/internal/auth"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

// shellRequest is one shell request after the root handler has resolved the
// workspace from the URL.
func shellRequest(t *testing.T, slug string, ws *gormrepo.Workspace, cookie *http.Cookie) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/w/"+slug+"/timeline", nil)
	if ws != nil {
		req = req.WithContext(WithWorkspaceSlug(gormrepo.WithWorkspaceID(req.Context(), ws.ID), ws.Slug))
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return req
}

func createWorkspace(t *testing.T, deps *Dependencies, slug string) *gormrepo.Workspace {
	t.Helper()
	ws := &gormrepo.Workspace{Slug: slug}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace %s: %v", slug, err)
	}
	return ws
}

func createUser(t *testing.T, deps *Dependencies, ws *gormrepo.Workspace, name, email string) *gormrepo.User {
	t.Helper()
	hash, err := auth.HashPassword("secret123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	u := &gormrepo.User{
		WorkspaceID:  ws.ID,
		Email:        email,
		Name:         name,
		PasswordHash: hash,
		Timezone:     "UTC",
		WeeklyHours:  40,
		Active:       true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	ctx := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	if err := deps.DB.WithContext(ctx).Create(u).Error; err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	return u
}

// newSessionCookie stores a session for u and returns the cookie the browser holds.
func newSessionCookie(t *testing.T, deps *Dependencies, ws *gormrepo.Workspace, u *gormrepo.User) *http.Cookie {
	t.Helper()
	token, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		t.Fatalf("new session token: %v", err)
	}
	sess := gormrepo.Session{
		WorkspaceID: ws.ID,
		UserID:      u.ID,
		TokenHash:   tokenHash,
		ExpiresAt:   time.Now().Add(time.Hour),
		CreatedAt:   time.Now(),
	}
	ctx := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	if err := deps.DB.WithContext(ctx).Create(&sess).Error; err != nil {
		t.Fatalf("create session: %v", err)
	}
	return &http.Cookie{Name: sessionCookie, Value: token}
}

func decodeBootstrap(t *testing.T, s *Server, req *http.Request) (Bootstrap, string) {
	t.Helper()
	payload, err := s.shellBootstrap(true, req)
	if err != nil {
		t.Fatalf("shell bootstrap: %v", err)
	}
	var b Bootstrap
	if err := json.Unmarshal(payload, &b); err != nil {
		t.Fatalf("bootstrap is not valid JSON (%v): %s", err, payload)
	}
	return b, string(payload)
}

func TestShellBootstrapAnonymous(t *testing.T) {
	_, deps := setupTestServer(t)
	s := &Server{deps: *deps}
	s.deps.Demo = true
	s.deps.LegalDir = "legal"
	ws := createWorkspace(t, deps, "acme")

	b, _ := decodeBootstrap(t, s, shellRequest(t, ws.Slug, ws, nil))
	if !b.SessionLoaded || !b.Hosted {
		t.Fatalf("bootstrap = %+v, want a loaded hosted shell", b)
	}
	if b.User != nil {
		t.Fatalf("anonymous shell carries a user: %+v", b.User)
	}
	if b.Workspace != "acme" {
		t.Fatalf("workspace = %q, want acme", b.Workspace)
	}
	if !b.Legal {
		t.Fatal("legal marker missing from the bootstrap")
	}
	if len(b.Demo) == 0 {
		t.Fatal("demo accounts missing from the bootstrap")
	}

	// The page with no workspace in the URL names no workspace either.
	b, _ = decodeBootstrap(t, s, shellRequest(t, "", nil, nil))
	if b.Workspace != "" {
		t.Fatalf("workspace = %q, want none outside /w/{slug}", b.Workspace)
	}
}

func TestShellBootstrapCarriesTheServedShellKind(t *testing.T) {
	_, deps := setupTestServer(t)
	s := &Server{deps: *deps}
	req := shellRequest(t, "", nil, nil)

	payload, err := s.shellBootstrap(false, req)
	if err != nil {
		t.Fatalf("shell bootstrap: %v", err)
	}
	var b Bootstrap
	if err := json.Unmarshal(payload, &b); err != nil {
		t.Fatalf("bootstrap is not valid JSON (%v): %s", err, payload)
	}
	if b.Hosted {
		t.Fatal("one-workspace shell says it is hosted")
	}
}

func TestShellBootstrapSignedIn(t *testing.T) {
	_, deps := setupTestServer(t)
	s := &Server{deps: *deps}
	ws := createWorkspace(t, deps, "acme")
	u := createUser(t, deps, ws, "Ada Lovelace", "ada@example.com")
	cookie := newSessionCookie(t, deps, ws, u)

	b, _ := decodeBootstrap(t, s, shellRequest(t, ws.Slug, ws, cookie))
	if !b.SessionLoaded {
		t.Fatal("signed-in shell does not say the session is loaded")
	}
	if b.User == nil {
		t.Fatal("signed-in shell has no user")
	}
	if b.User.Email != "ada@example.com" || b.User.Name != "Ada Lovelace" {
		t.Fatalf("user = %+v, want the session user", b.User)
	}
	if b.User.Memberships == nil {
		t.Fatalf("user memberships = nil, want an empty list: %+v", b.User)
	}

	// An expired session is anonymous, not an error.
	expired := gormrepo.Session{WorkspaceID: ws.ID, UserID: u.ID, TokenHash: auth.HashToken("expired"), ExpiresAt: time.Now().Add(-time.Hour)}
	ctx := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	if err := deps.DB.WithContext(ctx).Create(&expired).Error; err != nil {
		t.Fatalf("create expired session: %v", err)
	}
	b, _ = decodeBootstrap(t, s, shellRequest(t, ws.Slug, ws, &http.Cookie{Name: sessionCookie, Value: "expired"}))
	if b.User != nil {
		t.Fatalf("expired session carried a user: %+v", b.User)
	}
}

// TestShellBootstrapRefusesAnotherWorkspace closes the tenancy hole: a session
// for one workspace must not describe a page served under another workspace.
func TestShellBootstrapRefusesAnotherWorkspace(t *testing.T) {
	_, deps := setupTestServer(t)
	s := &Server{deps: *deps}
	acme := createWorkspace(t, deps, "acme")
	other := createWorkspace(t, deps, "other")
	u := createUser(t, deps, acme, "Ada Lovelace", "ada@example.com")
	cookie := newSessionCookie(t, deps, acme, u)

	b, raw := decodeBootstrap(t, s, shellRequest(t, other.Slug, other, cookie))
	if b.User != nil {
		t.Fatalf("session user leaked into another workspace: %s", raw)
	}
	if b.SessionLoaded != true || b.Workspace != "other" {
		t.Fatalf("bootstrap = %+v, want a loaded shell for other", b)
	}

	// The same cookie on a page with no workspace in the URL stays anonymous.
	b, _ = decodeBootstrap(t, s, shellRequest(t, "", nil, cookie))
	if b.User != nil {
		t.Fatalf("session user leaked into a workspace-neutral page: %+v", b.User)
	}
}

// TestShellBootstrapEscapesHTML proves the payload stays valid JSON and cannot
// close its own script element, whatever a user writes into their name.
func TestShellBootstrapEscapesHTML(t *testing.T) {
	_, deps := setupTestServer(t)
	s := &Server{deps: *deps}
	ws := createWorkspace(t, deps, "acme")
	u := createUser(t, deps, ws, "</script><b>Ada</b>", "ada+</script>@example.com")
	cookie := newSessionCookie(t, deps, ws, u)

	b, raw := decodeBootstrap(t, s, shellRequest(t, ws.Slug, ws, cookie))
	if strings.Contains(raw, "</script>") {
		t.Fatalf("bootstrap closes its script element: %s", raw)
	}
	if !strings.Contains(raw, `\u003c/script\u003e`) {
		t.Fatalf("bootstrap does not escape angle brackets: %s", raw)
	}
	if b.User == nil || b.User.Name != "</script><b>Ada</b>" || b.User.Email != "ada+</script>@example.com" {
		t.Fatalf("bootstrap changed the user: %+v", b.User)
	}
}
