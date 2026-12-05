package client

import (
	"net/http"

	"github.com/havspect/tstamps/internal/apitypes"
)

// Member is one membership row as a team reply shows it.
type Member = apitypes.TeamMember

// Team owns projects and has one or more leads.
type Team = apitypes.Team

// ListTeams returns every team with its members; admin only.
func (c *Client) ListTeams() ([]Team, error) {
	var out []Team
	if err := c.do(http.MethodGet, "/teams", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
