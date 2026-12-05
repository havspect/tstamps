// Package apitypes holds the Go shapes of the JSON the REST API exchanges.
//
// The CLI's HTTP client decodes them and the MCP tools answer with them, so
// both transports speak one set of structs. Their JSON tags are the wire
// contract, not the OpenAPI contract: internal/httpapi keeps the Huma-tagged
// structs that generate that document (ADR-0006).
package apitypes

import "time"

// Membership is a team role the authenticated user holds. Team is set when the
// reply names the team.
type Membership struct {
	TeamID uint   `json:"team_id"`
	Team   string `json:"team,omitempty"`
	Role   string `json:"role"`
}

// Me is the authenticated user.
type Me struct {
	ID                 uint         `json:"id"`
	Email              string       `json:"email"`
	Name               string       `json:"name"`
	Timezone           string       `json:"timezone"`
	IsAdmin            bool         `json:"is_admin"`
	MustChangePassword bool         `json:"must_change_password"`
	Memberships        []Membership `json:"memberships"`
}

// Project is the unit of work entries are logged against.
type Project struct {
	ID         uint       `json:"id"`
	TeamID     uint       `json:"team_id"`
	Name       string     `json:"name"`
	Color      string     `json:"color"`
	ArchivedAt *time.Time `json:"archived_at"`
}

// TeamMember is one membership row as a team reply shows it.
type TeamMember struct {
	UserID uint   `json:"user_id"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Role   string `json:"role"`
}

// Team owns projects and has one or more leads.
type Team struct {
	ID         uint         `json:"id"`
	Name       string       `json:"name"`
	ArchivedAt *time.Time   `json:"archived_at"`
	Members    []TeamMember `json:"members"`
}

// User is a user as the admin screens and the MCP tools see it.
type User struct {
	ID                 uint   `json:"id"`
	Email              string `json:"email"`
	Name               string `json:"name"`
	Timezone           string `json:"timezone"`
	IsAdmin            bool   `json:"is_admin"`
	Active             bool   `json:"active"`
	MustChangePassword bool   `json:"must_change_password"`
}
