package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/havspect/tstamps/internal/apitypes"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

func resourceMetadataURL(t *testing.T, header string) string {
	t.Helper()

	const prefix = `resource_metadata="`
	start := strings.Index(header, prefix)
	if start < 0 {
		t.Fatalf("WWW-Authenticate %q has no resource_metadata", header)
	}
	rest := header[start+len(prefix):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		t.Fatalf("WWW-Authenticate %q has an unterminated resource_metadata", header)
	}
	return rest[:end]
}

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (rt bearerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+rt.token)
	return rt.base.RoundTrip(clone)
}

func connectMCP(t *testing.T, handler http.Handler, path, token string) *sdk.ClientSession {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	transport := &sdk.StreamableClientTransport{
		Endpoint:             srv.URL + path,
		HTTPClient:           &http.Client{Transport: bearerRoundTripper{token: token, base: http.DefaultTransport}},
		DisableStandaloneSSE: true,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	cs, err := sdk.NewClient(&sdk.Implementation{Name: "httpapi-test", Version: "1.0"}, nil).
		Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("connect MCP: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func mcpWorkspace(t *testing.T, deps *Dependencies) *gormrepo.Workspace {
	t.Helper()

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	return ws
}

func TestMCPAnonymousGetsChallenge(t *testing.T) {
	handler, deps := setupTestServer(t)
	mcpWorkspace(t, deps)

	for _, path := range []string{"/w/acme/mcp", "/w/acme/api/v1/mcp"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			want := `Bearer resource_metadata="http://example.com/.well-known/oauth-protected-resource/w/acme", scope="tstamps.read tstamps.write"`
			if got := rec.Header().Get("WWW-Authenticate"); got != want {
				t.Fatalf("WWW-Authenticate = %q, want %q", got, want)
			}

			var prob struct {
				Type   string `json:"type"`
				Status int    `json:"status"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&prob); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if prob.Type != urnUnauthorized || prob.Status != http.StatusUnauthorized {
				t.Errorf("problem = %+v, want %s 401", prob, urnUnauthorized)
			}

			metadata := resourceMetadataURL(t, rec.Header().Get("WWW-Authenticate"))
			metaRec := httptest.NewRecorder()
			handler.ServeHTTP(metaRec, httptest.NewRequest(http.MethodGet, metadata, nil))
			if metaRec.Code != http.StatusOK {
				t.Fatalf("metadata status = %d, want 200: %s", metaRec.Code, metaRec.Body.String())
			}
			var res struct {
				Resource             string   `json:"resource"`
				AuthorizationServers []string `json:"authorization_servers"`
			}
			if err := json.NewDecoder(metaRec.Body).Decode(&res); err != nil {
				t.Fatalf("decode metadata: %v", err)
			}
			if res.Resource != "http://example.com/w/acme/mcp" {
				t.Errorf("resource = %q, want http://example.com/w/acme/mcp", res.Resource)
			}
			if len(res.AuthorizationServers) != 1 || res.AuthorizationServers[0] != "http://example.com/w/acme" {
				t.Errorf("authorization_servers = %v, want [http://example.com/w/acme]", res.AuthorizationServers)
			}
		})
	}
}

func TestMCPOriginChallengeNamesTheOriginResource(t *testing.T) {
	handler, deps := setupTestServer(t)
	mcpWorkspace(t, deps)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	want := `Bearer resource_metadata="http://example.com/.well-known/oauth-protected-resource", scope="tstamps.read tstamps.write"`
	if got := rec.Header().Get("WWW-Authenticate"); got != want {
		t.Fatalf("WWW-Authenticate = %q, want %q", got, want)
	}
}

func TestMCPUnresolvedBearerIsNamedInvalidToken(t *testing.T) {
	handler, deps := setupTestServer(t)
	mcpWorkspace(t, deps)

	for _, path := range []string{"/w/acme/mcp", "/w/acme/api/v1/mcp"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer ts_not_a_real_token")
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			header := rec.Header().Get("WWW-Authenticate")
			if !strings.Contains(header, `, error="invalid_token"`) {
				t.Errorf("WWW-Authenticate = %q, want error=\"invalid_token\"", header)
			}
		})
	}
}

// TestMCPPasswordChangeGateRunsBeforeChallenge pins the order of the two MCP
// gates: a caller the password gate turns away gets the 403, not the OAuth
// challenge that would send an MCP client looking for a new token.
func TestMCPPasswordChangeGateRunsBeforeChallenge(t *testing.T) {
	handler, deps := setupTestServer(t)
	ws := mcpWorkspace(t, deps)
	user, token := seedToken(t, deps, ws.ID, "temp@acme.com", false)
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	if err := deps.DB.WithContext(ctxWs).Model(&gormrepo.User{}).Where("id = ?", user.ID).
		Update("must_change_password", true).Error; err != nil {
		t.Fatalf("set must_change_password: %v", err)
	}

	for _, path := range []string{"/w/acme/mcp", "/w/acme/api/v1/mcp"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", token)
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("WWW-Authenticate"); got != "" {
				t.Errorf("WWW-Authenticate = %q, want no challenge", got)
			}

			var prob struct {
				Type   string `json:"type"`
				Status int    `json:"status"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&prob); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if prob.Type != urnPasswordChangeRequired || prob.Status != http.StatusForbidden {
				t.Errorf("problem = %+v, want %s 403", prob, urnPasswordChangeRequired)
			}
		})
	}
}

func TestMCPPersonalTokenReachesHandler(t *testing.T) {
	handler, deps := setupTestServer(t)
	ws := mcpWorkspace(t, deps)
	user, adminAuth := seedToken(t, deps, ws.ID, "admin@acme.com", true)
	token := strings.TrimPrefix(adminAuth, "Bearer ")

	cs := connectMCP(t, handler, "/w/acme/mcp", token)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "whoami"})
	if err != nil {
		t.Fatalf("CallTool whoami: %v", err)
	}
	if res.IsError {
		t.Fatalf("whoami returned an error: %+v", res.Content)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var me apitypes.Me
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatalf("decode whoami: %v", err)
	}
	if me.ID != user.ID || me.Email != "admin@acme.com" {
		t.Errorf("whoami = %+v, want the token's user", me)
	}
}
