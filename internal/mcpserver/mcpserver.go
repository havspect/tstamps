// Package mcpserver exposes the Tstamps MCP tool catalogue over one seam: an
// API port whose methods take and return the structs the REST API exchanges, so
// the tools answer the same whether a transport reads them in process or over
// HTTP (ADR-0025).
package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/havspect/tstamps/internal/apitypes"
	"github.com/havspect/tstamps/internal/entry"
	"github.com/havspect/tstamps/internal/plan"
	"github.com/havspect/tstamps/internal/skills"
	"github.com/havspect/tstamps/internal/version"
)

// API is the surface every tool calls. The stdio transport passes a
// *client.Client; the HTTP transport passes the workspace adapter
// (newServicesAPI); tests pass a fake.
//
// The port takes no context: an adapter is bound to one request, or to one
// token, so the caller arrives through the binding and not through the call.
type API interface {
	Me() (*apitypes.Me, error)
	ListProjects(all bool) ([]apitypes.Project, error)
	ListTeams() ([]apitypes.Team, error)
	ListUsers() ([]apitypes.User, error)
	ListEntries(q apitypes.EntryQuery) ([]apitypes.Entry, error)
	Report(q apitypes.ReportQuery) (*apitypes.Report, error)

	Plan(q apitypes.PlanQuery) (*apitypes.PlanBoard, error)
	SetPlan(in apitypes.PlanCellInput) (*apitypes.PlanCell, error)
	SeedPlan(in apitypes.SeedPlanInput) (*apitypes.PlanSummary, error)
	RepeatPlan(in apitypes.RepeatPlanInput) (*apitypes.PlanSummary, error)

	StartTimer(projectID uint, timezone, note string) (*apitypes.Entry, error)
	StopTimer(note string) (*apitypes.Entry, error)
	CreateEntry(in apitypes.EntryInput) (*apitypes.Entry, error)
	PatchEntry(id uint, p apitypes.EntryPatch) (*apitypes.Entry, error)
	DeleteEntry(id uint) error
}

// NewServer returns an MCP server with all tools registered on api, and the
// agent skills this binary ships published over the Resources primitive.
func NewServer(api API) *sdk.Server {
	catalog := skills.Embedded()
	s := sdk.NewServer(&sdk.Implementation{
		Name:    "tstamps",
		Title:   "Tstamps",
		Version: version.Version,
	}, &sdk.ServerOptions{
		Instructions: skillsInstructions(catalog),
		Capabilities: skillsCapabilities(),
	})
	if api == nil {
		api = noBackend{}
	}
	register(s, api)
	if err := registerSkills(s, catalog); err != nil {
		// The two method names are fixed and not standard, so only a mistake
		// in this package can fail registration. The test pins that.
		panic(err)
	}
	return s
}

// NewHandler returns an HTTP handler for streamable MCP over HTTP, serving the
// workspace's own services. Each request carries the workspace and the caller
// in its context, so each request gets its own adapter.
//
// DisableLocalhostProtection is enabled because production binds 127.0.0.1
// behind a TLS-terminating reverse proxy (Caddy) that forwards the public
// Host header; without it the SDK's DNS-rebinding check rejects every proxied
// request with 403. This is safe because httpapi gates /mcp behind withAuth and
// withMCPChallenge (anonymous requests get 401) and enforces sameOrigin on
// cookie-authenticated mutations.
func NewHandler(svc Services) http.Handler {
	return sdk.NewStreamableHTTPHandler(func(req *http.Request) *sdk.Server {
		return NewServer(newServicesAPI(req.Context(), svc))
	}, &sdk.StreamableHTTPOptions{
		Stateless:                  true,
		DisableLocalhostProtection: true,
	})
}

// ServeStdio runs the server over stdin and stdout until the client closes the pipe.
func ServeStdio(ctx context.Context, api API) error {
	return NewServer(api).Run(ctx, &sdk.StdioTransport{})
}

