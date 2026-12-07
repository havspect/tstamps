package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/havspect/tstamps/internal/audit"
	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/clock"
	"github.com/havspect/tstamps/internal/entry"
	"github.com/havspect/tstamps/internal/mcpserver"
	"github.com/havspect/tstamps/internal/onboarding"
	"github.com/havspect/tstamps/internal/plan"
	"github.com/havspect/tstamps/internal/project"
	"github.com/havspect/tstamps/internal/report"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
	"github.com/havspect/tstamps/internal/team"
	"github.com/havspect/tstamps/internal/user"
)

func setupTestServer(t *testing.T) (http.Handler, *Dependencies) {
	t.Helper()

	db, err := gormrepo.Open(":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	if err := gormrepo.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	clk := clock.System{}
	uow := gormrepo.NewTxRunner(db)

	userRepo := gormrepo.NewUserRepository(db)
	projectRepo := gormrepo.NewProjectRepository(db)
	teamRepo := gormrepo.NewTeamRepository(db)
	entryRepo := gormrepo.NewEntryRepository(db)
	auditRepo := gormrepo.NewAuditRepository(db)
	onboardingRepo := gormrepo.NewOnboardingRepository(db)
	reportSource := gormrepo.NewReportSource(db)

	auditSvc := audit.New(auditRepo, clk)
	userSvc := user.New(userRepo, uow, auditSvc, entryRepo, clk)
	teamSvc := team.New(teamRepo, uow, teamRepo, auditSvc, clk)
	projectSvc := project.NewService(projectRepo, uow, auditSvc, projectRepo, clk)
	entrySvc := entry.NewService(entryRepo, uow, auditSvc, entryRepo, clk)
	reportSvc := report.NewService(reportSource, clk)
	planSvc := plan.NewService(gormrepo.NewPlanRepository(db), uow, auditSvc, reportSvc, clk)
	onboardingSvc := onboarding.NewService(onboardingRepo)

	mcpHandler := mcpserver.NewHandler(mcpserver.Services{
		Users:    userSvc,
		Projects: projectSvc,
		Teams:    teamSvc,
		Entries:  entrySvc,
		Reports:  reportSvc,
		Plans:    planSvc,
	})

	deps := &Dependencies{
		DB:                db,
		UserRepo:          userRepo,
		Identity:          auth.NewService(gormrepo.NewIdentityStore(db), gormrepo.NewOAuthGrantResolver(db, nil), clk),
		Clock:             clk,
		UserService:       userSvc,
		ProjectService:    projectSvc,
		TeamService:       teamSvc,
		EntryService:      entrySvc,
		ReportService:     reportSvc,
		PlanService:       planSvc,
		AuditService:      auditSvc,
		OnboardingService: onboardingSvc,
		MCPHandler:        mcpHandler,
	}

	handler := New(*deps)
	return handler, deps
}

func TestHealthz(t *testing.T) {
	handler, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}

	var body struct {
		Status        string `json:"status"`
		SchemaVersion int    `json:"schema_version"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode health: %v", err)
	}

	if body.Status != "ok" || body.SchemaVersion <= 0 {
		t.Errorf("unexpected health body: %+v", body)
	}
}

func TestOpenAPISpec(t *testing.T) {
	spec, err := Spec()
	if err != nil {
		t.Fatalf("Spec() error: %v", err)
	}
	if len(spec) == 0 {
		t.Fatalf("Spec() returned empty bytes")
	}

	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatalf("decode spec: %v", err)
	}

	expected := map[string]bool{
		"POST /api/v1/auth/login":             true,
		"POST /api/v1/auth/logout":            true,
		"GET /api/v1/me":                      true,
		"POST /api/v1/me/password":            true,
		"GET /api/v1/me/tokens":               true,
		"POST /api/v1/me/tokens":              true,
		"DELETE /api/v1/me/tokens/{id}":       true,
		"GET /api/v1/me/oauth/grants":         true,
		"DELETE /api/v1/me/oauth/grants/{id}": true,
		"GET /api/v1/users":                   true,
		"POST /api/v1/users":                  true,
		"PATCH /api/v1/users/{id}":            true,
		"POST /api/v1/users/{id}/password":    true,
		"GET /api/v1/teams":                   true,
		"POST /api/v1/teams":                  true,
		"PATCH /api/v1/teams/{id}":            true,
		"DELETE /api/v1/teams/{id}":           true,
		"PUT /api/v1/teams/{id}/members":      true,
		"GET /api/v1/projects":                true,
		"POST /api/v1/projects":               true,
		"PATCH /api/v1/projects/{id}":         true,
		"DELETE /api/v1/projects/{id}":        true,
		"POST /api/v1/projects/{id}/restore":  true,
		"GET /api/v1/entries":                 true,
		"POST /api/v1/entries":                true,
		"PATCH /api/v1/entries/{id}":          true,
		"DELETE /api/v1/entries/{id}":         true,
		"POST /api/v1/entries/{id}/restore":   true,
		"GET /api/v1/timer":                   true,
		"POST /api/v1/timer/start":            true,
		"POST /api/v1/timer/stop":             true,
		"GET /api/v1/reports":                 true,
		"GET /api/v1/reports.csv":             true,
		"GET /api/v1/plan":                    true,
		"PUT /api/v1/plan":                    true,
		"PUT /api/v1/plan/availability":       true,
		"POST /api/v1/plan/seed":              true,
		"POST /api/v1/plan/repeat":            true,
		"GET /api/v1/vacations":               true,
		"POST /api/v1/vacations":              true,
		"DELETE /api/v1/vacations/{id}":       true,
		"GET /api/v1/audit":                   true,
		"POST /api/v1/signup/validate-slug":   true,
		"POST /api/v1/signup":                 true,
		"GET /api/v1/signup/verify":           true,
		"POST /api/v1/signup/complete":        true,
		"POST /api/v1/signup/verify":          true,
	}

	httpMethods := map[string]bool{
		"get": true, "post": true, "put": true, "patch": true,
		"delete": true, "head": true, "options": true,
	}

	found := make(map[string]bool)
	for path, methods := range doc.Paths {
		for method := range methods {
			m := strings.ToLower(method)
			if !httpMethods[m] {
				continue
			}
			key := strings.ToUpper(m) + " " + path
			found[key] = true
			if !expected[key] {
				t.Errorf("unexpected route in /openapi.json: %s", key)
			}
		}
	}
	for route := range expected {
		if !found[route] {
			t.Errorf("missing route in /openapi.json: %s", route)
		}
	}
}

func TestLoginRedirect(t *testing.T) {
	handler, deps := setupTestServer(t)

	// Single workspace redirects GET /login -> /w/{slug}/login.
	if err := deps.DB.Create(&gormrepo.Workspace{Slug: "acme", CreatedAt: time.Now()}).Error; err != nil {
		t.Fatalf("create workspace acme: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("single-workspace /login status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/w/acme/login" {
		t.Fatalf("single-workspace /login Location = %q, want /w/acme/login", loc)
	}

	// Multiple workspaces do not redirect /login.
	if err := deps.DB.Create(&gormrepo.Workspace{Slug: "beta", CreatedAt: time.Now()}).Error; err != nil {
		t.Fatalf("create workspace beta: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/login", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code == http.StatusFound {
		t.Fatalf("multi-workspace /login unexpectedly redirected to %q", rec.Header().Get("Location"))
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("multi-workspace /login status = %d, want 200", rec.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	handler, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	handler.ServeHTTP(rec, req)

	if csp := rec.Header().Get("Content-Security-Policy"); csp == "" {
		t.Error("missing Content-Security-Policy header")
	}
	if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", nosniff)
	}
	if ref := rec.Header().Get("Referrer-Policy"); ref != "same-origin" {
		t.Errorf("Referrer-Policy = %q, want same-origin", ref)
	}
}

func TestProtectedEndpointsWithoutAuth(t *testing.T) {
	handler, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}

	var prob struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&prob); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if prob.Type != urnUnauthorized {
		t.Errorf("type = %q, want %q", prob.Type, urnUnauthorized)
	}
}

func TestAuthSessionAndPersonalToken(t *testing.T) {
	handler, deps := setupTestServer(t)

	// Create workspace and admin user
	ws := &gormrepo.Workspace{Slug: "acme", CreatedAt: time.Now()}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}

	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	hash, _ := auth.HashPassword("secretpass123")
	u := &gormrepo.User{
		WorkspaceID:        ws.ID,
		Email:              "admin@acme.com",
		Name:               "Admin",
		PasswordHash:       hash,
		Timezone:           "UTC",
		IsAdmin:            true,
		Active:             true,
		MustChangePassword: false,
		CreatedAt:          time.Now(),
		UpdatedAt:          time.Now(),
	}
	if err := deps.DB.WithContext(ctxWs).Create(u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	// 1. Test Login
	loginBody := `{"email":"admin@acme.com","password":"secretpass123"}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/w/acme/api/v1/auth/login", strings.NewReader(loginBody))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200, body: %s", rec.Code, rec.Body.String())
	}

	cookies := rec.Result().Cookies()
	var sessCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == sessionCookie {
			sessCookie = c
			break
		}
	}
	if sessCookie == nil {
		t.Fatalf("session cookie not found in login response")
	}

	// 2. Test /api/v1/me with session cookie
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.AddCookie(sessCookie)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("me status = %d, want 200, body: %s", rec.Code, rec.Body.String())
	}
	var me MeResponse
	if err := json.NewDecoder(rec.Body).Decode(&me); err != nil {
		t.Fatalf("decode me response: %v", err)
	}
	if me.Email != "admin@acme.com" || !me.IsAdmin {
		t.Errorf("unexpected me: %+v", me)
	}

	// 3. Test Personal API Token
	rawToken, tokHash, err := auth.NewAPIToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	apiTok := &gormrepo.APIToken{
		WorkspaceID: ws.ID,
		UserID:      u.ID,
		Name:        "cli",
		TokenHash:   tokHash,
		ExpiresAt:   time.Now().AddDate(1, 0, 0),
		CreatedAt:   time.Now(),
	}
	if err := deps.DB.WithContext(ctxWs).Create(apiTok).Error; err != nil {
		t.Fatalf("create api token: %v", err)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer "+rawToken)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("projects status = %d, want 200, body: %s", rec.Code, rec.Body.String())
	}
}

