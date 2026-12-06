// Package authz provides the workspace authorization policy decisions and read-scope rules.
package authz

import (
	"context"
	"errors"

	"github.com/havspect/tstamps/internal/auth"
)

var (
	// ErrForbidden indicates the principal is not allowed to perform the requested operation on the target.
	ErrForbidden = errors.New("forbidden")

	// ErrReadOnly indicates a write operation was attempted using a token without write scope.
	ErrReadOnly = errors.New("write operation forbidden with read-only token")

	// ErrUnauthorized indicates no valid authenticated principal was supplied.
	ErrUnauthorized = errors.New("unauthorized")
)

// Principal extracts the authenticated principal from ctx or returns ErrUnauthorized.
func Principal(ctx context.Context) (*auth.Principal, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p == nil {
		return nil, ErrUnauthorized
	}
	return p, nil
}

// Entry models an entry target for authorization checks.
type Entry struct {
	UserID uint
}

// Project models a project target for authorization checks.
type Project struct {
	TeamID   uint
	Archived bool
}

// Team models a team target for authorization checks; a zero ID represents the team list.
type Team struct {
	ID uint
}

// Person models a person target together with their team memberships.
type Person struct {
	UserID  uint
	TeamIDs []uint
}

// Plan models a plan cell target: a person with their teams and a project's team.
type Plan struct {
	UserID        uint
	PersonTeamIDs []uint
	ProjectTeamID uint
}

// RowScope describes which rows a principal may read on list and report paths.
type RowScope struct {
	All        bool
	TeamIDs    []uint
	SelfUserID uint
}

// CanViewOthers reports whether the scope includes people other than the caller.
func (s RowScope) CanViewOthers() bool {
	return s.All || len(s.TeamIDs) > 0
}

// IncludesTeam reports whether rows belonging to teamID are within the scope.
func (s RowScope) IncludesTeam(teamID uint) bool {
	if s.All {
		return true
	}
	if teamID == 0 {
		return false
	}
	for _, id := range s.TeamIDs {
		if id == teamID {
			return true
		}
	}
	return false
}

// IncludesPerson reports whether a person with userID and teamIDs is within the scope.
func (s RowScope) IncludesPerson(userID uint, teamIDs []uint) bool {
	if s.All || (userID != 0 && userID == s.SelfUserID) {
		return true
	}
	for _, id := range teamIDs {
		if s.IncludesTeam(id) {
			return true
		}
	}
	return false
}

// IncludesCell reports whether a plan cell for userID and teamID is readable within the scope.
func (s RowScope) IncludesCell(userID, teamID uint) bool {
	return s.All || (userID != 0 && userID == s.SelfUserID) || s.IncludesTeam(teamID)
}

func isAdmin(p *auth.Principal) bool {
	return p.IsAdmin()
}

func isLead(p *auth.Principal) bool {
	return p.HasRole(auth.RoleLead) && len(p.LedTeamIDs) > 0
}

func leadsTeam(p *auth.Principal, teamID uint) bool {
	return teamID != 0 && isLead(p) && p.LeadsTeam(teamID)
}

func leadsAnyTeam(p *auth.Principal, teamIDs []uint) bool {
	for _, id := range teamIDs {
		if leadsTeam(p, id) {
			return true
		}
	}
	return false
}

func coversPerson(p *auth.Principal, userID uint, teamIDs []uint) bool {
	return (userID != 0 && userID == p.UserID) || leadsAnyTeam(p, teamIDs)
}

func requireScope(p *auth.Principal, write bool) error {
	if p == nil {
		return ErrUnauthorized
	}
	if len(p.Scopes) == 0 {
		return nil
	}
	if write {
		if !p.HasScope(auth.ScopeWrite) {
			return ErrReadOnly
		}
		return nil
	}
	if !p.HasScope(auth.ScopeRead) && !p.HasScope(auth.ScopeWrite) {
		return ErrForbidden
	}
	return nil
}

func requireAdmin(p *auth.Principal, write bool) error {
	if err := requireScope(p, write); err != nil {
		return err
	}
	if !isAdmin(p) {
		return ErrForbidden
	}
	return nil
}

func requireSelf(p *auth.Principal, ownerID uint, write bool) error {
	if err := requireScope(p, write); err != nil {
		return err
	}
	if ownerID == 0 || ownerID != p.UserID {
		return ErrForbidden
	}
	return nil
}

