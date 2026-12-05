package client

import (
	"net/http"

	"github.com/havspect/tstamps/internal/apitypes"
)

// User is a user as the admin screens see it.
type User = apitypes.User

// ListUsers returns every user; admin only.
func (c *Client) ListUsers() ([]User, error) {
	var out []User
	if err := c.do(http.MethodGet, "/users", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}
