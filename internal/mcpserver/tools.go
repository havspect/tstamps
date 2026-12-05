package mcpserver

import "time"

// Input DTOs: the arguments of each tool, with the schema tags agents read.

// ListProjectsInput contains filters for list_projects.
type ListProjectsInput struct {
	All bool `json:"all,omitempty" jsonschema:"include archived projects (admin only)"`
}

// ListEntriesInput contains filters for list_entries.
type ListEntriesInput struct {
	From           string `json:"from,omitempty" jsonschema:"inclusive start date, YYYY-MM-DD; omit both from and to for the current ISO week"`
	To             string `json:"to,omitempty" jsonschema:"exclusive end date, YYYY-MM-DD; required with from"`
	UserID         uint   `json:"user_id,omitempty" jsonschema:"only this user's entries, within what the caller may read"`
	ProjectID      uint   `json:"project_id,omitempty" jsonschema:"only this project's entries"`
	IncludeDeleted bool   `json:"include_deleted,omitempty" jsonschema:"include soft-deleted entries (admin only)"`
}

// ReportInput contains filters for report.
type ReportInput struct {
	From      string `json:"from,omitempty" jsonschema:"inclusive start date, YYYY-MM-DD; omit both from and to for the current ISO week"`
	To        string `json:"to,omitempty" jsonschema:"exclusive end date, YYYY-MM-DD; required with from"`
	By        string `json:"by,omitempty" jsonschema:"bucket: week (default), day, month or none"`
	TeamID    uint   `json:"team_id,omitempty" jsonschema:"only entries on this team's projects"`
	UserID    uint   `json:"user_id,omitempty" jsonschema:"only this user's entries, within what the caller may read"`
	ProjectID uint   `json:"project_id,omitempty" jsonschema:"only this project's entries"`
}

// PlanInput contains filters for get_plan.
type PlanInput struct {
	From   string `json:"from,omitempty" jsonschema:"inclusive start date, YYYY-MM-DD; omit both from and to for next month"`
	To     string `json:"to,omitempty" jsonschema:"exclusive end date, YYYY-MM-DD; required with from"`
	TeamID uint   `json:"team_id,omitempty" jsonschema:"only this team's people and projects"`
	UserID uint   `json:"user_id,omitempty" jsonschema:"only this person's cells, within what the caller may read"`
}

// SetPlanInput contains arguments for set_plan.
type SetPlanInput struct {
	UserID    uint   `json:"user_id" jsonschema:"the person to plan; get_plan returns the ids"`
	ProjectID uint   `json:"project_id" jsonschema:"the project to plan against; list_projects returns the ids"`
	WeekStart string `json:"week_start" jsonschema:"any date in the ISO week, YYYY-MM-DD"`
	Hours     int    `json:"hours" jsonschema:"planned hours, 0-168; 0 removes the cell"`
}

// SeedPlanInput contains arguments for seed_plan.
type SeedPlanInput struct {
	FromMonth string `json:"from_month" jsonschema:"month whose logged hours seed the plan, YYYY-MM"`
	IntoMonth string `json:"into_month" jsonschema:"month that is planned, YYYY-MM"`
	TeamID    uint   `json:"team_id,omitempty" jsonschema:"only this team's projects"`
	DryRun    bool   `json:"dry_run,omitempty" jsonschema:"report what would be filled without writing"`
}

// RepeatPlanInput contains arguments for repeat_plan.
type RepeatPlanInput struct {
	WeekStart string `json:"week_start" jsonschema:"any date in the source ISO week, YYYY-MM-DD"`
	Weeks     int    `json:"weeks" jsonschema:"how many following weeks to fill, 1-52"`
	TeamID    uint   `json:"team_id,omitempty" jsonschema:"only this team's projects"`
	UserID    uint   `json:"user_id,omitempty" jsonschema:"only this person's cells"`
	ProjectID uint   `json:"project_id,omitempty" jsonschema:"only this project's cells"`
	DryRun    bool   `json:"dry_run,omitempty" jsonschema:"report what would be filled without writing"`
}

// StartTimerInput contains arguments for start_timer.
type StartTimerInput struct {
	ProjectID uint   `json:"project_id" jsonschema:"the project to log against; list_projects returns the ids"`
	Timezone  string `json:"timezone,omitempty" jsonschema:"IANA zone the work happens in, e.g. Australia/Sydney; omit for caller's zone"`
	Note      string `json:"note,omitempty" jsonschema:"what you are working on"`
}

// StopTimerInput contains arguments for stop_timer.
type StopTimerInput struct {
	Note string `json:"note,omitempty" jsonschema:"note to add as the entry ends"`
}

// AddEntryInput contains arguments for add_entry.
type AddEntryInput struct {
	ProjectID uint      `json:"project_id" jsonschema:"the project to log against; list_projects returns the ids"`
	StartAt   time.Time `json:"start_at" jsonschema:"RFC 3339 start instant, e.g. 2026-10-19T09:00:00+02:00"`
	EndAt     time.Time `json:"end_at" jsonschema:"RFC 3339 end instant"`
	Timezone  string    `json:"timezone,omitempty" jsonschema:"IANA zone the work happened in, e.g. Australia/Sydney; omit for caller's zone"`
	Note      string    `json:"note,omitempty" jsonschema:"what was done"`
}

// UpdateEntryInput contains arguments for update_entry.
type UpdateEntryInput struct {
	ID        uint       `json:"id" jsonschema:"the entry id from list_entries"`
	ProjectID *uint      `json:"project_id,omitempty" jsonschema:"move the entry to this project"`
	StartAt   *time.Time `json:"start_at,omitempty" jsonschema:"new RFC 3339 start instant"`
	EndAt     *time.Time `json:"end_at,omitempty" jsonschema:"new RFC 3339 end instant"`
	Timezone  *string    `json:"timezone,omitempty" jsonschema:"correct the IANA zone the entry was logged in"`
	Note      *string    `json:"note,omitempty" jsonschema:"new note; an empty string clears it"`
}

// DeleteEntryInput contains arguments for delete_entry.
type DeleteEntryInput struct {
	ID uint `json:"id" jsonschema:"the entry id from list_entries"`
}

// Deleted is returned by delete_entry.
type Deleted struct {
	Deleted bool `json:"deleted" jsonschema:"true once the entry is soft-deleted"`
}

// nextMonthRange defaults a board to the month that has not happened yet.
func nextMonthRange(fromStr, toStr string, now time.Time) (time.Time, time.Time, error) {
	if fromStr == "" && toStr == "" {
		start := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(0, 1, 0), nil
	}
	return parseDateRange(fromStr, toStr, "UTC", now)
}
