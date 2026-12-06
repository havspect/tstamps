package mcpserver

import (
	"context"
	"testing"
	"time"

	"github.com/havspect/tstamps/internal/apitypes"
	"github.com/havspect/tstamps/internal/entry"
	"github.com/havspect/tstamps/internal/plan"
	"github.com/havspect/tstamps/internal/project"
	"github.com/havspect/tstamps/internal/report"
	"github.com/havspect/tstamps/internal/team"
	"github.com/havspect/tstamps/internal/user"
)

type mockUsers struct {
	profile *user.Profile
	users   []user.User
	err     error
}

func (m *mockUsers) GetProfile(context.Context) (*user.Profile, error) {
	return m.profile, m.err
}

func (m *mockUsers) ListUsers(context.Context) ([]user.User, error) { return m.users, m.err }

type mockProjects struct {
	projects []project.Project
	all      bool
}

func (m *mockProjects) ListProjects(_ context.Context, includeArchived bool) ([]project.Project, error) {
	m.all = includeArchived
	return m.projects, nil
}

type mockTeams struct {
	teams []team.TeamWithMembers
}

func (m *mockTeams) ListTeams(context.Context, bool) ([]team.TeamWithMembers, error) {
	return m.teams, nil
}

type mockEntries struct {
	entries  []entry.Entry
	filter   entry.ListFilter
	started  *entry.Entry
	startTZ  string
	startID  uint
	note     *string
	created  *entry.Entry
	createTZ string
	patched  *entry.Entry
	patchID  uint
	deleted  uint
}

func (m *mockEntries) ListEntries(_ context.Context, filter entry.ListFilter) ([]entry.Entry, error) {
	m.filter = filter
	return m.entries, nil
}

func (m *mockEntries) StartTimer(_ context.Context, projectID uint, tz, _ string) (*entry.Entry, error) {
	m.startID, m.startTZ = projectID, tz
	if m.started != nil {
		return m.started, nil
	}
	return &entry.Entry{ID: 1, ProjectID: projectID, Timezone: tz}, nil
}

func (m *mockEntries) StopTimer(_ context.Context, note *string) (*entry.Entry, error) {
	m.note = note
	now := time.Now()
	return &entry.Entry{ID: 1, EndAt: &now}, nil
}

func (m *mockEntries) LogEntry(_ context.Context, projectID uint, start, end time.Time, tz, note string) (*entry.Entry, error) {
	m.createTZ = tz
	if m.created != nil {
		return m.created, nil
	}
	return &entry.Entry{ID: 2, ProjectID: projectID, StartAt: start, EndAt: &end, Timezone: tz, Note: note}, nil
}

func (m *mockEntries) PatchEntry(_ context.Context, id uint, _ *uint, _ *time.Time, _ *time.Time, _ *string, _ *string) (*entry.Entry, error) {
	m.patchID = id
	if m.patched != nil {
		return m.patched, nil
	}
	return &entry.Entry{ID: id}, nil
}

func (m *mockEntries) DeleteEntry(_ context.Context, id uint) error {
	m.deleted = id
	return nil
}

type mockReports struct {
	r      *report.Report
	filter report.Filter
}

func (m *mockReports) GenerateReport(_ context.Context, filter report.Filter) (*report.Report, error) {
	m.filter = filter
	return m.r, nil
}

type mockPlans struct {
	board    *plan.Board
	filter   plan.Filter
	cell     *plan.Plan
	cellArgs struct {
		userID, projectID uint
		week              time.Time
		hours             int
	}
	summary  *plan.Summary
	seedIn   plan.SeedInput
	repeatIn plan.RepeatInput
}

func (m *mockPlans) List(_ context.Context, filter plan.Filter) (*plan.Board, error) {
	m.filter = filter
	return m.board, nil
}

func (m *mockPlans) Set(_ context.Context, userID, projectID uint, weekStart time.Time, hours int) (*plan.Plan, error) {
	m.cellArgs.userID, m.cellArgs.projectID, m.cellArgs.week, m.cellArgs.hours = userID, projectID, weekStart, hours
	return m.cell, nil
}

func (m *mockPlans) Seed(_ context.Context, in plan.SeedInput) (*plan.Summary, error) {
	m.seedIn = in
	return m.summary, nil
}

func (m *mockPlans) Repeat(_ context.Context, in plan.RepeatInput) (*plan.Summary, error) {
	m.repeatIn = in
	return m.summary, nil
}

