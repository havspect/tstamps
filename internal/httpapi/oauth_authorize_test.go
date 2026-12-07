package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/havspect/tstamps/internal/apitypes"
	"github.com/havspect/tstamps/internal/oauth"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

type registeredOAuthClient struct {
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
}

func registerOAuthClient(t *testing.T, handler http.Handler, name string) registeredOAuthClient {
	t.Helper()

	body := `{"redirect_uris":["http://127.0.0.1/callback"],"client_name":"` + name + `","token_endpoint_auth_method":"none"}`
	req := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/oauth/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register client status = %d, want 201: %s", rec.Code, rec.Body.String())
	}

	var client registeredOAuthClient
	if err := json.NewDecoder(rec.Body).Decode(&client); err != nil {
		t.Fatalf("decode client registration: %v", err)
	}
	if client.ClientID == "" {
		t.Fatal("client registration returned an empty client_id")
	}
	return client
}

func loginAdminSession(t *testing.T, handler http.Handler) *http.Cookie {
	t.Helper()

	body := `{"email":"admin@acme.com","password":"secret123"}`
	req := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == sessionCookie {
			return cookie
		}
	}
	t.Fatal("login response has no session cookie")
	return nil
}

func pkcePair(t *testing.T) (verifier, challenge string) {
	t.Helper()

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatalf("read verifier: %v", err)
	}
	verifier = base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizeQuery(client registeredOAuthClient, challenge string) url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {client.ClientID},
		"redirect_uri":          {"http://127.0.0.1/callback"},
		"scope":                 {"tstamps.read tstamps.write"},
		"state":                 {"state-123"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
}

func TestAuthorizationCodeFlowReachesMCPTool(t *testing.T) {
	handler, _, _ := setupDeviceTestServer(t)
	client := registerOAuthClient(t, handler, "MCP Test Client")
	cookie := loginAdminSession(t, handler)
	verifier, challenge := pkcePair(t)
	query := authorizeQuery(client, challenge)
	consentPath := "/w/acme/api/v1/oauth/authorize?" + query.Encode()

	consentRec := httptest.NewRecorder()
	consentReq := httptest.NewRequest(http.MethodGet, consentPath, nil)
	consentReq.AddCookie(cookie)
	handler.ServeHTTP(consentRec, consentReq)
	if consentRec.Code != http.StatusOK {
		t.Fatalf("consent GET status = %d, want 200: %s", consentRec.Code, consentRec.Body.String())
	}
	var consent struct {
		ClientID    string   `json:"client_id"`
		ClientName  string   `json:"client_name"`
		Scopes      []string `json:"scopes"`
		RedirectURI string   `json:"redirect_uri"`
		State       string   `json:"state"`
	}
	if err := json.NewDecoder(consentRec.Body).Decode(&consent); err != nil {
		t.Fatalf("decode consent: %v", err)
	}
	if consent.ClientID != client.ClientID || consent.ClientName != "MCP Test Client" {
		t.Errorf("consent client = %q/%q, want the registered client", consent.ClientID, consent.ClientName)
	}
	if consent.RedirectURI != "http://127.0.0.1/callback" || consent.State != "state-123" {
		t.Errorf("consent redirect/state = %q/%q", consent.RedirectURI, consent.State)
	}
	if len(consent.Scopes) != 2 {
		t.Errorf("consent scopes = %v, want tstamps.read and tstamps.write", consent.Scopes)
	}

	approveReq := httptest.NewRequest(http.MethodPost, consentPath, strings.NewReader(`{"approve":true}`))
	approveReq.Header.Set("Content-Type", "application/json")
	approveReq.Header.Set("Origin", "http://example.com")
	approveReq.AddCookie(cookie)
	approveRec := httptest.NewRecorder()
	handler.ServeHTTP(approveRec, approveReq)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve status = %d, want 200: %s", approveRec.Code, approveRec.Body.String())
	}
	var approval struct {
		RedirectTo string `json:"redirect_to"`
	}
	if err := json.NewDecoder(approveRec.Body).Decode(&approval); err != nil {
		t.Fatalf("decode approval: %v", err)
	}
	redirected, err := url.Parse(approval.RedirectTo)
	if err != nil {
		t.Fatalf("parse redirect_to: %v", err)
	}
	code := redirected.Query().Get("code")
	if code == "" {
		t.Fatalf("redirect_to = %q, want an authorization code", approval.RedirectTo)
	}
	if got := redirected.Query().Get("state"); got != "state-123" {
		t.Errorf("redirect state = %q, want state-123", got)
	}

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"http://127.0.0.1/callback"},
		"client_id":     {client.ClientID},
		"code_verifier": {verifier},
	}
	tokenReq := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/oauth/token", strings.NewReader(form.Encode()))
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenRec := httptest.NewRecorder()
	handler.ServeHTTP(tokenRec, tokenReq)
	if tokenRec.Code != http.StatusOK {
		t.Fatalf("token exchange status = %d, want 200: %s", tokenRec.Code, tokenRec.Body.String())
	}
	var tokens struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.NewDecoder(tokenRec.Body).Decode(&tokens); err != nil {
		t.Fatalf("decode token response: %v", err)
	}
	if tokens.AccessToken == "" || !strings.EqualFold(tokens.TokenType, "Bearer") {
		t.Fatalf("token response = %+v", tokens)
	}

	cs := connectMCP(t, handler, "/w/acme/mcp", tokens.AccessToken)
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
	if me.Email != "admin@acme.com" {
		t.Errorf("whoami email = %q, want admin@acme.com", me.Email)
	}
}

