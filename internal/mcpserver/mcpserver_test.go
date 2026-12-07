package mcpserver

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
	"github.com/havspect/tstamps/internal/plan"
	"github.com/havspect/tstamps/internal/user"
)

// fakeAPI is the tool port filled by hand; each method records what the tool
// passed and answers with the field the test set.
type fakeAPI struct {
	me        *apitypes.Me
	projects  []apitypes.Project
	all       bool
	teams     []apitypes.Team
	users     []apitypes.User
	entries   []apitypes.Entry
	entryQ    apitypes.EntryQuery
	report    *apitypes.Report
	reportQ   apitypes.ReportQuery
	board     *apitypes.PlanBoard
	planQ     apitypes.PlanQuery
	cell      *apitypes.PlanCell
	cellIn    apitypes.PlanCellInput
	seed      *apitypes.PlanSummary
	seedIn    apitypes.SeedPlanInput
	repeat    *apitypes.PlanSummary
	repeatIn  apitypes.RepeatPlanInput
	started   *apitypes.Entry
	startID   uint
	startTZ   string
	startNote string
	stopped   *apitypes.Entry
	stopNote  string
	created   *apitypes.Entry
	createIn  apitypes.EntryInput
	patched   *apitypes.Entry
	patchID   uint
	patchIn   apitypes.EntryPatch
	deleted   uint
	err       error
}

func (f *fakeAPI) Me() (*apitypes.Me, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.me == nil {
		return &apitypes.Me{}, nil
	}
	return f.me, nil
}

func (f *fakeAPI) ListProjects(all bool) ([]apitypes.Project, error) {
	f.all = all
	return f.projects, f.err
}

func (f *fakeAPI) ListTeams() ([]apitypes.Team, error) { return f.teams, f.err }
func (f *fakeAPI) ListUsers() ([]apitypes.User, error) { return f.users, f.err }

func (f *fakeAPI) ListEntries(q apitypes.EntryQuery) ([]apitypes.Entry, error) {
	f.entryQ = q
	return f.entries, f.err
}

func (f *fakeAPI) Report(q apitypes.ReportQuery) (*apitypes.Report, error) {
	f.reportQ = q
	if f.err != nil {
		return nil, f.err
	}
	if f.report == nil {
		return &apitypes.Report{}, nil
	}
	return f.report, nil
}

func (f *fakeAPI) Plan(q apitypes.PlanQuery) (*apitypes.PlanBoard, error) {
	f.planQ = q
	if f.err != nil {
		return nil, f.err
	}
	if f.board == nil {
		return &apitypes.PlanBoard{}, nil
	}
	return f.board, nil
}

func (f *fakeAPI) SetPlan(in apitypes.PlanCellInput) (*apitypes.PlanCell, error) {
	f.cellIn = in
	if f.err != nil {
		return nil, f.err
	}
	if f.cell == nil {
		return &apitypes.PlanCell{}, nil
	}
	return f.cell, nil
}

func (f *fakeAPI) SeedPlan(in apitypes.SeedPlanInput) (*apitypes.PlanSummary, error) {
	f.seedIn = in
	if f.err != nil {
		return nil, f.err
	}
	if f.seed == nil {
		return &apitypes.PlanSummary{}, nil
	}
	return f.seed, nil
}

func (f *fakeAPI) RepeatPlan(in apitypes.RepeatPlanInput) (*apitypes.PlanSummary, error) {
	f.repeatIn = in
	if f.err != nil {
		return nil, f.err
	}
	if f.repeat == nil {
		return &apitypes.PlanSummary{}, nil
	}
	return f.repeat, nil
}

func (f *fakeAPI) StartTimer(projectID uint, timezone, note string) (*apitypes.Entry, error) {
	f.startID, f.startTZ, f.startNote = projectID, timezone, note
	if f.err != nil {
		return nil, f.err
	}
	if f.started == nil {
		return &apitypes.Entry{ID: 1, ProjectID: projectID}, nil
	}
	return f.started, nil
}

func (f *fakeAPI) StopTimer(note string) (*apitypes.Entry, error) {
	f.stopNote = note
	if f.err != nil {
		return nil, f.err
	}
	if f.stopped == nil {
		now := time.Now()
		return &apitypes.Entry{ID: 1, EndAt: &now, Note: note}, nil
	}
	return f.stopped, nil
}