// servicesWith returns the in-process adapter over the mocks, so each test only
// sets the service it exercises.
func servicesWith() (*servicesAPI, *mockUsers, *mockProjects, *mockTeams, *mockEntries, *mockReports, *mockPlans) {
	users := &mockUsers{}
	projects := &mockProjects{}
	teams := &mockTeams{}
	entries := &mockEntries{}
	reports := &mockReports{}
	plans := &mockPlans{}
	api := newServicesAPI(context.Background(), Services{
		Users: users, Projects: projects, Teams: teams,
		Entries: entries, Reports: reports, Plans: plans,
	})
	return api.(*servicesAPI), users, projects, teams, entries, reports, plans
}

func TestServicesAPIIdentity(t *testing.T) {
	api, users, projects, teams, _, _, _ := servicesWith()
	users.profile = &user.Profile{
		User: user.User{
			ID: 42, Email: "ada@example.com", Name: "Ada",
			Timezone: "Europe/London", IsAdmin: true, MustChangePassword: true,
		},
		LedTeamIDs: []uint{3, 4},
	}
	users.users = []user.User{{ID: 1, Email: "user@example.com", Name: "User 1", Active: true}}
	projects.projects = []project.Project{{ID: 10, TeamID: 1, Name: "Alpha", Color: "#ff0000"}}
	teams.teams = []team.TeamWithMembers{{
		Team:    team.Team{ID: 3, Name: "Platform"},
		Members: []team.Membership{{TeamID: 3, UserID: 5, Role: "lead"}},
	}}

	me, err := api.Me()
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if me.ID != 42 || me.Email != "ada@example.com" || !me.IsAdmin || !me.MustChangePassword {
		t.Errorf("Me = %+v", me)
	}
	if len(me.Memberships) != 2 || me.Memberships[0] != (apitypes.Membership{TeamID: 3, Role: "lead"}) {
		t.Errorf("Memberships = %+v", me.Memberships)
	}

	if _, err := api.ListProjects(true); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if !projects.all {
		t.Errorf("ListProjects did not pass include-archived")
	}

	gotTeams, err := api.ListTeams()
	if err != nil {
		t.Fatalf("ListTeams: %v", err)
	}
	if len(gotTeams) != 1 || gotTeams[0].Name != "Platform" || gotTeams[0].Members[0].UserID != 5 {
		t.Errorf("ListTeams = %+v", gotTeams)
	}

	gotUsers, err := api.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(gotUsers) != 1 || !gotUsers[0].Active {
		t.Errorf("ListUsers = %+v", gotUsers)
	}
}

func TestServicesAPIListEntries(t *testing.T) {
	api, _, _, _, entries, _, _ := servicesWith()
	entries.entries = []entry.Entry{{ID: 1, ProjectID: 3, Timezone: "Europe/London", Note: "work"}}

	got, err := api.ListEntries(apitypes.EntryQuery{From: "2026-10-01", To: "2026-10-08", ProjectID: 3})
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if entries.filter.From == nil || entries.filter.From.Format(dateLayout) != "2026-10-01" {
		t.Errorf("filter from = %v", entries.filter.From)
	}
	if entries.filter.To == nil || entries.filter.To.Format(dateLayout) != "2026-10-08" {
		t.Errorf("filter to = %v", entries.filter.To)
	}
	if len(got) != 1 || got[0].Note != "work" || got[0].ProjectID != 3 {
		t.Errorf("entries = %+v", got)
	}
}

// A listing without dates covers the caller's current ISO week, the range the
// REST listing defaults to; it must never read every entry ever logged.
func TestServicesAPIListEntriesDefaultsToThisWeek(t *testing.T) {
	api, users, _, _, entries, _, _ := servicesWith()
	users.profile = &user.Profile{
		User:       user.User{ID: 1, Timezone: "Pacific/Kiritimati"},
		LedTeamIDs: nil,
	}

	before := time.Now()
	if _, err := api.ListEntries(apitypes.EntryQuery{}); err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	after := time.Now()
	from, to := entries.filter.From, entries.filter.To
	if from == nil || to == nil {
		t.Fatalf("default range missing: from=%v to=%v", from, to)
	}
	if to.Sub(*from) != 7*24*time.Hour {
		t.Errorf("default range = %s to %s, want one week", from, to)
	}
	wantFromA, wantToA := entry.CurrentWeek(before, "Pacific/Kiritimati")
	wantFromB, wantToB := entry.CurrentWeek(after, "Pacific/Kiritimati")
	if (!from.Equal(wantFromA) || !to.Equal(wantToA)) && (!from.Equal(wantFromB) || !to.Equal(wantToB)) {
		t.Errorf("default range = %s to %s, want caller week %s to %s", from, to, wantFromA, wantToA)
	}
}

