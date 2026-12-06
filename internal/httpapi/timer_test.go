package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

func seedTimerProject(t *testing.T) (http.Handler, *Dependencies, string, uint) {
	t.Helper()

	handler, deps := setupTestServer(t)

	ws := &gormrepo.Workspace{Slug: "acme"}
	if err := deps.DB.Create(ws).Error; err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	_, adminAuth := seedToken(t, deps, ws.ID, "admin@acme.com", true)

	ctxWs := gormrepo.WithWorkspaceID(context.Background(), ws.ID)
	team := &gormrepo.Team{WorkspaceID: ws.ID, Name: "Platform"}
	if err := deps.DB.WithContext(ctxWs).Create(team).Error; err != nil {
		t.Fatalf("create team: %v", err)
	}
	proj := &gormrepo.Project{WorkspaceID: ws.ID, TeamID: team.ID, Name: "Timeline"}
	if err := deps.DB.WithContext(ctxWs).Create(proj).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}

	return handler, deps, adminAuth, proj.ID
}

func TestTimerStartConflictIncludesRunningEntry(t *testing.T) {
	handler, _, authHeader, projectID := seedTimerProject(t)

	start := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/timer/start", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", authHeader)
		handler.ServeHTTP(rec, req)
		return rec
	}

	firstRec := start(`{"project_id":` + jsonNum(projectID) + `,"timezone":"Europe/Berlin","note":"Coding"}`)
	if firstRec.Code != http.StatusCreated {
		t.Fatalf("first start status = %d, want 201: %s", firstRec.Code, firstRec.Body.String())
	}
	var first entryResponse
	if err := json.Unmarshal(firstRec.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode first entry: %v", err)
	}

	conflictRec := start(`{"project_id":` + jsonNum(projectID) + `,"timezone":"UTC","note":"Second"}`)
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("second start status = %d, want 409: %s", conflictRec.Code, conflictRec.Body.String())
	}
	if ct := conflictRec.Header().Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}

	var problem timerConflict
	if err := json.Unmarshal(conflictRec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode conflict body: %v (body: %s)", err, conflictRec.Body.String())
	}
	if problem.Type != urnTimerAlreadyRunning {
		t.Errorf("type = %q, want %q", problem.Type, urnTimerAlreadyRunning)
	}
	if problem.Title != "Conflict" {
		t.Errorf("title = %q, want Conflict", problem.Title)
	}
	if problem.Status != http.StatusConflict {
		t.Errorf("status = %d, want 409", problem.Status)
	}
	if problem.Detail != "an entry is already running" {
		t.Errorf("detail = %q, want %q", problem.Detail, "an entry is already running")
	}
	if problem.RunningEntry == nil {
		t.Fatalf("running_entry = nil, want %+v", first)
	}
	got := problem.RunningEntry
	if got.ID != first.ID || got.UserID != first.UserID || got.ProjectID != first.ProjectID ||
		!got.StartAt.Equal(first.StartAt) || got.EndAt != nil ||
		got.Timezone != first.Timezone || got.Note != first.Note {
		t.Errorf("running_entry = %+v, want %+v", got, first)
	}
}

func TestTimerStartOverlapOmitsRunningEntry(t *testing.T) {
	handler, deps, authHeader, projectID := seedTimerProject(t)

	now := deps.Clock.Now()
	entryBody, err := json.Marshal(map[string]any{
		"project_id": projectID,
		"start_at":   now.Add(-30 * time.Minute),
		"end_at":     now.Add(2 * time.Minute),
		"timezone":   "UTC",
		"note":       "Covering now",
	})
	if err != nil {
		t.Fatalf("marshal entry: %v", err)
	}
	createRec := httptest.NewRecorder()
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/entries", strings.NewReader(string(entryBody)))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create entry status = %d, want 201: %s", createRec.Code, createRec.Body.String())
	}

	startRec := httptest.NewRecorder()
	startReq := httptest.NewRequest(http.MethodPost, "/api/v1/timer/start", strings.NewReader(`{"project_id":`+jsonNum(projectID)+`}`))
	startReq.Header.Set("Content-Type", "application/json")
	startReq.Header.Set("Authorization", authHeader)
	handler.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusConflict {
		t.Fatalf("start status = %d, want 409: %s", startRec.Code, startRec.Body.String())
	}

	raw := startRec.Body.String()
	var problem struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(startRec.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode overlap body: %v", err)
	}
	if problem.Type != urnEntryOverlap {
		t.Errorf("type = %q, want %q (body: %s)", problem.Type, urnEntryOverlap, raw)
	}
	if strings.Contains(raw, "running_entry") {
		t.Errorf("overlap 409 unexpectedly contains running_entry: %s", raw)
	}
}

func TestOpenAPITimerStartConflictSchema(t *testing.T) {
	spec, err := Spec()
	if err != nil {
		t.Fatalf("Spec() error: %v", err)
	}

	var doc struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatalf("decode openapi: %v", err)
	}

	conflictSchema := string(doc.Components.Schemas["TimerConflict"])
	if !strings.Contains(conflictSchema, `"running_entry"`) {
		t.Errorf("components.schemas.TimerConflict = %s, want running_entry property", conflictSchema)
	}

	startOp := string(doc.Paths[apiPrefix+"/timer/start"][strings.ToLower(http.MethodPost)])
	if !strings.Contains(startOp, `"409"`) || !strings.Contains(startOp, "TimerConflict") {
		t.Errorf("POST /timer/start OpenAPI operation = %s, want 409 referencing TimerConflict", startOp)
	}
}
