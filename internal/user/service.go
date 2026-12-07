package user

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/havspect/tstamps/internal/audit"
	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/authz"
	"github.com/havspect/tstamps/internal/clock"
)

// Service coordinates user lifecycle, credentials, personal tokens, and authorization invariants.
type Service struct {
	repo         Repository
	uow          UnitOfWork
	auditor      audit.Recorder
	timerStopper TimerStopper
	clock        clock.Clock
}

// New creates a new user Service.
func New(repo Repository, uow UnitOfWork, auditor audit.Recorder, stopper TimerStopper, clk clock.Clock) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &Service{
		repo:         repo,
		uow:          uow,
		auditor:      auditor,
		timerStopper: stopper,
		clock:        clk,
	}
}

func auditFields(u *User) map[string]any {
	if u == nil {
		return nil
	}
	return map[string]any{
		"id":                   u.ID,
		"email":                u.Email,
		"name":                 u.Name,
		"timezone":             u.Timezone,
		"weekly_hours":         u.WeeklyHours,
		"is_admin":             u.IsAdmin,
		"active":               u.Active,
		"must_change_password": u.MustChangePassword,
		"created_at":           u.CreatedAt,
		"updated_at":           u.UpdatedAt,
	}
}

// CreateUser provisions a new user with a generated password and must_change_password=true. Requires administrator role.
func (s *Service) CreateUser(ctx context.Context, in CreateInput) (*User, string, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageUsers(p); err != nil {
		return nil, "", err
	}

	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" {
		return nil, "", ErrInvalidEmail
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, "", ErrInvalidName
	}
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	weeklyHours := in.WeeklyHours
	if weeklyHours == 0 {
		weeklyHours = 40
	}
	if weeklyHours < 0 || weeklyHours > 168 {
		return nil, "", ErrInvalidWeeklyHours
	}

	if existing, err := s.repo.GetByEmail(ctx, email); err == nil && existing != nil {
		return nil, "", ErrDuplicateEmail
	}

	password, err := auth.GeneratePassword()
	if err != nil {
		return nil, "", err
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, "", err
	}

	now := s.clock.Now()
	u := &User{
		WorkspaceID:        p.WorkspaceID,
		Email:              email,
		Name:               name,
		PasswordHash:       hash,
		Timezone:           tz,
		WeeklyHours:        weeklyHours,
		IsAdmin:            in.IsAdmin,
		Active:             true,
		MustChangePassword: true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	err = s.uow.Run(ctx, func(txCtx context.Context) error {
		if err := s.repo.Create(txCtx, u); err != nil {
			return err
		}
		return s.auditor.Record(txCtx, "user.create", "user", u.ID, map[string]any{
			"after": auditFields(u),
		})
	})
	if err != nil {
		return nil, "", err
	}

	return u, password, nil
}

// UpdateUser applies modifications to a user account, enforcing the last active admin invariant
// and cascading deactivation (stopping running timers and revoking OAuth and personal tokens). Requires administrator role.
func (s *Service) UpdateUser(ctx context.Context, in UpdateInput) (*User, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageUsers(p); err != nil {
		return nil, err
	}

	var result *User
	err := s.uow.Run(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetByID(txCtx, in.ID)
		if err != nil {
			return err
		}

		after := *before
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" {
				return ErrInvalidName
			}
			after.Name = name
		}
		if in.Timezone != nil {
			tz := strings.TrimSpace(*in.Timezone)
			if tz == "" {
				tz = "UTC"
			}
			after.Timezone = tz
		}
		if in.IsAdmin != nil {
			after.IsAdmin = *in.IsAdmin
		}
		if in.WeeklyHours != nil {
			if *in.WeeklyHours < 0 || *in.WeeklyHours > 168 {
				return ErrInvalidWeeklyHours
			}
			after.WeeklyHours = *in.WeeklyHours
		}
		if in.Active != nil {
			after.Active = *in.Active
		}

		// Enforce invariant: cannot demote or deactivate the last active admin
		if before.IsAdmin && before.Active && (!after.IsAdmin || !after.Active) {
			count, err := s.repo.CountActiveAdmins(txCtx)
			if err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastAdmin
			}
		}

		now := s.clock.Now()

		// Handle deactivation cascades
		const deactivationStopNote = "stopped on deactivation"
		var stoppedEntry *StoppedEntry
		if before.Active && !after.Active {
			if s.timerStopper != nil {
				stoppedEntry, err = s.timerStopper.StopRunningTimer(txCtx, in.ID, now, deactivationStopNote)
				if err != nil {
					return err
				}
			}
			if err := s.repo.RevokeAllOAuthTokens(txCtx, in.ID); err != nil {
				return err
			}
			if err := s.repo.RevokeAllAPITokens(txCtx, in.ID); err != nil {
				return err
			}
		}

		after.UpdatedAt = now
		if err := s.repo.Update(txCtx, &after); err != nil {
			return err
		}

		if err := s.auditor.Record(txCtx, "user.update", "user", in.ID, map[string]any{
			"before": auditFields(before),
			"after":  auditFields(&after),
		}); err != nil {
			return err
		}

		if stoppedEntry != nil {
			afterNote := stoppedEntry.Note
			if deactivationStopNote != "" {
				afterNote = deactivationStopNote
			}
			if err := s.auditor.Record(txCtx, "entry.stop", "entry", stoppedEntry.ID, map[string]any{
				"before": stoppedEntry.AuditFields(nil, stoppedEntry.Note, stoppedEntry.UpdatedAt),
				"after":  stoppedEntry.AuditFields(&now, afterNote, now),
			}); err != nil {
				return err
			}
		}

		result = &after
		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

