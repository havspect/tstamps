package client

import (
	"net/http"
	"net/url"

	"github.com/havspect/tstamps/internal/apitypes"
)

// ReportQuery is the filter every report shares. Empty dates default to the
// caller's ISO week; By is week, day or none.
type ReportQuery = apitypes.ReportQuery

// ReportRow is one bucket, person and project of a report.
type ReportRow = apitypes.ReportRow

// Report is the aggregated table.
type Report = apitypes.Report

// Report aggregates the caller's readable hours.
func (c *Client) Report(q ReportQuery) (*Report, error) {
	var r Report
	if err := c.do(http.MethodGet, "/reports?"+reportValues(q).Encode(), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ReportCSV is the same report as one row per entry per local day.
func (c *Client) ReportCSV(q ReportQuery) ([]byte, error) {
	return c.bytes(http.MethodGet, "/reports.csv?"+reportValues(q).Encode())
}

// reportValues is the query string of a report.
func reportValues(q ReportQuery) url.Values {
	v := url.Values{}
	setString(v, "from", q.From)
	setString(v, "to", q.To)
	setString(v, "by", q.By)
	setUint(v, "team_id", q.TeamID)
	setUint(v, "user_id", q.UserID)
	setUint(v, "project_id", q.ProjectID)
	return v
}