func (f *fakeAPI) CreateEntry(in apitypes.EntryInput) (*apitypes.Entry, error) {
	f.createIn = in
	if f.err != nil {
		return nil, f.err
	}
	if f.created == nil {
		return &apitypes.Entry{ID: 2, ProjectID: in.ProjectID}, nil
	}
	return f.created, nil
}

func (f *fakeAPI) PatchEntry(id uint, p apitypes.EntryPatch) (*apitypes.Entry, error) {
	f.patchID, f.patchIn = id, p
	if f.err != nil {
		return nil, f.err
	}
	if f.patched == nil {
		return &apitypes.Entry{ID: id}, nil
	}
	return f.patched, nil
}

func (f *fakeAPI) DeleteEntry(id uint) error {
	f.deleted = id
	return f.err
}

func connectTestClient(t *testing.T, api API) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	server := NewServer(api)
	t1, t2 := sdk.NewInMemoryTransports()
	ss, err := server.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1.0"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// call runs one tool and fails the test when the protocol itself breaks, so
// each test can inspect the answer or the tool error.
func call(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

// toolError returns the text of a failed tool call.
func toolError(t *testing.T, res *sdk.CallToolResult) string {
	t.Helper()
	if !res.IsError {
		t.Fatalf("expected a tool error, got %+v", res)
	}
	raw, _ := json.Marshal(res.Content[0])
	var txt struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &txt)
	return txt.Text
}

func TestToolsCatalogueAndAnnotations(t *testing.T) {
	cs := connectTestClient(t, nil)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	wantReadOnly := map[string]bool{
		"whoami":        true,
		"list_projects": true,
		"list_teams":    true,
		"list_users":    true,
		"list_entries":  true,
		"report":        true,
		"get_plan":      true,
		"set_plan":      false,
		"seed_plan":     false,
		"repeat_plan":   false,
		"start_timer":   false,
		"stop_timer":    false,
		"add_entry":     false,
		"update_entry":  false,
		"delete_entry":  false,
	}

	got := make(map[string]bool, len(res.Tools))
	for _, tool := range res.Tools {
		if tool.Description == "" {
			t.Errorf("tool %q missing description", tool.Name)
		}
		got[tool.Name] = tool.Annotations != nil && tool.Annotations.ReadOnlyHint
	}

	for name, wantRO := range wantReadOnly {
		flag, ok := got[name]
		if !ok {
			t.Errorf("missing tool %q", name)
			continue
		}
		if flag != wantRO {
			t.Errorf("tool %q ReadOnlyHint=%v, want %v", name, flag, wantRO)
		}
	}
	if len(got) != len(wantReadOnly) {
		t.Errorf("got %d tools, want %d", len(got), len(wantReadOnly))
	}
}

// A server without a backend must fail the call rather than answer with an
// empty success: a missing adapter is a wiring bug, not an empty workspace.
func TestNoBackendFailsEveryTool(t *testing.T) {
	cs := connectTestClient(t, nil)
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"whoami", nil},
		{"report", nil},
		{"get_plan", nil},
		{"delete_entry", map[string]any{"id": 1}},
	} {
		res := call(t, cs, tc.name, tc.args)
		if text := toolError(t, res); !strings.Contains(text, "no backend") {
			t.Errorf("%s: error %q does not say the backend is missing", tc.name, text)
		}
		if res.StructuredContent != nil {
			t.Errorf("%s: a failed call carries no structured content, got %v", tc.name, res.StructuredContent)
		}
	}
}

func TestWhoami(t *testing.T) {
	api := &fakeAPI{me: &apitypes.Me{
		ID: 42, Email: "ada@example.com", Name: "Ada",
		Timezone: "Europe/London", IsAdmin: true,
		Memberships: []apitypes.Membership{{TeamID: 1, Role: "lead"}},
	}}
	cs := connectTestClient(t, api)

	res := call(t, cs, "whoami", nil)
	if res.IsError {
		t.Fatalf("whoami failed: %s", toolError(t, res))
	}
	var me apitypes.Me
	body, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(body, &me); err != nil {
		t.Fatalf("unmarshal whoami: %v, body: %s", err, body)
	}
	if me.ID != 42 || me.Email != "ada@example.com" || !me.IsAdmin {
		t.Errorf("unexpected me: %+v", me)
	}
	if len(me.Memberships) != 1 || me.Memberships[0].Role != "lead" {
		t.Errorf("unexpected memberships: %+v", me.Memberships)
	}
}

