package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/havspect/tstamps/internal/apitypes"
	"github.com/havspect/tstamps/internal/entry"
	"github.com/havspect/tstamps/internal/plan"
	"github.com/havspect/tstamps/internal/project"
	"github.com/havspect/tstamps/internal/report"
	"github.com/havspect/tstamps/internal/team"
	"github.com/havspect/tstamps/internal/user"
)

// UserService defines the user domain operations needed by MCP tools.
type UserService interface {
	GetProfile(ctx context.Context) (*user.Profile, error)
	ListUsers(ctx context.Context) ([]user.User, error)
}

// ProjectService defines the project domain operations needed by MCP tools.
type ProjectService interface {
	ListProjects(ctx context.Context, includeArchived bool) ([]project.Project, error)
}

// TeamService defines the team domain operations needed by MCP tools.
type TeamService interface {
	ListTeams(ctx context.Context, includeArchived bool) ([]team.TeamWithMembers, error)
}

// EntryService defines the entry domain operations needed by MCP tools.
type EntryService interface {
	ListEntries(ctx context.Context, filter entry.ListFilter) ([]entry.Entry, error)
	StartTimer(ctx context.Context, projectID uint, tz, note string) (*entry.Entry, error)
	StopTimer(ctx context.Context, note *string) (*entry.Entry, error)
	LogEntry(ctx context.Context, projectID uint, start, end time.Time, tz, note string) (*entry.Entry, error)
	PatchEntry(ctx context.Context, id uint, projectID *uint, start, end *time.Time, timezone *string, note *string) (*entry.Entry, error)
	DeleteEntry(ctx context.Context, id uint) error
}

// ReportService defines the report domain operations needed by MCP tools.
type ReportService interface {
	GenerateReport(ctx context.Context, filter report.Filter) (*report.Report, error)
}

// PlanService defines the plan domain operations needed by MCP tools.
type PlanService interface {
	List(ctx context.Context, filter plan.Filter) (*plan.Board, error)
	Set(ctx context.Context, userID, projectID uint, weekStart time.Time, hours int) (*plan.Plan, error)
	Seed(ctx context.Context, in plan.SeedInput) (*plan.Summary, error)
	Repeat(ctx context.Context, in plan.RepeatInput) (*plan.Summary, error)
}

// Services are the workspace's feature services: the in-process backend of the
// tools, used when the server answers `/w/{slug}/mcp` itself. All six are
// required; the adapter has no fallback for a missing one.
type Services struct {
	Users    UserService
	Projects ProjectService
	Teams    TeamService
	Entries  EntryService
	Reports  ReportService
	Plans    PlanService
}

// servicesAPI answers the tools from the feature services, in the shapes the
// REST API exchanges. ctx carries the workspace and the authenticated caller,
// so one instance serves one request.
type servicesAPI struct {
	ctx context.Context
	svc Services
}

func newServicesAPI(ctx context.Context, svc Services) API {
	return &servicesAPI{ctx: ctx, svc: svc}
}

func (a *servicesAPI) Me() (*apitypes.Me, error) {
	prof, err := a.svc.Users.GetProfile(a.ctx)
	if err != nil {
		return nil, err
	}
	memberships := make([]apitypes.Membership, 0, len(prof.LedTeamIDs))
	for _, id := range prof.LedTeamIDs {
		memberships = append(memberships, apitypes.Membership{TeamID: id, Role: "lead"})
	}
	return &apitypes.Me{
		ID:                 prof.User.ID,
		Email:              prof.User.Email,
		Name:               prof.User.Name,
		Timezone:           prof.User.Timezone,
		IsAdmin:            prof.User.IsAdmin,
		MustChangePassword: prof.User.MustChangePassword,
		Memberships:        memberships,
	}, nil
}

