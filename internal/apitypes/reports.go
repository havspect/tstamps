package apitypes

// ReportQuery is the filter every report shares. Empty dates default to the
// caller's ISO week; By is week, day, month or none.
type ReportQuery struct {
	From      string
	To        string
	By        string
	TeamID    uint
	UserID    uint
	ProjectID uint
}

// ReportRow is one bucket, person and project of a report.
type ReportRow struct {
	Bucket    string `json:"bucket"`
	UserID    uint   `json:"user_id"`
	User      string `json:"user"`
	Email     string `json:"email"`
	TeamID    uint   `json:"team_id"`
	Team      string `json:"team"`
	ProjectID uint   `json:"project_id"`
	Project   string `json:"project"`
	Archived  bool   `json:"archived"`
	Seconds   int64  `json:"seconds"`
}

// Report is the aggregated table.
type Report struct {
	Rows         []ReportRow `json:"rows"`
	TotalSeconds int64       `json:"total_seconds"`
}