// A board the caller did not date covers the month after this one in the
// caller's own zone, the range the REST board defaults to.
func TestServicesAPIPlanDefaultsToCallersMonth(t *testing.T) {
	api, users, _, _, _, _, plans := servicesWith()
	users.profile = &user.Profile{User: user.User{ID: 1, Timezone: "Pacific/Kiritimati"}}
	plans.board = &plan.Board{}

	before := time.Now()
	if _, err := api.Plan(apitypes.PlanQuery{}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	after := time.Now()
	wantFromA, wantToA := plan.DefaultRange(before, "Pacific/Kiritimati")
	wantFromB, wantToB := plan.DefaultRange(after, "Pacific/Kiritimati")
	from, to := plans.filter.From, plans.filter.To
	if (!from.Equal(wantFromA) || !to.Equal(wantToA)) && (!from.Equal(wantFromB) || !to.Equal(wantToB)) {
		t.Errorf("default range = %s to %s, want caller month %s to %s", from, to, wantFromA, wantToA)
	}
}

func TestServicesAPIListEntriesRejectsHalfARange(t *testing.T) {
	api, _, _, _, _, _, _ := servicesWith()
	if _, err := api.ListEntries(apitypes.EntryQuery{From: "2026-10-01"}); err == nil {
		t.Fatalf("expected an error for a lone from date")
	}
	if _, err := api.ListEntries(apitypes.EntryQuery{From: "2026-10-08", To: "2026-10-01"}); err == nil {
		t.Fatalf("expected an error for a backwards range")
	}
}

// Entry writes reach the service in the caller's zone when the tool names none.
func TestServicesAPIEntryWrites(t *testing.T) {
	api, users, _, _, entries, _, _ := servicesWith()
	users.profile = &user.Profile{User: user.User{ID: 1, Timezone: "America/New_York"}}

	if _, err := api.StartTimer(5, "", "working"); err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	if entries.startID != 5 || entries.startTZ != "America/New_York" {
		t.Errorf("StartTimer got id=%d tz=%q", entries.startID, entries.startTZ)
	}
	if _, err := api.StartTimer(5, "Australia/Sydney", ""); err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	if entries.startTZ != "Australia/Sydney" {
		t.Errorf("StartTimer overrode the given zone: %q", entries.startTZ)
	}

	if _, err := api.CreateEntry(apitypes.EntryInput{ProjectID: 5, StartAt: time.Now(), EndAt: time.Now()}); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	if entries.createTZ != "America/New_York" {
		t.Errorf("CreateEntry tz = %q, want the caller's zone", entries.createTZ)
	}

	if _, err := api.StopTimer(""); err != nil {
		t.Fatalf("StopTimer: %v", err)
	}
	if entries.note != nil {
		t.Errorf("StopTimer passed an empty note: %q", *entries.note)
	}

	if _, err := api.PatchEntry(9, apitypes.EntryPatch{}); err != nil {
		t.Fatalf("PatchEntry: %v", err)
	}
	if entries.patchID != 9 {
		t.Errorf("PatchEntry id = %d", entries.patchID)
	}

	if err := api.DeleteEntry(11); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	if entries.deleted != 11 {
		t.Errorf("DeleteEntry id = %d", entries.deleted)
	}
}

func TestServicesAPIReport(t *testing.T) {
	api, _, _, _, _, reports, _ := servicesWith()
	reports.r = &report.Report{
		Rows:         []report.Row{{Bucket: "2026-W42", UserID: 1, User: "Ada", Email: "ada@example.com", Team: "Platform", Project: "Timeline", Seconds: 3600}},
		TotalSeconds: 3600,
	}

	got, err := api.Report(apitypes.ReportQuery{From: "2026-10-12", To: "2026-10-19", By: "week", TeamID: 2})
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if reports.filter.By != "week" || reports.filter.TeamID != 2 || reports.filter.From.Format(dateLayout) != "2026-10-12" {
		t.Errorf("report filter = %+v", reports.filter)
	}
	if got.TotalSeconds != 3600 || len(got.Rows) != 1 || got.Rows[0].Project != "Timeline" {
		t.Errorf("report = %+v", got)
	}
}

func TestServicesAPIPlan(t *testing.T) {
	api, _, _, _, _, _, plans := servicesWith()
	week := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	plans.board = &plan.Board{
		Weeks:  []time.Time{week},
		People: []plan.Person{{UserID: 7, Name: "Ada", Email: "ada@example.com", WeeklyHours: 40, Active: true, Teams: []plan.TeamRef{{ID: 2, Name: "Platform"}}}},
		Cells:  []plan.Cell{{UserID: 7, ProjectID: 3, Project: "Timeline", WeekStart: week, Hours: 20}},
		Other:  []plan.OtherHours{{UserID: 7, WeekStart: week, Hours: 4}},
		PersonWeeks: []plan.PersonWeek{
			{UserID: 7, WeekStart: week, Capacity: 32, VacationHours: 8},
		},
	}
	plans.cell = &plan.Plan{UserID: 7, ProjectID: 3, WeekStart: week, Hours: 20}
	plans.summary = &plan.Summary{
		Filled: 1, Skipped: 2,
		Cells: []plan.Cell{{UserID: 7, ProjectID: 3, WeekStart: week, Hours: 20}},
	}

	board, err := api.Plan(apitypes.PlanQuery{From: "2026-12-01", To: "2027-01-01", TeamID: 2})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plans.filter.From.Format(dateLayout) != "2026-12-01" || plans.filter.TeamID != 2 {
		t.Errorf("plan filter = %+v", plans.filter)
	}
	if len(board.Weeks) != 1 || board.Weeks[0] != "2026-12-07" {
		t.Errorf("board weeks = %+v", board.Weeks)
	}
	if len(board.People) != 1 || board.People[0].Teams[0] != "Platform" || board.People[0].Deactivated {
		t.Errorf("board people = %+v", board.People)
	}
	if len(board.People[0].Weeks) != 1 || board.People[0].Weeks[0].Capacity != 32 || board.People[0].Weeks[0].VacationHours != 8 {
		t.Errorf("board person weeks = %+v", board.People[0].Weeks)
	}
	if len(board.Cells) != 1 || board.Cells[0].WeekStart != "2026-12-07" || board.Cells[0].Hours != 20 {
		t.Errorf("board cells = %+v", board.Cells)
	}
	if len(board.Other) != 1 || board.Other[0].Hours != 4 {
		t.Errorf("board other = %+v", board.Other)
	}

	cell, err := api.SetPlan(apitypes.PlanCellInput{UserID: 7, ProjectID: 3, WeekStart: "2026-12-09", Hours: 20})
	if err != nil {
		t.Fatalf("SetPlan: %v", err)
	}
	if plans.cellArgs.week.Format(dateLayout) != "2026-12-09" || plans.cellArgs.hours != 20 || plans.cellArgs.projectID != 3 {
		t.Errorf("SetPlan args = %+v", plans.cellArgs)
	}
	if cell.WeekStart != "2026-12-07" || cell.Hours != 20 {
		t.Errorf("SetPlan cell = %+v", cell)
	}

	sum, err := api.SeedPlan(apitypes.SeedPlanInput{FromMonth: "2026-11", IntoMonth: "2026-12", TeamID: 2, DryRun: true})
	if err != nil {
		t.Fatalf("SeedPlan: %v", err)
	}
	if plans.seedIn.FromMonth != "2026-11" || plans.seedIn.IntoMonth != "2026-12" || !plans.seedIn.DryRun {
		t.Errorf("SeedPlan input = %+v", plans.seedIn)
	}
	if sum.Filled != 1 || sum.Skipped != 2 || sum.Cells[0].WeekStart != "2026-12-07" {
		t.Errorf("SeedPlan summary = %+v", sum)
	}

	if _, err := api.RepeatPlan(apitypes.RepeatPlanInput{WeekStart: "2026-12-07", Weeks: 4, TeamID: 2}); err != nil {
		t.Fatalf("RepeatPlan: %v", err)
	}
	if plans.repeatIn.Weeks != 4 || plans.repeatIn.WeekStart.Format(dateLayout) != "2026-12-07" || plans.repeatIn.TeamID != 2 {
		t.Errorf("RepeatPlan input = %+v", plans.repeatIn)
	}
}

func TestServicesAPIRejectsBadDates(t *testing.T) {
	api, _, _, _, _, _, _ := servicesWith()

	if _, err := api.Report(apitypes.ReportQuery{From: "nope", To: "2026-10-01"}); err == nil {
		t.Errorf("Report accepted a bad date")
	}
	if _, err := api.Plan(apitypes.PlanQuery{From: "2026-10-01", To: "2026-09-01"}); err == nil {
		t.Errorf("Plan accepted a backwards range")
	}
	if _, err := api.SetPlan(apitypes.PlanCellInput{WeekStart: "nope"}); err == nil {
		t.Errorf("SetPlan accepted a bad week start")
	}
}
