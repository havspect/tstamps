package client

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/havspect/tstamps/internal/apitypes"
)

// Entry is one stretch of work; EndAt is nil while it runs.
type Entry = apitypes.Entry

// EntryQuery narrows a listing. Empty dates default to the caller's ISO week.
type EntryQuery = apitypes.EntryQuery

// EntryInput is the body that creates a finished entry.
type EntryInput = apitypes.EntryInput

// EntryPatch changes only the fields that are set.
type EntryPatch = apitypes.EntryPatch

// ListEntries returns the entries the caller may read in the queried range.
func (c *Client) ListEntries(q EntryQuery) ([]Entry, error) {
	var out []Entry
	if err := c.do(http.MethodGet, "/entries?"+entryValues(q).Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateEntry logs a finished entry.
func (c *Client) CreateEntry(in EntryInput) (*Entry, error) {
	var e Entry
	if err := c.do(http.MethodPost, "/entries", in, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// PatchEntry changes an entry the caller owns.
func (c *Client) PatchEntry(id uint, p EntryPatch) (*Entry, error) {
	var e Entry
	if err := c.do(http.MethodPatch, "/entries/"+itoa(id), p, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// DeleteEntry soft-deletes an entry.
func (c *Client) DeleteEntry(id uint) error {
	return c.do(http.MethodDelete, "/entries/"+itoa(id), nil, nil)
}

// Timer returns the caller's running entry, or nil.
func (c *Client) Timer() (*Entry, error) {
	var e *Entry
	if err := c.do(http.MethodGet, "/timer", nil, &e); err != nil {
		return nil, err
	}
	return e, nil
}

// StartTimer starts a running entry in timezone, or returns a 409 *Error
// carrying the entry that already runs.
func (c *Client) StartTimer(projectID uint, timezone, note string) (*Entry, error) {
	body := struct {
		ProjectID uint   `json:"project_id"`
		Timezone  string `json:"timezone"`
		Note      string `json:"note,omitempty"`
	}{projectID, timezone, note}
	var e Entry
	if err := c.do(http.MethodPost, "/timer/start", body, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// StopTimer ends the running entry at the server's now.
func (c *Client) StopTimer(note string) (*Entry, error) {
	body := struct {
		Note string `json:"note,omitempty"`
	}{note}
	var e Entry
	if err := c.do(http.MethodPost, "/timer/stop", body, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// entryValues is the query string of a listing.
func entryValues(q EntryQuery) url.Values {
	v := url.Values{}
	setString(v, "from", q.From)
	setString(v, "to", q.To)
	setUint(v, "user_id", q.UserID)
	setUint(v, "project_id", q.ProjectID)
	if q.IncludeDeleted {
		v.Set("include_deleted", "true")
	}
	return v
}

func setString(v url.Values, key, value string) {
	if value != "" {
		v.Set(key, value)
	}
}

func setUint(v url.Values, key string, value uint) {
	if value != 0 {
		v.Set(key, strconv.FormatUint(uint64(value), 10))
	}
}

func itoa(v uint) string { return strconv.FormatUint(uint64(v), 10) }