// ReadScope computes the row-level read scope for principal p.
func ReadScope(p *auth.Principal) (RowScope, error) {
	if err := requireScope(p, false); err != nil {
		return RowScope{}, err
	}
	if isAdmin(p) {
		return RowScope{All: true, SelfUserID: p.UserID}, nil
	}
	if isLead(p) {
		return RowScope{TeamIDs: p.LedTeamIDs, SelfUserID: p.UserID}, nil
	}
	return RowScope{SelfUserID: p.UserID}, nil
}

// CheckLogEntry checks whether p may log an entry or start a timer.
func CheckLogEntry(p *auth.Principal) error {
	return requireScope(p, true)
}

// CheckModifyEntry checks whether p may modify e (strictly self-owned; admins cannot edit others' entries).
func CheckModifyEntry(p *auth.Principal, e Entry) error {
	return requireSelf(p, e.UserID, true)
}

// CheckDeleteEntry checks whether p may soft-delete e (strictly self-owned; admins cannot delete others' entries).
func CheckDeleteEntry(p *auth.Principal, e Entry) error {
	return requireSelf(p, e.UserID, true)
}

// CheckRestoreEntry checks whether p may restore a soft-deleted entry.
func CheckRestoreEntry(p *auth.Principal) error {
	return requireAdmin(p, true)
}

// CheckViewDeletedEntries checks whether p may list soft-deleted entries.
func CheckViewDeletedEntries(p *auth.Principal) error {
	return requireAdmin(p, false)
}

// CheckManageProject checks whether p may create, update, or archive proj.
func CheckManageProject(p *auth.Principal, proj Project) error {
	if err := requireScope(p, true); err != nil {
		return err
	}
	if isAdmin(p) || leadsTeam(p, proj.TeamID) {
		return nil
	}
	return ErrForbidden
}

// CheckRestoreProject checks whether p may restore an archived project.
func CheckRestoreProject(p *auth.Principal) error {
	return requireAdmin(p, true)
}

// CheckViewProject checks whether p may view proj (archived projects require admin).
func CheckViewProject(p *auth.Principal, proj Project) error {
	if err := requireScope(p, false); err != nil {
		return err
	}
	if proj.Archived && !isAdmin(p) {
		return ErrForbidden
	}
	return nil
}

// CheckManageTeam checks whether p may create, rename, archive, or update members of a team.
func CheckManageTeam(p *auth.Principal) error {
	return requireAdmin(p, true)
}

// CheckViewTeam checks whether p may view team t (or list teams when t.ID is zero).
func CheckViewTeam(p *auth.Principal, t Team) error {
	if err := requireScope(p, false); err != nil {
		return err
	}
	if isAdmin(p) {
		return nil
	}
	if t.ID == 0 {
		if isLead(p) {
			return nil
		}
		return ErrForbidden
	}
	if leadsTeam(p, t.ID) {
		return nil
	}
	return ErrForbidden
}

// CheckManageUsers checks whether p may create, update, or reset passwords for users.
func CheckManageUsers(p *auth.Principal) error {
	return requireAdmin(p, true)
}

// CheckViewUsers checks whether p may list workspace users.
func CheckViewUsers(p *auth.Principal) error {
	return requireAdmin(p, false)
}

// CheckViewAudit checks whether p may query the audit log.
func CheckViewAudit(p *auth.Principal) error {
	return requireAdmin(p, false)
}

// CheckManagePlan checks whether p may write a plan cell for plan.
func CheckManagePlan(p *auth.Principal, plan Plan) error {
	if err := requireScope(p, true); err != nil {
		return err
	}
	if isAdmin(p) {
		return nil
	}
	if leadsTeam(p, plan.ProjectTeamID) && coversPerson(p, plan.UserID, plan.PersonTeamIDs) {
		return nil
	}
	return ErrForbidden
}

// CheckManageAvailability checks whether p may override weekly availability for person.
func CheckManageAvailability(p *auth.Principal, person Person) error {
	if err := requireScope(p, true); err != nil {
		return err
	}
	if isAdmin(p) {
		return nil
	}
	if isLead(p) && coversPerson(p, person.UserID, person.TeamIDs) {
		return nil
	}
	return ErrForbidden
}

// CheckViewVacations checks whether p may read vacations for person.
func CheckViewVacations(p *auth.Principal, person Person) error {
	if err := requireScope(p, false); err != nil {
		return err
	}
	if isAdmin(p) || coversPerson(p, person.UserID, person.TeamIDs) {
		return nil
	}
	return ErrForbidden
}

// CheckManageVacation checks whether p may add or delete their own vacation.
func CheckManageVacation(p *auth.Principal) error {
	return requireScope(p, true)
}