func readOnly(name, description string) *sdk.Tool {
	return &sdk.Tool{
		Name:        name,
		Description: description,
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
	}
}

func write(name, description string) *sdk.Tool {
	return &sdk.Tool{
		Name:        name,
		Description: description,
	}
}

const dateLayout = "2006-01-02"

func parseDateRange(fromStr, toStr, tz string, now time.Time) (time.Time, time.Time, error) {
	if fromStr == "" && toStr == "" {
		from, to := entry.CurrentWeek(now, tz)
		return from, to, nil
	}
	f, err := time.Parse(dateLayout, fromStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	t, err := time.Parse(dateLayout, toStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return f, t, nil
}

func register(s *sdk.Server, api API) {
	sdk.AddTool(s, readOnly("whoami",
		"Return the authenticated user: id, email, name, timezone, admin flag and team roles. Needs only a valid token."),
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, apitypes.Me, error) {
			me, err := api.Me()
			if err != nil {
				return nil, apitypes.Me{}, err
			}
			return nil, *me, nil
		})

	sdk.AddTool(s, readOnly("list_projects",
		"List projects to log against, with their team and archive state. Any member may list non-archived projects; all=true includes archived projects and needs an admin."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in ListProjectsInput) (*sdk.CallToolResult, []apitypes.Project, error) {
			projects, err := api.ListProjects(in.All)
			if err != nil {
				return nil, nil, err
			}
			return nil, projects, nil
		})

	sdk.AddTool(s, readOnly("list_teams",
		"List every team with its members and roles. Admin only."),
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, []apitypes.Team, error) {
			teams, err := api.ListTeams()
			if err != nil {
				return nil, nil, err
			}
			return nil, teams, nil
		})

	sdk.AddTool(s, readOnly("list_users",
		"List every user with timezone, admin flag and active state. Admin only."),
		func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, []apitypes.User, error) {
			users, err := api.ListUsers()
			if err != nil {
				return nil, nil, err
			}
			return nil, users, nil
		})

	sdk.AddTool(s, readOnly("list_entries",
		"List entries the token holder may read: own entries for a member, own plus their teams' projects for a lead, everything for an admin. Dates are YYYY-MM-DD, from inclusive and to exclusive; both default to the current ISO week. include_deleted needs an admin."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in ListEntriesInput) (*sdk.CallToolResult, []apitypes.Entry, error) {
			q := apitypes.EntryQuery{
				UserID:         in.UserID,
				ProjectID:      in.ProjectID,
				IncludeDeleted: in.IncludeDeleted,
			}
			if in.From != "" || in.To != "" {
				from, to, err := parseDateRange(in.From, in.To, "UTC", time.Now())
				if err != nil {
					return nil, nil, err
				}
				q.From, q.To = from.Format(dateLayout), to.Format(dateLayout)
			}
			entries, err := api.ListEntries(q)
			if err != nil {
				return nil, nil, err
			}
			return nil, entries, nil
		})

	sdk.AddTool(s, readOnly("report",
		"Totals of logged hours per person and project. A member reads their own hours, a lead their own plus their teams' projects, an admin everything. Dates are YYYY-MM-DD, from inclusive and to exclusive; both default to the current ISO week. by is week, day or none."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in ReportInput) (*sdk.CallToolResult, apitypes.Report, error) {
			by := in.By
			if by == "" {
				by = "week"
			}
			from, to, err := parseDateRange(in.From, in.To, "UTC", time.Now())
			if err != nil {
				return nil, apitypes.Report{}, err
			}
			r, err := api.Report(apitypes.ReportQuery{
				From:      from.Format(dateLayout),
				To:        to.Format(dateLayout),
				By:        by,
				TeamID:    in.TeamID,
				UserID:    in.UserID,
				ProjectID: in.ProjectID,
			})
			if err != nil {
				return nil, apitypes.Report{}, err
			}
			return nil, *r, nil
		})

	sdk.AddTool(s, readOnly("get_plan",
		"Planned hours per person, project and ISO week, with each person's weekly capacity and the weeks of the range. Omit from and to for next month. A member sees their own row; a lead sees their teams' projects and any other load that person carries on other teams as 'other' hours; an admin sees everything."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in PlanInput) (*sdk.CallToolResult, apitypes.PlanBoard, error) {
			board, err := api.Plan(apitypes.PlanQuery{
				From: in.From, To: in.To,
				TeamID: in.TeamID, UserID: in.UserID,
			})
			if err != nil {
				return nil, apitypes.PlanBoard{}, err
			}
			return nil, *board, nil
		})

	sdk.AddTool(s, write("set_plan",
		"Set the hours a person will spend on a project in one ISO week (0–168, 0 removes the cell). week_start is any date in that week, YYYY-MM-DD. A lead may plan people of their teams onto their teams' projects; a week that has ended in the person's timezone is refused."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in SetPlanInput) (*sdk.CallToolResult, apitypes.PlanCell, error) {
			week, err := time.Parse(dateLayout, in.WeekStart)
			if err != nil {
				return nil, apitypes.PlanCell{}, err
			}
			cell, err := api.SetPlan(apitypes.PlanCellInput{
				UserID: in.UserID, ProjectID: in.ProjectID,
				WeekStart: week.Format(dateLayout), Hours: in.Hours,
			})
			if err != nil {
				return nil, apitypes.PlanCell{}, err
			}
			return nil, *cell, nil
		})

	sdk.AddTool(s, write("seed_plan",
		"Fill a month's plan from the previous month's logged hours, split evenly across the target month's weeks and rounded to whole hours. Empty cells only; frozen weeks and existing cells are skipped. dry_run reports what would be filled without writing."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in SeedPlanInput) (*sdk.CallToolResult, apitypes.PlanSummary, error) {
			sum, err := api.SeedPlan(apitypes.SeedPlanInput{
				FromMonth: in.FromMonth, IntoMonth: in.IntoMonth,
				TeamID: in.TeamID, DryRun: in.DryRun,
			})
			if err != nil {
				return nil, apitypes.PlanSummary{}, err
			}
			return nil, *sum, nil
		})

	sdk.AddTool(s, write("repeat_plan",
		"Copy one week's plan into the following weeks (1–52). Empty cells only; existing cells and frozen weeks are skipped. dry_run reports what would be filled without writing."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in RepeatPlanInput) (*sdk.CallToolResult, apitypes.PlanSummary, error) {
			if in.Weeks < 1 || in.Weeks > plan.MaxRepeatWeeks {
				return nil, apitypes.PlanSummary{}, plan.ErrInvalidWeeks
			}
			week, err := time.Parse(dateLayout, in.WeekStart)
			if err != nil {
				return nil, apitypes.PlanSummary{}, err
			}
			sum, err := api.RepeatPlan(apitypes.RepeatPlanInput{
				WeekStart: week.Format(dateLayout), Weeks: in.Weeks, TeamID: in.TeamID,
				UserID: in.UserID, ProjectID: in.ProjectID, DryRun: in.DryRun,
			})
			if err != nil {
				return nil, apitypes.PlanSummary{}, err
			}
			return nil, *sum, nil
		})

	sdk.AddTool(s, write("start_timer",
		"Start the token holder's running entry on a project. timezone is the IANA zone it is logged in, defaulting to caller's zone. A user has at most one running entry; a second start is refused with 409 and the running entry."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in StartTimerInput) (*sdk.CallToolResult, apitypes.Entry, error) {
			e, err := api.StartTimer(in.ProjectID, in.Timezone, in.Note)
			if err != nil {
				return nil, apitypes.Entry{}, err
			}
			return nil, *e, nil
		})

	sdk.AddTool(s, write("stop_timer",
		"Stop the token holder's running entry at the server's now, optionally adding a note. Fails if nothing runs."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in StopTimerInput) (*sdk.CallToolResult, apitypes.Entry, error) {
			e, err := api.StopTimer(in.Note)
			if err != nil {
				return nil, apitypes.Entry{}, err
			}
			return nil, *e, nil
		})

	sdk.AddTool(s, write("add_entry",
		"Log a finished entry for the token holder on a project. Times are RFC 3339 instants; timezone is the IANA zone it was logged in, defaulting to caller's zone. The entry may not exceed 24 hours or start more than 5 minutes in the future. The project must be live."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in AddEntryInput) (*sdk.CallToolResult, apitypes.Entry, error) {
			e, err := api.CreateEntry(apitypes.EntryInput{
				ProjectID: in.ProjectID, StartAt: in.StartAt, EndAt: in.EndAt,
				Timezone: in.Timezone, Note: in.Note,
			})
			if err != nil {
				return nil, apitypes.Entry{}, err
			}
			return nil, *e, nil
		})

	sdk.AddTool(s, write("update_entry",
		"Change one of the token holder's own entries: project, start, end, timezone or note. A running entry must be given an end to be retimed. Same rules as add_entry."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in UpdateEntryInput) (*sdk.CallToolResult, apitypes.Entry, error) {
			e, err := api.PatchEntry(in.ID, apitypes.EntryPatch{
				ProjectID: in.ProjectID, StartAt: in.StartAt, EndAt: in.EndAt,
				Timezone: in.Timezone, Note: in.Note,
			})
			if err != nil {
				return nil, apitypes.Entry{}, err
			}
			return nil, *e, nil
		})

	sdk.AddTool(s, write("delete_entry",
		"Soft-delete one of the token holder's own entries. It leaves every list and total but stays in storage; only an admin can restore it."),
		func(ctx context.Context, _ *sdk.CallToolRequest, in DeleteEntryInput) (*sdk.CallToolResult, Deleted, error) {
			if err := api.DeleteEntry(in.ID); err != nil {
				return nil, Deleted{}, err
			}
			return nil, Deleted{Deleted: true}, nil
		})
}