func TestConsentWithoutSessionIsUnauthorized(t *testing.T) {
	handler, _, _ := setupDeviceTestServer(t)
	client := registerOAuthClient(t, handler, "MCP Test Client")
	_, challenge := pkcePair(t)
	path := "/w/acme/api/v1/oauth/authorize?" + authorizeQuery(client, challenge).Encode()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("consent status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestAuthorizeEntryRedirectsToConsentPage(t *testing.T) {
	handler, deps, _ := setupDeviceTestServer(t)
	if err := deps.DB.Create(&gormrepo.Workspace{Slug: "other"}).Error; err != nil {
		t.Fatalf("create second workspace: %v", err)
	}
	client := registerOAuthClient(t, handler, "MCP Test Client")
	_, challenge := pkcePair(t)
	query := authorizeQuery(client, challenge).Encode()

	for _, path := range []string{"/w/acme/oauth2/authorize", "/oauth2/authorize"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?"+query, nil))

			if rec.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302: %s", rec.Code, rec.Body.String())
			}
			want := "/w/acme/oauth/authorize?" + query
			if got := rec.Header().Get("Location"); got != want {
				t.Errorf("Location = %q, want %q", got, want)
			}
		})
	}
}

func TestAuthorizeEntryWithoutWorkspaceIsBadRequest(t *testing.T) {
	handler, deps, _ := setupDeviceTestServer(t)
	if err := deps.DB.Create(&gormrepo.Workspace{Slug: "other"}).Error; err != nil {
		t.Fatalf("create second workspace: %v", err)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth2/authorize?response_type=code", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestConsentPageIsServedForTheWorkspacePath(t *testing.T) {
	handler, _, _ := setupDeviceTestServer(t)
	client := registerOAuthClient(t, handler, "MCP Test Client")
	_, challenge := pkcePair(t)
	path := "/w/acme/oauth/authorize?" + authorizeQuery(client, challenge).Encode()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("consent page status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", contentType)
	}
	if strings.Contains(rec.Body.String(), urnUnauthorized) {
		t.Error("consent page answered with a problem document instead of the shell")
	}
}

func TestOAuthDiscoveryWithoutWorkspace(t *testing.T) {
	handler, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("discovery status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var disc map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&disc); err != nil {
		t.Fatalf("decode discovery: %v", err)
	}
	if disc["issuer"] != "http://example.com" {
		t.Errorf("issuer = %v, want http://example.com", disc["issuer"])
	}
	for _, key := range []string{"authorization_endpoint", "token_endpoint", "registration_endpoint", "revocation_endpoint", "device_authorization_endpoint"} {
		got, _ := disc[key].(string)
		if !strings.HasPrefix(got, "http://example.com/") {
			t.Errorf("%s = %q, want the origin prefix", key, got)
		}
	}
	if got, _ := disc["authorization_endpoint"].(string); got != "http://example.com/oauth2/authorize" {
		t.Errorf("authorization_endpoint = %q", got)
	}
}

func TestOAuthDiscoveryWithWorkspace(t *testing.T) {
	handler, deps := setupTestServer(t)
	mcpWorkspace(t, deps)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server/w/acme", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("discovery status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var disc map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&disc); err != nil {
		t.Fatalf("decode discovery: %v", err)
	}
	if disc["issuer"] != "http://example.com/w/acme" {
		t.Errorf("issuer = %v, want http://example.com/w/acme", disc["issuer"])
	}
	want := map[string]string{
		"authorization_endpoint":        "http://example.com/w/acme/oauth2/authorize",
		"token_endpoint":                "http://example.com/w/acme/api/v1/oauth/token",
		"registration_endpoint":         "http://example.com/w/acme/api/v1/oauth/register",
		"revocation_endpoint":           "http://example.com/w/acme/api/v1/oauth/revoke",
		"device_authorization_endpoint": "http://example.com/w/acme/api/v1/auth/device",
	}
	for key, expected := range want {
		if got, _ := disc[key].(string); got != expected {
			t.Errorf("%s = %q, want %q", key, got, expected)
		}
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/w/acme", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("protected resource status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("decode protected resource: %v", err)
	}
	if res.Resource != "http://example.com/w/acme/mcp" {
		t.Errorf("resource = %q, want http://example.com/w/acme/mcp", res.Resource)
	}
	if len(res.AuthorizationServers) != 1 || res.AuthorizationServers[0] != "http://example.com/w/acme" {
		t.Errorf("authorization_servers = %v, want [http://example.com/w/acme]", res.AuthorizationServers)
	}
}