func (a *servicesAPI) ListProjects(all bool) ([]apitypes.Project, error) {
	projects, err := a.svc.Projects.ListProjects(a.ctx, all)
	if err != nil {
		return nil, err
	}
	out := make([]apitypes.Project, len(projects))
	for i, p := range projects {
		out[i] = apitypes.Project{
			ID: p.ID, TeamID: p.TeamID, Name: p.Name, Color: p.Color, ArchivedAt: p.ArchivedAt,
		}
	}
	return out, nil
}

func (a *servicesAPI) ListTeams() ([]apitypes.Team, error) {
	teams, err := a.svc.Teams.ListTeams(a.ctx, false)
	if err != nil {
		return nil, err
	}
	out := make([]apitypes.Team, len(teams))
	for i, t := range teams {
		members := make([]apitypes.TeamMember, len(t.Members))
		for j, m := range t.Members {
			members[j] = apitypes.TeamMember{UserID: m.UserID, Role: m.Role}
		}
		out[i] = apitypes.Team{
			ID: t.Team.ID, Name: t.Team.Name, ArchivedAt: t.Team.ArchivedAt, Members: members,
		}
	}
	return out, nil
}

func (a *servicesAPI) ListUsers() ([]apitypes.User, error) {
	users, err := a.svc.Users.ListUsers(a.ctx)
	if err != nil {
		return nil, err
	}
	out := make([]apitypes.User, len(users))
	for i, u := range users {
		out[i] = apitypes.User{
			ID: u.ID, Email: u.Email, Name: u.Name, Timezone: u.Timezone,
			IsAdmin: u.IsAdmin, Active: u.Active, MustChangePassword: u.MustChangePassword,
		}
	}
	return out, nil
}

func (a *servicesAPI) ListEntries(q apitypes.EntryQuery) ([]apitypes.Entry, error) {
	filter := entry.ListFilter{
		UserID:         q.UserID,
		ProjectID:      q.ProjectID,
		IncludeDeleted: q.IncludeDeleted,
	}
	from, to, err := datesOr(q.From, q.To, func() (time.Time, time.Time) {
		// The REST listing defaults to the caller's ISO week; so does this one.
		return entry.CurrentWeek(time.Now(), a.callerTimezone())
	})
	if err != nil {
		return nil, err
	}
	filter.From, filter.To = &from, &to
	entries, err := a.svc.Entries.ListEntries(a.ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]apitypes.Entry, len(entries))
	for i := range entries {
		out[i] = entryDTO(&entries[i])
	}
	return out, nil
}

func (a *servicesAPI) Report(q apitypes.ReportQuery) (*apitypes.Report, error) {
	from, to, err := parseDates(q.From, q.To)
	if err != nil {
		return nil, err
	}
	r, err := a.svc.Reports.GenerateReport(a.ctx, report.Filter{
		From: from, To: to, By: q.By,
		TeamID: q.TeamID, UserID: q.UserID, ProjectID: q.ProjectID,
	})
	if err != nil {
		return nil, err
	}
	rows := make([]apitypes.ReportRow, len(r.Rows))
	for i, row := range r.Rows {
		rows[i] = apitypes.ReportRow{
			Bucket: row.Bucket, UserID: row.UserID, User: row.User, Email: row.Email,
			TeamID: row.TeamID, Team: row.Team, ProjectID: row.ProjectID,
			Project: row.Project, Archived: row.Archived, Seconds: row.Seconds,
		}
	}
	return &apitypes.Report{Rows: rows, TotalSeconds: r.TotalSeconds}, nil
}

func (a *servicesAPI) Plan(q apitypes.PlanQuery) (*apitypes.PlanBoard, error) {
	from, to, err := datesOr(q.From, q.To, func() (time.Time, time.Time) {
		// The REST board defaults to next month in the caller's zone; so does this one.
		return plan.DefaultRange(time.Now(), a.callerTimezone())
	})
	if err != nil {
		return nil, err
	}
	board, err := a.svc.Plans.List(a.ctx, plan.Filter{
		From: from, To: to, TeamID: q.TeamID, UserID: q.UserID,
	})
	if err != nil {
		return nil, err
	}
	return planBoardDTO(board), nil
}

