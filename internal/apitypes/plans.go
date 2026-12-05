package apitypes

// PlanQuery is the range and filters of a plan board. Empty dates default to
// next month on the server.
type PlanQuery struct {
	From   string
	To     string
	TeamID uint
	UserID uint
}

// PlanPersonWeek is one person's capacity in one ISO week after vacation.
type PlanPersonWeek struct {
	WeekStart     string  `json:"week_start"`
	Capacity      int     `json:"capacity"`
	VacationHours float64 `json:"vacation_hours"`
}

// PlanPerson is a person who can be planned, with their weekly capacity.
type PlanPerson struct {
	UserID      uint             `json:"user_id"`
	User        string           `json:"user"`
	Email       string           `json:"email"`
	WeeklyHours int              `json:"weekly_hours"`
	Teams       []string         `json:"teams"`
	Deactivated bool             `json:"deactivated,omitempty"`
	Weeks       []PlanPersonWeek `json:"weeks"`
}

// PlanCell is one person, project and ISO week of planned hours.
type PlanCell struct {
	UserID    uint   `json:"user_id"`
	ProjectID uint   `json:"project_id"`
	Project   string `json:"project,omitempty"`
	Archived  bool   `json:"archived,omitempty"`
	WeekStart string `json:"week_start"`
	Hours     int    `json:"hours"`
}

// PlanOther is a person's hours on projects the caller may not read.
type PlanOther struct {
	UserID    uint   `json:"user_id"`
	WeekStart string `json:"week_start"`
	Hours     int    `json:"hours"`
}

// PlanBoard is one range of planning data.
type PlanBoard struct {
	Weeks  []string     `json:"weeks"`
	People []PlanPerson `json:"people"`
	Cells  []PlanCell   `json:"cells"`
	Other  []PlanOther  `json:"other"`
}

// PlanCellInput sets one cell. Hours 0 removes it.
type PlanCellInput struct {
	UserID    uint   `json:"user_id"`
	ProjectID uint   `json:"project_id"`
	WeekStart string `json:"week_start"`
	Hours     int    `json:"hours"`
}

// SeedPlanInput fills a month from the previous month's logged hours.
type SeedPlanInput struct {
	FromMonth string `json:"from_month"`
	IntoMonth string `json:"into_month"`
	TeamID    uint   `json:"team_id,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
}

// RepeatPlanInput copies one week's plan into the weeks after it.
type RepeatPlanInput struct {
	WeekStart string `json:"week_start"`
	Weeks     int    `json:"weeks"`
	TeamID    uint   `json:"team_id,omitempty"`
	UserID    uint   `json:"user_id,omitempty"`
	ProjectID uint   `json:"project_id,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
}

// PlanSummaryCell is one cell a bulk wrote or would write.
type PlanSummaryCell struct {
	UserID    uint   `json:"user_id"`
	ProjectID uint   `json:"project_id"`
	WeekStart string `json:"week_start"`
	Hours     int    `json:"hours"`
}

// PlanSummary reports what a seed or repeat did.
type PlanSummary struct {
	Filled  int               `json:"filled"`
	Skipped int               `json:"skipped"`
	Cells   []PlanSummaryCell `json:"cells"`
}