func TestAuthorizeCodeLifespanIsTenMinutes(t *testing.T) {
	if oauth.AuthorizeCodeLifespan != 10*time.Minute {
		t.Fatalf("oauth.AuthorizeCodeLifespan = %v, want 10m", oauth.AuthorizeCodeLifespan)
	}
}

func TestOriginAuthorizationCodeFlowReachesMCPTool(t *testing.T) {
	handler, _, _ := setupDeviceTestServer(t)

	regBody := `{"redirect_uris":["http://127.0.0.1/callback"],"client_name":"Origin MCP Client","token_endpoint_auth_method":"none"}`
	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/register", strings.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	handler.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("origin register status = %d, want 201: %s", regRec.Code, regRec.Body.String())
	}
	var client registeredOAuthClient
	if err := json.NewDecoder(regRec.Body).Decode(&client); err != nil {
		t.Fatalf("decode origin client: %v", err)
	}

	cookie := loginAdminSession(t, handler)
	verifier, challenge := pkcePair(t)
	query := authorizeQuery(client, challenge)
	approveReq := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/oauth/authorize?"+query.Encode(), strings.NewReader(`{"approve":true}`))
	approveReq.Header.Set("Content-Type", "application/json")
	approveReq.Header.Set("Origin", "http://example.com")
	approveReq.AddCookie(cookie)
	approveRec := httptest.NewRecorder()
	handler.ServeHTTP(approveRec, approveReq)
	if approveRec.Code != http.StatusOK {
		t.Fatalf("approve status = %d, want 200: %s", approveRec.Code, approveRec.Body.String())
	}
	var approval struct {
		RedirectTo string `json:"redirect_to"`
	}
	if err := json.NewDecoder(approveRec.Body).Decode(&approval); err != nil {
		t.Fatalf("decode approval: %v", err)
	}
	redirected, err := url.Parse(approval.RedirectTo)
	if err != nil {
		t.Fatalf("parse redirect_to: %v", err)
	}
	code := redirected.Query().Get("code")
	if code == "" {
		t.Fatalf("redirect_to = %q, want code", approval.RedirectTo)
	}

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"http://127.0.0.1/callback"},
		"client_id":     {client.ClientID},
		"code_verifier": {verifier},
	}
	tokenReq := httptest.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(form.Encode()))
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenRec := httptest.NewRecorder()
	handler.ServeHTTP(tokenRec, tokenReq)
	if tokenRec.Code != http.StatusOK {
		t.Fatalf("origin token exchange status = %d, want 200: %s", tokenRec.Code, tokenRec.Body.String())
	}
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(tokenRec.Body).Decode(&tokens); err != nil {
		t.Fatalf("decode token response: %v", err)
	}

	cs := connectMCP(t, handler, "/mcp", tokens.AccessToken)
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: "whoami"})
	if err != nil {
		t.Fatalf("CallTool whoami: %v", err)
	}
	if res.IsError {
		t.Fatalf("whoami error: %+v", res.Content)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var me apitypes.Me
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatalf("decode whoami: %v", err)
	}
	if me.Email != "admin@acme.com" {
		t.Errorf("whoami email = %q, want admin@acme.com", me.Email)
	}
}

func TestWellKnownProtectedResourcePathInsertionAndUnknownWorkspace(t *testing.T) {
	handler, deps := setupTestServer(t)
	mcpWorkspace(t, deps)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("path-insertion status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var res struct {
		Resource string `json:"resource"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("decode protected resource: %v", err)
	}
	if res.Resource != "http://example.com/mcp" {
		t.Errorf("resource = %q, want http://example.com/mcp", res.Resource)
	}

	for _, path := range []string{
		"/.well-known/oauth-protected-resource/w/missing",
		"/.well-known/oauth-authorization-server/w/missing",
	} {
		missRec := httptest.NewRecorder()
		handler.ServeHTTP(missRec, httptest.NewRequest(http.MethodGet, path, nil))
		if missRec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404: %s", path, missRec.Code, missRec.Body.String())
		}
		if ct := missRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
			t.Errorf("%s content-type = %q, want application/problem+json", path, ct)
		}
	}
}