// ResetPassword resets a user's password, invalidates all sessions and tokens, and marks must_change_password=true. Requires administrator role.
func (s *Service) ResetPassword(ctx context.Context, id uint) (string, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageUsers(p); err != nil {
		return "", err
	}

	var newPassword string
	err := s.uow.Run(ctx, func(txCtx context.Context) error {
		u, err := s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		before := auditFields(u)

		newPassword, err = auth.GeneratePassword()
		if err != nil {
			return err
		}

		hash, err := auth.HashPassword(newPassword)
		if err != nil {
			return err
		}

		u.PasswordHash = hash
		u.MustChangePassword = true
		u.UpdatedAt = s.clock.Now()

		if err := s.repo.Update(txCtx, u); err != nil {
			return err
		}

		if err := s.repo.DeleteUserSessionsExcept(txCtx, id, ""); err != nil {
			return err
		}

		if err := s.repo.RevokeAllOAuthTokens(txCtx, id); err != nil {
			return err
		}

		if err := s.repo.RevokeAllAPITokens(txCtx, id); err != nil {
			return err
		}

		if err := s.auditor.Record(txCtx, "user.password.reset", "user", id, map[string]any{
			"before": before,
		}); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return "", err
	}

	return newPassword, nil
}

// ChangeOwnPassword allows an authenticated user to change their own password upon verifying current password.
func (s *Service) ChangeOwnPassword(ctx context.Context, currentPass, newPass string) error {
	p, err := authz.Principal(ctx)
	if err != nil {
		return err
	}

	return s.uow.Run(ctx, func(txCtx context.Context) error {
		u, err := s.repo.GetByID(txCtx, p.UserID)
		if err != nil {
			return err
		}

		if !auth.VerifyPassword(u.PasswordHash, currentPass) {
			return ErrInvalidPassword
		}

		if len(newPass) < 8 {
			return ErrPasswordTooShort
		}

		hash, err := auth.HashPassword(newPass)
		if err != nil {
			return err
		}

		u.PasswordHash = hash
		u.MustChangePassword = false
		u.UpdatedAt = s.clock.Now()

		if err := s.repo.Update(txCtx, u); err != nil {
			return err
		}

		if err := s.repo.DeleteUserSessionsExcept(txCtx, u.ID, p.TokenID); err != nil {
			return err
		}

		if err := s.repo.RevokeAllOAuthTokens(txCtx, u.ID); err != nil {
			return err
		}

		if err := s.repo.RevokeAllAPITokens(txCtx, u.ID); err != nil {
			return err
		}

		if err := s.auditor.Record(txCtx, "user.password.change", "user", u.ID, map[string]any{
			"after": auditFields(u),
		}); err != nil {
			return err
		}

		return nil
	})
}

// GetProfile returns the profile of the current authenticated user along with their led team IDs.
func (s *Service) GetProfile(ctx context.Context) (*Profile, error) {
	p, err := authz.Principal(ctx)
	if err != nil {
		return nil, err
	}

	u, err := s.repo.GetByID(ctx, p.UserID)
	if err != nil {
		return nil, err
	}

	return &Profile{
		User:       *u,
		LedTeamIDs: p.LedTeamIDs,
	}, nil
}

// ListUsers returns all users in the workspace. Requires administrator role.
func (s *Service) ListUsers(ctx context.Context) ([]User, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckViewUsers(p); err != nil {
		return nil, err
	}

	return s.repo.List(ctx)
}

// CreatePersonalToken creates a new personal API token for the current user and returns the token and raw secret.
func (s *Service) CreatePersonalToken(ctx context.Context, name string) (*APIToken, string, error) {
	p, err := authz.Principal(ctx)
	if err != nil {
		return nil, "", err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", ErrInvalidTokenName
	}

	// A delegated token stays bound to its OAuth client and inherits the grant's scopes.
	clientID := ""
	scopes := []string{"tstamps.read", "tstamps.write"}
	if p.Source == "oauth" {
		if p.ClientID == "" {
			return nil, "", authz.ErrForbidden
		}
		clientID = p.ClientID
		scopes = []string{}
		for _, s := range []string{"tstamps.read", "tstamps.write"} {
			if p.HasScope(s) {
				scopes = append(scopes, s)
			}
		}
	}
	scopesJSON, _ := json.Marshal(scopes)

	token, hash, err := auth.NewAPIToken()
	if err != nil {
		return nil, "", err
	}

	now := s.clock.Now()
	t := &APIToken{
		WorkspaceID: p.WorkspaceID,
		UserID:      p.UserID,
		Name:        name,
		TokenHash:   hash,
		ClientID:    clientID,
		Scopes:      string(scopesJSON),
		CreatedAt:   now,
	}

	if err := s.uow.Run(ctx, func(txCtx context.Context) error {
		if err := s.repo.CreateAPIToken(txCtx, t); err != nil {
			return err
		}
		return s.auditor.Record(txCtx, "token.create", "token", t.ID, map[string]any{
			"name": name,
		})
	}); err != nil {
		return nil, "", err
	}

	return t, token, nil
}

// RevokePersonalToken revokes a personal API token belonging to the current user.
func (s *Service) RevokePersonalToken(ctx context.Context, id uint) error {
	p, err := authz.Principal(ctx)
	if err != nil {
		return err
	}

	return s.uow.Run(ctx, func(txCtx context.Context) error {
		if err := s.repo.RevokeAPIToken(txCtx, id, p.UserID); err != nil {
			return err
		}
		return s.auditor.Record(txCtx, "token.revoke", "token", id, nil)
	})
}

// ListPersonalTokens returns all personal API tokens for the current user.
func (s *Service) ListPersonalTokens(ctx context.Context) ([]APIToken, error) {
	p, err := authz.Principal(ctx)
	if err != nil {
		return nil, err
	}

	return s.repo.ListAPITokens(ctx, p.UserID)
}