// noBackend answers every tool with an error, so a server built without a
// backend fails the call instead of answering with an empty success.
type noBackend struct{}

var errNoBackend = errors.New("this server has no backend for its tools")

func (noBackend) Me() (*apitypes.Me, error)                     { return nil, errNoBackend }
func (noBackend) ListProjects(bool) ([]apitypes.Project, error) { return nil, errNoBackend }
func (noBackend) ListTeams() ([]apitypes.Team, error)           { return nil, errNoBackend }
func (noBackend) ListUsers() ([]apitypes.User, error)           { return nil, errNoBackend }
func (noBackend) ListEntries(apitypes.EntryQuery) ([]apitypes.Entry, error) {
	return nil, errNoBackend
}
func (noBackend) Report(apitypes.ReportQuery) (*apitypes.Report, error) {
	return nil, errNoBackend
}
func (noBackend) Plan(apitypes.PlanQuery) (*apitypes.PlanBoard, error) {
	return nil, errNoBackend
}
func (noBackend) SetPlan(apitypes.PlanCellInput) (*apitypes.PlanCell, error) {
	return nil, errNoBackend
}
func (noBackend) SeedPlan(apitypes.SeedPlanInput) (*apitypes.PlanSummary, error) {
	return nil, errNoBackend
}
func (noBackend) RepeatPlan(apitypes.RepeatPlanInput) (*apitypes.PlanSummary, error) {
	return nil, errNoBackend
}
func (noBackend) StartTimer(uint, string, string) (*apitypes.Entry, error) {
	return nil, errNoBackend
}
func (noBackend) StopTimer(string) (*apitypes.Entry, error) { return nil, errNoBackend }
func (noBackend) CreateEntry(apitypes.EntryInput) (*apitypes.Entry, error) {
	return nil, errNoBackend
}
func (noBackend) PatchEntry(uint, apitypes.EntryPatch) (*apitypes.Entry, error) {
	return nil, errNoBackend
}
func (noBackend) DeleteEntry(uint) error { return errNoBackend }