func (a *servicesAPI) SetPlan(in apitypes.PlanCellInput) (*apitypes.PlanCell, error) {
	week, err := time.Parse(dateLayout, in.WeekStart)
	if err != nil {
		return nil, err
	}
	cell, err := a.svc.Plans.Set(a.ctx, in.UserID, in.ProjectID, week, in.Hours)
	if err != nil {
		return nil, err
	}
	return &apitypes.PlanCell{
		UserID: cell.UserID, ProjectID: cell.ProjectID,
		WeekStart: cell.WeekStart.Format(dateLayout), Hours: cell.Hours,
	}, nil
}

func (a *servicesAPI) SeedPlan(in apitypes.SeedPlanInput) (*apitypes.PlanSummary, error) {
	sum, err := a.svc.Plans.Seed(a.ctx, plan.SeedInput{
		FromMonth: in.FromMonth, IntoMonth: in.IntoMonth,
		TeamID: in.TeamID, DryRun: in.DryRun,
	})
	if err != nil {
		return nil, err
	}
	return planSummaryDTO(sum), nil
}

func (a *servicesAPI) RepeatPlan(in apitypes.RepeatPlanInput) (*apitypes.PlanSummary, error) {
	week, err := time.Parse(dateLayout, in.WeekStart)
	if err != nil {
		return nil, err
	}
	sum, err := a.svc.Plans.Repeat(a.ctx, plan.RepeatInput{
		WeekStart: week, Weeks: in.Weeks, TeamID: in.TeamID,
		UserID: in.UserID, ProjectID: in.ProjectID, DryRun: in.DryRun,
	})
	if err != nil {
		return nil, err
	}
	return planSummaryDTO(sum), nil
}

func (a *servicesAPI) StartTimer(projectID uint, timezone, note string) (*apitypes.Entry, error) {
	e, err := a.svc.Entries.StartTimer(a.ctx, projectID, a.timezone(timezone), note)
	if err != nil {
		return nil, err
	}
	dto := entryDTO(e)
	return &dto, nil
}

func (a *servicesAPI) StopTimer(note string) (*apitypes.Entry, error) {
	var notePtr *string
	if note != "" {
		notePtr = &note
	}
	e, err := a.svc.Entries.StopTimer(a.ctx, notePtr)
	if err != nil {
		return nil, err
	}
	dto := entryDTO(e)
	return &dto, nil
}

func (a *servicesAPI) CreateEntry(in apitypes.EntryInput) (*apitypes.Entry, error) {
	e, err := a.svc.Entries.LogEntry(a.ctx, in.ProjectID, in.StartAt, in.EndAt, a.timezone(in.Timezone), in.Note)
	if err != nil {
		return nil, err
	}
	dto := entryDTO(e)
	return &dto, nil
}

func (a *servicesAPI) PatchEntry(id uint, p apitypes.EntryPatch) (*apitypes.Entry, error) {
	e, err := a.svc.Entries.PatchEntry(a.ctx, id, p.ProjectID, p.StartAt, p.EndAt, p.Timezone, p.Note)
	if err != nil {
		return nil, err
	}
	dto := entryDTO(e)
	return &dto, nil
}

func (a *servicesAPI) DeleteEntry(id uint) error {
	return a.svc.Entries.DeleteEntry(a.ctx, id)
}

// callerTimezone is the caller's own zone, for a query that did not name one.
func (a *servicesAPI) callerTimezone() string {
	prof, err := a.svc.Users.GetProfile(a.ctx)
	if err != nil || prof == nil {
		return "UTC"
	}
	if prof.User.Timezone == "" {
		return "UTC"
	}
	return prof.User.Timezone
}