func TestListProjects(t *testing.T) {
	api := &fakeAPI{projects: []apitypes.Project{{ID: 10, TeamID: 1, Name: "Alpha", Color: "#ff0000"}}}
	cs := connectTestClient(t, api)

	res := call(t, cs, "list_projects", map[string]any{"all": true})
	if res.IsError {
		t.Fatalf("list_projects failed: %s", toolError(t, res))
	}
	if !api.all {
		t.Errorf("expected include-archived to reach the backend")
	}
}

func TestListTeamsAndUsers(t *testing.T) {
	api := &fakeAPI{
		teams: []apitypes.Team{{
			ID: 1, Name: "Dev",
			Members: []apitypes.TeamMember{{UserID: 5, Role: "lead"}},
		}},
		users: []apitypes.User{{ID: 1, Email: "user@example.com", Name: "User 1", Active: true}},
	}
	cs := connectTestClient(t, api)

	if res := call(t, cs, "list_teams", nil); res.IsError {
		t.Fatalf("list_teams failed: %s", toolError(t, res))
	}
	res := call(t, cs, "list_users", nil)
	if res.IsError {
		t.Fatalf("list_users failed: %s", toolError(t, res))
	}
	var users []apitypes.User
	body, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(body, &users); err != nil {
		t.Fatalf("unmarshal users: %v", err)
	}
	if len(users) != 1 || users[0].Email != "user@example.com" {
		t.Errorf("unexpected users: %+v", users)
	}
}

func TestEntryOperations(t *testing.T) {
	api := &fakeAPI{}
	cs := connectTestClient(t, api)

	if res := call(t, cs, "start_timer", map[string]any{"project_id": 5, "note": "working"}); res.IsError {
		t.Fatalf("start_timer failed: %s", toolError(t, res))
	}
	if api.startID != 5 || api.startNote != "working" || api.startTZ != "" {
		t.Errorf("start_timer got project=%d tz=%q note=%q", api.startID, api.startTZ, api.startNote)
	}

	if res := call(t, cs, "stop_timer", map[string]any{"note": "done"}); res.IsError {
		t.Fatalf("stop_timer failed: %s", toolError(t, res))
	}
	if api.stopNote != "done" {
		t.Errorf("stop_timer note=%q, want done", api.stopNote)
	}

	start := time.Now().Add(-time.Hour).Format(time.RFC3339)
	end := time.Now().Format(time.RFC3339)
	if res := call(t, cs, "add_entry", map[string]any{
		"project_id": 5, "start_at": start, "end_at": end, "note": "test entry",
	}); res.IsError {
		t.Fatalf("add_entry failed: %s", toolError(t, res))
	}
	if api.createIn.ProjectID != 5 || api.createIn.Note != "test entry" {
		t.Errorf("add_entry got %+v", api.createIn)
	}

	if res := call(t, cs, "update_entry", map[string]any{"id": 10, "note": "updated"}); res.IsError {
		t.Fatalf("update_entry failed: %s", toolError(t, res))
	}
	if api.patchID != 10 || api.patchIn.Note == nil || *api.patchIn.Note != "updated" {
		t.Errorf("update_entry got id=%d patch=%+v", api.patchID, api.patchIn)
	}

	if res := call(t, cs, "delete_entry", map[string]any{"id": 10}); res.IsError {
		t.Fatalf("delete_entry failed: %s", toolError(t, res))
	}
	if api.deleted != 10 {
		t.Errorf("delete_entry ID=%d, want 10", api.deleted)
	}

	if res := call(t, cs, "list_entries", map[string]any{
		"from": "2026-10-01", "to": "2026-10-07", "project_id": 5,
	}); res.IsError {
		t.Fatalf("list_entries failed: %s", toolError(t, res))
	}
	if api.entryQ.ProjectID != 5 || api.entryQ.From != "2026-10-01" || api.entryQ.To != "2026-10-07" {
		t.Errorf("list_entries query = %+v", api.entryQ)
	}
}

