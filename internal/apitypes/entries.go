package apitypes

import "time"

// Entry is one stretch of work; EndAt is nil while it runs.
type Entry struct {
	ID        uint       `json:"id"`
	UserID    uint       `json:"user_id"`
	ProjectID uint       `json:"project_id"`
	StartAt   time.Time  `json:"start_at"`
	EndAt     *time.Time `json:"end_at"`
	Timezone  string     `json:"timezone"`
	Note      string     `json:"note"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// EntryQuery narrows a listing. Empty dates default to the caller's ISO week.
type EntryQuery struct {
	From           string
	To             string
	UserID         uint
	ProjectID      uint
	IncludeDeleted bool
}

// EntryInput is the body that creates a finished entry.
type EntryInput struct {
	ProjectID uint      `json:"project_id"`
	StartAt   time.Time `json:"start_at"`
	EndAt     time.Time `json:"end_at"`
	Timezone  string    `json:"timezone"`
	Note      string    `json:"note,omitempty"`
}

// EntryPatch changes only the fields that are set.
type EntryPatch struct {
	ProjectID *uint      `json:"project_id,omitempty"`
	StartAt   *time.Time `json:"start_at,omitempty"`
	EndAt     *time.Time `json:"end_at,omitempty"`
	Timezone  *string    `json:"timezone,omitempty"`
	Note      *string    `json:"note,omitempty"`
}
