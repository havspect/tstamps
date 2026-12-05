package client

import (
	"net/http"
	"net/url"

	"github.com/havspect/tstamps/internal/apitypes"
)

// PlanQuery is the range and filters of a plan board. Empty dates default to
// next month on the server.
type PlanQuery = apitypes.PlanQuery

// PlanPersonWeek is one person's capacity in one ISO week after vacation.
type PlanPersonWeek = apitypes.PlanPersonWeek

// PlanPerson is a person who can be planned, with their weekly capacity.
type PlanPerson = apitypes.PlanPerson

// PlanCell is one person, project and ISO week of planned hours.
type PlanCell = apitypes.PlanCell

// PlanOther is a person's hours on projects the caller may not read.
type PlanOther = apitypes.PlanOther

// PlanBoard is one range of planning data.
type PlanBoard = apitypes.PlanBoard

// PlanCellInput sets one cell. Hours 0 removes it.
type PlanCellInput = apitypes.PlanCellInput

// SeedPlanInput fills a month from the previous month's logged hours.
type SeedPlanInput = apitypes.SeedPlanInput

// RepeatPlanInput copies one week's plan into the weeks after it.
type RepeatPlanInput = apitypes.RepeatPlanInput

// PlanSummaryCell is one cell a bulk wrote or would write.
type PlanSummaryCell = apitypes.PlanSummaryCell

// PlanSummary reports what a seed or repeat did.
type PlanSummary = apitypes.PlanSummary

// Plan returns the board for a range.
func (c *Client) Plan(q PlanQuery) (*PlanBoard, error) {
	var board PlanBoard
	if err := c.do(http.MethodGet, "/plan?"+planValues(q).Encode(), nil, &board); err != nil {
		return nil, err
	}
	return &board, nil
}

// SetPlan writes one cell; hours 0 removes it.
func (c *Client) SetPlan(in PlanCellInput) (*PlanCell, error) {
	var cell PlanCell
	if err := c.do(http.MethodPut, "/plan", in, &cell); err != nil {
		return nil, err
	}
	return &cell, nil
}

// SeedPlan fills a month from the previous month's logged hours.
func (c *Client) SeedPlan(in SeedPlanInput) (*PlanSummary, error) {
	var sum PlanSummary
	if err := c.do(http.MethodPost, "/plan/seed", in, &sum); err != nil {
		return nil, err
	}
	return &sum, nil
}

// RepeatPlan copies one week's plan into the weeks after it.
func (c *Client) RepeatPlan(in RepeatPlanInput) (*PlanSummary, error) {
	var sum PlanSummary
	if err := c.do(http.MethodPost, "/plan/repeat", in, &sum); err != nil {
		return nil, err
	}
	return &sum, nil
}

// planValues is the query string of a board.
func planValues(q PlanQuery) url.Values {
	v := url.Values{}
	setString(v, "from", q.From)
	setString(v, "to", q.To)
	setUint(v, "team_id", q.TeamID)
	setUint(v, "user_id", q.UserID)
	return v
}