// A listing without dates leaves them empty and the backend defaults the week:
// the tool must not invent a range of its own.
func TestListEntriesWithoutDatesAsksForTheDefaultWeek(t *testing.T) {
	api := &fakeAPI{}
	cs := connectTestClient(t, api)

	if res := call(t, cs, "list_entries", nil); res.IsError {
		t.Fatalf("list_entries failed: %s", toolError(t, res))
	}
	if api.entryQ.From != "" || api.entryQ.To != "" {
		t.Errorf("list_entries invented a range: %+v", api.entryQ)
	}
}

func TestReportTool(t *testing.T) {
	api := &fakeAPI{report: &apitypes.Report{
		Rows:         []apitypes.ReportRow{{Bucket: "2026-W42", UserID: 1, User: "Ada", Seconds: 3600}},
		TotalSeconds: 3600,
	}}
	cs := connectTestClient(t, api)

	res := call(t, cs, "report", map[string]any{"from": "2026-10-01", "to": "2026-10-07", "by": "day"})
	if res.IsError {
		t.Fatalf("report failed: %s", toolError(t, res))
	}
	if api.reportQ.By != "day" || api.reportQ.From != "2026-10-01" || api.reportQ.To != "2026-10-07" {
		t.Errorf("report query = %+v", api.reportQ)
	}
	var body apitypes.Report
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if body.TotalSeconds != 3600 {
		t.Errorf("report total = %d, want 3600", body.TotalSeconds)
	}
}

// The plan tools answer from the backend, not from a missing adapter: the four
// of them pass their arguments through and return what came back.
func TestPlanTools(t *testing.T) {
	api := &fakeAPI{
		board: &apitypes.PlanBoard{
			Weeks:  []string{"2026-12-07"},
			People: []apitypes.PlanPerson{{UserID: 7, User: "Ada", WeeklyHours: 40}},
			Cells:  []apitypes.PlanCell{{UserID: 7, ProjectID: 3, Project: "Timeline", WeekStart: "2026-12-07", Hours: 20}},
		},
		cell:   &apitypes.PlanCell{UserID: 7, ProjectID: 3, WeekStart: "2026-12-07", Hours: 20},
		seed:   &apitypes.PlanSummary{Filled: 2, Skipped: 1},
		repeat: &apitypes.PlanSummary{Filled: 3},
	}
	cs := connectTestClient(t, api)

	res := call(t, cs, "get_plan", map[string]any{
		"from": "2026-12-01", "to": "2027-01-01", "team_id": 2, "user_id": 7,
	})
	if res.IsError {
		t.Fatalf("get_plan failed: %s", toolError(t, res))
	}
	if api.planQ.From != "2026-12-01" || api.planQ.To != "2027-01-01" || api.planQ.TeamID != 2 || api.planQ.UserID != 7 {
		t.Errorf("get_plan query = %+v", api.planQ)
	}
	var board apitypes.PlanBoard
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &board); err != nil {
		t.Fatalf("unmarshal board: %v", err)
	}
	if len(board.Cells) != 1 || board.Cells[0].Hours != 20 {
		t.Errorf("get_plan board = %+v", board)
	}

	if res := call(t, cs, "set_plan", map[string]any{
		"user_id": 7, "project_id": 3, "week_start": "2026-12-09", "hours": 20,
	}); res.IsError {
		t.Fatalf("set_plan failed: %s", toolError(t, res))
	}
	if api.cellIn.WeekStart != "2026-12-09" || api.cellIn.Hours != 20 {
		t.Errorf("set_plan input = %+v", api.cellIn)
	}

	if res := call(t, cs, "seed_plan", map[string]any{
		"from_month": "2026-11", "into_month": "2026-12", "dry_run": true,
	}); res.IsError {
		t.Fatalf("seed_plan failed: %s", toolError(t, res))
	}
	if api.seedIn.FromMonth != "2026-11" || !api.seedIn.DryRun {
		t.Errorf("seed_plan input = %+v", api.seedIn)
	}

	if res := call(t, cs, "repeat_plan", map[string]any{
		"week_start": "2026-12-07", "weeks": 4,
	}); res.IsError {
		t.Fatalf("repeat_plan failed: %s", toolError(t, res))
	}
	if api.repeatIn.Weeks != 4 || api.repeatIn.WeekStart != "2026-12-07" {
		t.Errorf("repeat_plan input = %+v", api.repeatIn)
	}
}