// timezone returns tz, or the caller's own zone when the tool left it empty,
// as the REST handlers do.
func (a *servicesAPI) timezone(tz string) string {
	if tz != "" {
		return tz
	}
	return a.callerTimezone()
}

// datesOr reads the bounds of a read. When the caller names neither it asks
// def, so the module that owns the default answers it rather than this
// adapter. One bound without the other is an error.
func datesOr(fromStr, toStr string, def func() (time.Time, time.Time)) (time.Time, time.Time, error) {
	switch {
	case fromStr == "" && toStr == "":
		from, to := def()
		return from, to, nil
	case fromStr == "" || toStr == "":
		return time.Time{}, time.Time{}, errors.New("from and to must be given together")
	}
	return parseDates(fromStr, toStr)
}

// parseDates reads the date pair every range query carries.
func parseDates(fromStr, toStr string) (time.Time, time.Time, error) {
	from, err := time.Parse(dateLayout, fromStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	to, err := time.Parse(dateLayout, toStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if to.Before(from) {
		return time.Time{}, time.Time{}, errors.New("to must not be before from")
	}
	return from, to, nil
}

func entryDTO(e *entry.Entry) apitypes.Entry {
	if e == nil {
		return apitypes.Entry{}
	}
	return apitypes.Entry{
		ID: e.ID, UserID: e.UserID, ProjectID: e.ProjectID,
		StartAt: e.StartAt, EndAt: e.EndAt, Timezone: e.Timezone,
		Note: e.Note, DeletedAt: e.DeletedAt,
	}
}

func planBoardDTO(b *plan.Board) *apitypes.PlanBoard {
	out := apitypes.PlanBoard{Weeks: make([]string, len(b.Weeks))}
	for i, week := range b.Weeks {
		out.Weeks[i] = week.Format(dateLayout)
	}
	out.People = make([]apitypes.PlanPerson, len(b.People))
	for i, person := range b.People {
		teams := make([]string, len(person.Teams))
		for j, team := range person.Teams {
			teams[j] = team.Name
		}
		out.People[i] = apitypes.PlanPerson{
			UserID: person.UserID, User: person.Name, Email: person.Email,
			WeeklyHours: person.WeeklyHours, Teams: teams, Deactivated: !person.Active,
		}
	}
	for _, pw := range b.PersonWeeks {
		for i := range out.People {
			if out.People[i].UserID == pw.UserID {
				out.People[i].Weeks = append(out.People[i].Weeks, apitypes.PlanPersonWeek{
					WeekStart: pw.WeekStart.Format(dateLayout), Capacity: pw.Capacity, VacationHours: pw.VacationHours,
				})
				break
			}
		}
	}
	out.Cells = make([]apitypes.PlanCell, len(b.Cells))
	for i, cell := range b.Cells {
		out.Cells[i] = apitypes.PlanCell{
			UserID: cell.UserID, ProjectID: cell.ProjectID, Project: cell.Project,
			Archived: cell.Archived, WeekStart: cell.WeekStart.Format(dateLayout), Hours: cell.Hours,
		}
	}
	out.Other = make([]apitypes.PlanOther, len(b.Other))
	for i, other := range b.Other {
		out.Other[i] = apitypes.PlanOther{
			UserID: other.UserID, WeekStart: other.WeekStart.Format(dateLayout), Hours: other.Hours,
		}
	}
	return &out
}

func planSummaryDTO(sum *plan.Summary) *apitypes.PlanSummary {
	out := apitypes.PlanSummary{Filled: sum.Filled, Skipped: sum.Skipped}
	out.Cells = make([]apitypes.PlanSummaryCell, len(sum.Cells))
	for i, cell := range sum.Cells {
		out.Cells[i] = apitypes.PlanSummaryCell{
			UserID: cell.UserID, ProjectID: cell.ProjectID,
			WeekStart: cell.WeekStart.Format(dateLayout), Hours: cell.Hours,
		}
	}
	return &out
}