// TestPasswordRotationRevokesPersonalTokens is the regression test for issue 32:
// a password change, a reset, or a deactivation ends every live personal token of that user.
func TestPasswordRotationRevokesPersonalTokens(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)

	call := func(method, path, authHeader, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", authHeader)
		handler.ServeHTTP(rec, req)
		return rec
	}
	liveTokens := func(userID uint) int64 {
		var n int64
		deps.DB.WithContext(ctxWs).Model(&gormrepo.APIToken{}).
			Where("user_id = ? AND revoked_at IS NULL", userID).Count(&n)
		return n
	}

	_, adminAuth := seedToken(t, deps, ws.ID, "admin@acme.com", true)

	t.Run("self change made with a personal token revokes it", func(t *testing.T) {
		member, memberAuth := seedToken(t, deps, ws.ID, "member@acme.com", false)
		body := `{"current_password":"secret123","new_password":"newsecret456"}`
		if rec := call(http.MethodPost, "/api/v1/me/password", memberAuth, body); rec.Code != http.StatusNoContent {
			t.Fatalf("change password status = %d, want 204, body: %s", rec.Code, rec.Body.String())
		}
		if rec := call(http.MethodGet, "/api/v1/me", memberAuth, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("stale token status = %d, want 401", rec.Code)
		}
		if n := liveTokens(member.ID); n != 0 {
			t.Errorf("live tokens after self change = %d, want 0", n)
		}
	})

	t.Run("admin reset revokes the victim tokens only", func(t *testing.T) {
		victim, victimAuth := seedToken(t, deps, ws.ID, "victim@acme.com", false)
		if rec := call(http.MethodPost, "/api/v1/users/"+jsonNum(victim.ID)+"/password", adminAuth, "{}"); rec.Code != http.StatusOK {
			t.Fatalf("reset password status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}
		if rec := call(http.MethodGet, "/api/v1/me", victimAuth, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("stale token status = %d, want 401", rec.Code)
		}
		if rec := call(http.MethodGet, "/api/v1/me", adminAuth, ""); rec.Code != http.StatusOK {
			t.Errorf("admin token status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}
		if n := liveTokens(victim.ID); n != 0 {
			t.Errorf("live tokens after reset = %d, want 0", n)
		}
	})

	t.Run("deactivation revokes the victim tokens", func(t *testing.T) {
		leaver, leaverAuth := seedToken(t, deps, ws.ID, "leaver@acme.com", false)
		if rec := call(http.MethodPatch, "/api/v1/users/"+jsonNum(leaver.ID), adminAuth, `{"active":false}`); rec.Code != http.StatusOK {
			t.Fatalf("deactivate status = %d, want 200, body: %s", rec.Code, rec.Body.String())
		}
		if rec := call(http.MethodGet, "/api/v1/me", leaverAuth, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("stale token status = %d, want 401", rec.Code)
		}
		if n := liveTokens(leaver.ID); n != 0 {
			t.Errorf("live tokens after deactivation = %d, want 0", n)
		}
	})
}

func TestRobotsAndSitemap(t *testing.T) {
	handler, _ := setupTestServer(t)

	// robots
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "User-agent:") {
		t.Errorf("unexpected robots response: %d, %s", rec.Code, rec.Body.String())
	}

	// sitemap
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "urlset") {
		t.Errorf("unexpected sitemap response: %d, %s", rec.Code, rec.Body.String())
	}
}

func TestWebSPA(t *testing.T) {
	handler, _ := setupTestServer(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("SPA status = %d, want 200", rec.Code)
	}
}

func TestFullDomainOperations(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme", CreatedAt: time.Now()}
	_ = deps.DB.Create(ws)
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)

	hash, _ := auth.HashPassword("adminpass123")
	admin := &gormrepo.User{
		WorkspaceID:  ws.ID,
		Email:        "admin@acme.com",
		Name:         "Admin",
		PasswordHash: hash,
		IsAdmin:      true,
		Active:       true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	_ = deps.DB.WithContext(ctxWs).Create(admin)

	rawToken, tokHash, _ := auth.NewAPIToken()
	apiTok := &gormrepo.APIToken{
		WorkspaceID: ws.ID,
		UserID:      admin.ID,
		Name:        "token",
		TokenHash:   tokHash,
		ExpiresAt:   time.Now().AddDate(1, 0, 0),
		CreatedAt:   time.Now(),
	}
	_ = deps.DB.WithContext(ctxWs).Create(apiTok)

	authHeader := "Bearer " + rawToken

	// 1. Teams: Create & List
	createTeamJSON := `{"name":"Backend"}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/teams", strings.NewReader(createTeamJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create team status=%d: %s", rec.Code, rec.Body.String())
	}
	var teamResp teamResponse
	_ = json.NewDecoder(rec.Body).Decode(&teamResp)

	// A cell may only name a project of the planned person's teams, so the admin
	// joins the team she plans herself onto (ADR-0026).
	if err := deps.DB.WithContext(ctxWs).Create(&gormrepo.TeamMembership{
		WorkspaceID: ws.ID, TeamID: teamResp.ID, UserID: admin.ID, Role: "member", CreatedAt: time.Now(),
	}).Error; err != nil {
		t.Fatalf("join team: %v", err)
	}

	// 2. Projects: Create & List
	createProjJSON := `{"team_id":` + jsonNum(teamResp.ID) + `,"name":"API Service","color":"#00ff00"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/projects", strings.NewReader(createProjJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project status=%d: %s", rec.Code, rec.Body.String())
	}
	var projResp projectResponse
	_ = json.NewDecoder(rec.Body).Decode(&projResp)

	// 3. Plan: set a future cell and read the board back
	week := time.Now().UTC().AddDate(0, 0, 14).Truncate(24 * time.Hour)
	monday := week.AddDate(0, 0, -((int(week.Weekday()) + 6) % 7))
	planJSON := `{"user_id":` + jsonNum(admin.ID) + `,"project_id":` + jsonNum(projResp.ID) +
		`,"week_start":"` + week.Format("2006-01-02") + `","hours":12}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/plan", strings.NewReader(planJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("set plan status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/plan?from="+monday.Format("2006-01-02")+"&to="+monday.AddDate(0, 0, 7).Format("2006-01-02"), nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hours":12`) {
		t.Fatalf("get plan status=%d: %s", rec.Code, rec.Body.String())
	}

	// 3b. Plan: a project of a team the person is not in is refused, admin too.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/teams", strings.NewReader(`{"name":"Design"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create design team status=%d: %s", rec.Code, rec.Body.String())
	}
	var designTeam teamResponse
	_ = json.NewDecoder(rec.Body).Decode(&designTeam)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/projects",
		strings.NewReader(`{"team_id":`+jsonNum(designTeam.ID)+`,"name":"Billing","color":"#ff0000"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create billing project status=%d: %s", rec.Code, rec.Body.String())
	}
	var billing projectResponse
	_ = json.NewDecoder(rec.Body).Decode(&billing)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/plan", strings.NewReader(
		`{"user_id":`+jsonNum(admin.ID)+`,"project_id":`+jsonNum(billing.ID)+
			`,"week_start":"`+week.Format("2006-01-02")+`","hours":4}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "the project is not in this person's teams") {
		t.Fatalf("cross-team plan status=%d: %s", rec.Code, rec.Body.String())
	}

	// 3c. Plan: override one week's availability and read it back on the board
	availJSON := `{"user_id":` + jsonNum(admin.ID) + `,"week_start":"` + monday.Format("2006-01-02") + `","hours":20}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/plan/availability", strings.NewReader(availJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hours":20`) {
		t.Fatalf("set availability status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/plan?from="+monday.Format("2006-01-02")+"&to="+monday.AddDate(0, 0, 7).Format("2006-01-02"), nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"availability":[`) || !strings.Contains(rec.Body.String(), `"hours":20`) {
		t.Fatalf("get plan availability status=%d: %s", rec.Code, rec.Body.String())
	}

	// 4. Timer: Start, GetRunning, Stop
	startTimerJSON := `{"project_id":` + jsonNum(projResp.ID) + `,"note":"Coding"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/timer/start", strings.NewReader(startTimerJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start timer status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/timer", nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get timer status=%d: %s", rec.Code, rec.Body.String())
	}

	stopTimerJSON := `{"note":"Finished"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/timer/stop", strings.NewReader(stopTimerJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("stop timer status=%d: %s", rec.Code, rec.Body.String())
	}

	// 4. Entries: List
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/entries", nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list entries status=%d: %s", rec.Code, rec.Body.String())
	}

	// 5. Reports: Get & CSV
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/reports", nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get report status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/reports.csv", nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get report csv status=%d: %s", rec.Code, rec.Body.String())
	}

	// 6. Users: Create & List
	createUserJSON := `{"email":"dev@acme.com","name":"Developer"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/users", strings.NewReader(createUserJSON))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user status=%d: %s", rec.Code, rec.Body.String())
	}

	// 7. Audit: Query
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/audit", nil)
	req.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("query audit status=%d: %s", rec.Code, rec.Body.String())
	}

	// 8. Onboarding: Validate Slug & Start Signup
	valSlugJSON := `{"slug":"newworkspace"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/signup/validate-slug", strings.NewReader(valSlugJSON))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("validate slug status=%d: %s", rec.Code, rec.Body.String())
	}
}

func jsonNum(n uint) string {
	return strconv.FormatUint(uint64(n), 10)
}

// seedToken creates a user with an API token and returns the bearer header.
func seedToken(t *testing.T, deps *Dependencies, wsID uint, email string, admin bool) (*gormrepo.User, string) {
	t.Helper()
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), wsID)
	hash, _ := auth.HashPassword("secret123")
	u := &gormrepo.User{
		WorkspaceID:  wsID,
		Email:        email,
		Name:         email,
		PasswordHash: hash,
		IsAdmin:      admin,
		Active:       true,
	}
	if err := deps.DB.WithContext(ctxWs).Create(u).Error; err != nil {
		t.Fatalf("create user %s: %v", email, err)
	}
	raw, tokHash, _ := auth.NewAPIToken()
	tok := &gormrepo.APIToken{
		WorkspaceID: wsID,
		UserID:      u.ID,
		Name:        "token",
		TokenHash:   tokHash,
		ExpiresAt:   time.Now().AddDate(1, 0, 0),
	}
	if err := deps.DB.WithContext(ctxWs).Create(tok).Error; err != nil {
		t.Fatalf("create token for %s: %v", email, err)
	}
	return u, "Bearer " + raw
}

// TestMemberReportScope proves the trust boundary: a member asking for another
// user's or another team's report still gets only their own hours.
func TestMemberReportScope(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	admin, adminAuth := seedToken(t, deps, ws.ID, "admin@acme.com", true)
	member, memberAuth := seedToken(t, deps, ws.ID, "member@acme.com", false)

	call := func(method, path, authHeader, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", authHeader)
		handler.ServeHTTP(rec, req)
		return rec
	}

	team := teamResponse{}
	if rec := call(http.MethodPost, "/api/v1/teams", adminAuth, `{"name":"Platform"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create team status=%d: %s", rec.Code, rec.Body.String())
	} else {
		_ = json.NewDecoder(rec.Body).Decode(&team)
	}
	proj := projectResponse{}
	body := `{"team_id":` + jsonNum(team.ID) + `,"name":"API","color":"#00ff00"}`
	if rec := call(http.MethodPost, "/api/v1/projects", adminAuth, body); rec.Code != http.StatusCreated {
		t.Fatalf("create project status=%d: %s", rec.Code, rec.Body.String())
	} else {
		_ = json.NewDecoder(rec.Body).Decode(&proj)
	}

	entry := func(authHeader, note string) {
		body := `{"project_id":` + jsonNum(proj.ID) + `,"start_at":"2026-10-19T09:00:00Z","end_at":"2026-10-19T11:00:00Z","timezone":"UTC","note":"` + note + `"}`
		if rec := call(http.MethodPost, "/api/v1/entries", authHeader, body); rec.Code != http.StatusCreated {
			t.Fatalf("create entry status=%d: %s", rec.Code, rec.Body.String())
		}
	}
	entry(adminAuth, "admin work")
	entry(memberAuth, "member work")

	path := "/api/v1/reports?from=2026-10-19&to=2026-10-20&by=day&team_id=" + jsonNum(team.ID) +
		"&user_id=" + jsonNum(admin.ID)
	rec := call(http.MethodGet, path, memberAuth, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("member report status=%d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Rows         []reportRow `json:"rows"`
		TotalSeconds int64       `json:"total_seconds"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if out.TotalSeconds != 7200 {
		t.Errorf("member report total = %d, want their own 2 hours", out.TotalSeconds)
	}
	for _, row := range out.Rows {
		if row.UserID != member.ID {
			t.Errorf("member report exposed user %d", row.UserID)
		}
	}
}

func TestVacationsReducePlanCapacity(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	user, auth := seedToken(t, deps, ws.ID, "member@acme.com", false)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", auth)
		handler.ServeHTTP(rec, req)
		return rec
	}

	week := time.Now().UTC().AddDate(0, 0, 14).Truncate(24 * time.Hour)
	monday := week.AddDate(0, 0, -((int(week.Weekday()) + 6) % 7))
	friday := monday.AddDate(0, 0, 4)

	rec := call(http.MethodGet, "/api/v1/plan?from="+monday.Format(dateLayout)+"&to="+monday.AddDate(0, 0, 7).Format(dateLayout), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get plan before vacation status=%d: %s", rec.Code, rec.Body.String())
	}
	var before planBoardResponse
	if err := json.NewDecoder(rec.Body).Decode(&before); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if len(before.People) != 1 || len(before.People[0].Weeks) != 1 || before.People[0].Weeks[0].Capacity != 40 {
		t.Fatalf("capacity before vacation = %+v", before.People)
	}

	body := `{"start_date":"` + monday.Format(dateLayout) + `","end_date":"` + friday.Format(dateLayout) + `","start_hours":8,"end_hours":8,"note":"time off"}`

	rec = call(http.MethodPost, "/api/v1/vacations", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create vacation status=%d: %s", rec.Code, rec.Body.String())
	}
	var created vacationResponse
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode vacation: %v", err)
	}
	if created.UserID != user.ID || created.StartDate != monday.Format(dateLayout) || created.StartHours != 8 {
		t.Fatalf("vacation = %+v", created)
	}
	if rec := call(http.MethodPost, "/api/v1/vacations", body); rec.Code != http.StatusConflict {
		t.Fatalf("overlapping vacation status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = call(http.MethodGet, "/api/v1/vacations", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"note":"time off"`) {
		t.Fatalf("list vacations status=%d: %s", rec.Code, rec.Body.String())
	}

	rec = call(http.MethodGet, "/api/v1/plan?from="+monday.Format(dateLayout)+"&to="+monday.AddDate(0, 0, 7).Format(dateLayout), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get plan status=%d: %s", rec.Code, rec.Body.String())
	}
	var board planBoardResponse
	if err := json.NewDecoder(rec.Body).Decode(&board); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if len(board.People) != 1 || len(board.People[0].Weeks) != 1 {
		t.Fatalf("board people = %+v", board.People)
	}
	if got := board.People[0].Weeks[0]; got.VacationHours != 40 || got.Capacity != 0 {
		t.Fatalf("week = %+v, want 40 vacation hours and no capacity", got)
	}

	rec = call(http.MethodDelete, "/api/v1/vacations/"+jsonNum(created.ID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete vacation status=%d: %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "/api/v1/vacations", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("vacations after delete status=%d: %s", rec.Code, rec.Body.String())
	}
}

func TestLeadReadsTeamVacationsOnly(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	member, memberAuth := seedToken(t, deps, ws.ID, "member@acme.com", false)
	lead, leadAuth := seedToken(t, deps, ws.ID, "lead@acme.com", false)
	_, otherAuth := seedToken(t, deps, ws.ID, "other@acme.com", false)
	team := &gormrepo.Team{WorkspaceID: ws.ID, Name: "Platform"}
	if err := deps.DB.WithContext(ctxWs).Create(team).Error; err != nil {
		t.Fatalf("create team: %v", err)
	}
	for _, membership := range []gormrepo.TeamMembership{
		{WorkspaceID: ws.ID, TeamID: team.ID, UserID: member.ID, Role: "member"},
		{WorkspaceID: ws.ID, TeamID: team.ID, UserID: lead.ID, Role: "lead"},
	} {
		if err := deps.DB.WithContext(ctxWs).Create(&membership).Error; err != nil {
			t.Fatalf("create membership: %v", err)
		}
	}

	call := func(method, path, authHeader, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Authorization", authHeader)
		handler.ServeHTTP(rec, req)
		return rec
	}

	body := `{"start_date":"2026-11-09","end_date":"2026-11-10","start_hours":4,"end_hours":8,"note":"dentist"}`
	if rec := call(http.MethodPost, "/api/v1/vacations", memberAuth, body); rec.Code != http.StatusCreated {
		t.Fatalf("create vacation status=%d: %s", rec.Code, rec.Body.String())
	}

	path := "/api/v1/vacations?user_id=" + jsonNum(member.ID)
	rec := call(http.MethodGet, path, leadAuth, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"note":"dentist"`) {
		t.Fatalf("lead read status=%d: %s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodGet, path, otherAuth, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("stranger read status=%d: %s", rec.Code, rec.Body.String())
	}
	if rec := call(http.MethodGet, "/api/v1/vacations", otherAuth, ""); rec.Code != http.StatusOK {
		t.Fatalf("own list status=%d: %s", rec.Code, rec.Body.String())
	}
}

func TestMeReportsWeeklyHours(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	user, token := seedToken(t, deps, ws.ID, "part@acme.com", false)
	// The vacation form caps an edge at one working day, so a part-time week
	// must not come back as the 40-hour default.
	if err := deps.DB.WithContext(ctxWs).Model(&gormrepo.User{}).
		Where("id = ?", user.ID).Update("weekly_hours", 32).Error; err != nil {
		t.Fatalf("set weekly hours: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", token)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("me status=%d: %s", rec.Code, rec.Body.String())
	}
	var me MeResponse
	if err := json.NewDecoder(rec.Body).Decode(&me); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if me.WeeklyHours != 32 {
		t.Fatalf("me weekly_hours = %d, want 32", me.WeeklyHours)
	}
}

// A bulk summary says why each cell was skipped, so a run that wrote nothing can
// explain itself. The filled and skipped counters stay for the CLI and MCP.
func TestPlanSummaryCarriesSkipReasons(t *testing.T) {
	week := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	out := toPlanSummary(&plan.Summary{
		Filled:  2,
		Skipped: 2,
		Skips: []plan.Skip{
			{UserID: 5, ProjectID: 10, WeekStart: week, Reason: plan.SkipOccupied},
			{UserID: 5, ProjectID: 10, WeekStart: week.AddDate(0, 0, 7), Reason: plan.SkipFrozen},
		},
	})
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `"filled":2,"skipped":2,"cells":[],"skipped_detail":[{` +
		`"week_start":"2026-12-28","user_id":5,"project_id":10,"reason":"occupied"},{` +
		`"week_start":"2027-01-04","user_id":5,"project_id":10,"reason":"frozen"}]`
	if !strings.Contains(string(body), want) {
		t.Fatalf("summary = %s, want %s", body, want)
	}
}

// The board names the timezone it judges each person's weeks in, so the UI can
// tell a week that has ended from one that is still planable (issue #9).
func TestPlanBoardCarriesPersonTimezone(t *testing.T) {
	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	planner, plannerAuth := seedToken(t, deps, ws.ID, "planner@acme.com", true)
	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	if err := deps.DB.WithContext(ctxWs).Model(&gormrepo.User{}).Where("id = ?", planner.ID).
		Update("timezone", "Pacific/Kiritimati").Error; err != nil {
		t.Fatalf("set timezone: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/plan?from=2026-11-02&to=2026-11-09", nil)
	req.Header.Set("Authorization", plannerAuth)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get plan status=%d: %s", rec.Code, rec.Body.String())
	}
	var board planBoardResponse
	if err := json.NewDecoder(rec.Body).Decode(&board); err != nil {
		t.Fatalf("decode plan: %v", err)
	}
	if len(board.People) != 1 || board.People[0].Timezone != "Pacific/Kiritimati" {
		t.Fatalf("board people = %+v, want the planner's own timezone", board.People)
	}
}