// The tool passes the dates through, so the module that owns the default
// answers it once for every transport.
func TestGetPlanLeavesTheDefaultToTheBackend(t *testing.T) {
	api := &fakeAPI{}
	cs := connectTestClient(t, api)

	if res := call(t, cs, "get_plan", nil); res.IsError {
		t.Fatalf("get_plan failed: %s", toolError(t, res))
	}
	if api.planQ.From != "" || api.planQ.To != "" {
		t.Errorf("get_plan query = %+v, want no dates", api.planQ)
	}
}

func TestRepeatPlanRejectsWeekBounds(t *testing.T) {
	api := &fakeAPI{}
	cs := connectTestClient(t, api)

	for _, weeks := range []int{0, plan.MaxRepeatWeeks + 1} {
		res := call(t, cs, "repeat_plan", map[string]any{"week_start": "2026-11-02", "weeks": weeks})
		if text := toolError(t, res); !strings.Contains(text, "weeks must be between 1 and 52") {
			t.Errorf("%d weeks: text = %q", weeks, text)
		}
	}
	if api.repeatIn.Weeks != 0 {
		t.Errorf("rejected bounds still reached the backend: %+v", api.repeatIn)
	}
}

func TestNewHandler(t *testing.T) {
	handler := NewHandler(Services{})
	if handler == nil {
		t.Fatalf("expected non-nil handler")
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	handler.ServeHTTP(rec, req)
	// Streamable HTTP handler answers or requires a session
	if rec.Code == 0 {
		t.Errorf("handler did not write response")
	}
}

// The HTTP transport answers the plan tools from the workspace services: the
// request-scoped adapter must see the same catalogue and the same answers.
func TestHandlerServesPlanTools(t *testing.T) {
	week := time.Date(2030, 1, 7, 0, 0, 0, 0, time.UTC)
	users := &mockUsers{profile: &user.Profile{User: user.User{ID: 1, Email: "ada@example.com", Timezone: "UTC"}}}
	plans := &mockPlans{board: &plan.Board{
		Weeks: []time.Time{week},
		Cells: []plan.Cell{{UserID: 1, ProjectID: 3, Project: "Timeline", WeekStart: week, Hours: 8}},
	}}

	srv := httptest.NewServer(NewHandler(Services{Users: users, Plans: plans}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1.0"}, nil).
		Connect(ctx, &sdk.StreamableClientTransport{Endpoint: srv.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res := call(t, cs, "get_plan", map[string]any{"from": "2030-01-01", "to": "2030-02-01"})
	if res.IsError {
		t.Fatalf("get_plan failed: %s", toolError(t, res))
	}
	var board apitypes.PlanBoard
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &board); err != nil {
		t.Fatalf("unmarshal board: %v", err)
	}
	if len(board.Cells) != 1 || board.Cells[0].Hours != 8 || board.Cells[0].Project != "Timeline" {
		t.Errorf("board = %+v, want the planned cell", board)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func TestHandlerAcceptsProxiedPublicHostOnLoopback(t *testing.T) {
	users := &mockUsers{profile: &user.Profile{User: user.User{ID: 1, Email: "ada@example.com", Timezone: "UTC"}}}
	srv := httptest.NewServer(NewHandler(Services{Users: users}))
	defer srv.Close()

	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			clone := r.Clone(r.Context())
			clone.Host = "time.example.com"
			clone.Header.Set("X-Forwarded-Proto", "https")
			return http.DefaultTransport.RoundTrip(clone)
		}),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "1.0"}, nil).
		Connect(ctx, &sdk.StreamableClientTransport{
			Endpoint:             srv.URL,
			HTTPClient:           httpClient,
			DisableStandaloneSSE: true,
		}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res := call(t, cs, "whoami", nil)
	if res.IsError {
		t.Fatalf("whoami failed: %s", toolError(t, res))
	}
	var me apitypes.Me
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &me); err != nil {
		t.Fatalf("unmarshal whoami: %v", err)
	}
	if me.ID != 1 || me.Email != "ada@example.com" {
		t.Errorf("whoami = %+v, want user 1 ada@example.com", me)
	}
}
