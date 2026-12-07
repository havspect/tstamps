package team

import (
	"context"
	"strings"

	"github.com/havspect/tstamps/internal/audit"
	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/authz"
	"github.com/havspect/tstamps/internal/clock"
)

// Service coordinates team operations and membership lifecycle.
type Service struct {
	repo     Repository
	uow      UnitOfWork
	archiver ProjectArchiver
	auditor  audit.Recorder
	clock    clock.Clock
}

// New creates a new team Service.
func New(repo Repository, uow UnitOfWork, archiver ProjectArchiver, auditor audit.Recorder, clk clock.Clock) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &Service{
		repo:     repo,
		uow:      uow,
		archiver: archiver,
		auditor:  auditor,
		clock:    clk,
	}
}

// CreateTeam creates a new team and records an audit event. Requires administrator role.
func (s *Service) CreateTeam(ctx context.Context, name string) (*Team, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageTeam(p); err != nil {
		return nil, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrInvalidName
	}

	now := s.clock.Now()
	t := &Team{
		WorkspaceID: p.WorkspaceID,
		Name:        name,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.uow.Run(ctx, func(txCtx context.Context) error {
		if err := s.repo.Create(txCtx, t); err != nil {
			return err
		}
		return s.auditor.Record(txCtx, "team.create", "team", t.ID, map[string]any{
			"after": t,
		})
	}); err != nil {
		return nil, err
	}

	return t, nil
}

// RenameTeam renames an existing team and records an audit event. Requires administrator role.
func (s *Service) RenameTeam(ctx context.Context, id uint, name string) (*Team, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageTeam(p); err != nil {
		return nil, err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrInvalidName
	}

	var after Team
	if err := s.uow.Run(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}

		now := s.clock.Now()
		after = *before
		after.Name = name
		after.UpdatedAt = now

		if err := s.repo.Update(txCtx, &after); err != nil {
			return err
		}

		return s.auditor.Record(txCtx, "team.rename", "team", id, map[string]any{
			"before": before,
			"after":  &after,
		})
	}); err != nil {
		return nil, err
	}

	return &after, nil
}

// ArchiveTeam archives a team and cascades archiving to all of its projects. Requires administrator role.
func (s *Service) ArchiveTeam(ctx context.Context, id uint) error {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageTeam(p); err != nil {
		return err
	}

	return s.uow.Run(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetByID(txCtx, id)
		if err != nil {
			return err
		}
		if before.ArchivedAt != nil {
			return nil
		}

		now := s.clock.Now()
		if err := s.repo.Archive(txCtx, id, now); err != nil {
			return err
		}
		var archivedProjects []ArchivedProject
		if s.archiver != nil {
			archivedProjects, err = s.archiver.ArchiveProjectsByTeam(txCtx, id, now)
			if err != nil {
				return err
			}
		}

		if err := s.auditor.Record(txCtx, "team.archive", "team", id, map[string]any{
			"before": before,
			"after": map[string]any{
				"id":          id,
				"archived_at": now,
			},
		}); err != nil {
			return err
		}

		for _, proj := range archivedProjects {
			if err := s.auditor.Record(txCtx, "project.archive", "project", proj.ID, map[string]any{
				"before": proj.AuditFields(nil, proj.UpdatedAt),
				"after":  proj.AuditFields(&now, now),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReplaceMembers atomically replaces a team's memberships and records an audit event. Requires administrator role.
func (s *Service) ReplaceMembers(ctx context.Context, teamID uint, members []MembershipInput) error {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckManageTeam(p); err != nil {
		return err
	}

	if _, err := s.repo.GetByID(ctx, teamID); err != nil {
		return err
	}

	seen := make(map[uint]struct{}, len(members))
	for _, m := range members {
		if m.UserID == 0 {
			return ErrUnknownUser
		}
		if _, exists := seen[m.UserID]; exists {
			return ErrDuplicateMember
		}
		seen[m.UserID] = struct{}{}
		if m.Role != "lead" && m.Role != "member" {
			return ErrInvalidRole
		}
	}

	now := s.clock.Now()
	wsID := p.WorkspaceID

	domMembers := make([]Membership, 0, len(members))
	for _, m := range members {
		domMembers = append(domMembers, Membership{
			WorkspaceID: wsID,
			TeamID:      teamID,
			UserID:      m.UserID,
			Role:        m.Role,
			CreatedAt:   now,
		})
	}

	return s.uow.Run(ctx, func(txCtx context.Context) error {
		if err := s.repo.ReplaceMemberships(txCtx, teamID, domMembers); err != nil {
			return err
		}
		return s.auditor.Record(txCtx, "team.members.replace", "team", teamID, map[string]any{
			"members": domMembers,
		})
	})
}

// ListTeams lists all teams with their memberships. Requires admin or lead role.
func (s *Service) ListTeams(ctx context.Context, includeArchived bool) ([]TeamWithMembers, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckViewTeam(p, authz.Team{}); err != nil {
		return nil, err
	}

	return s.repo.List(ctx, includeArchived)
}

// GetByID returns the specified team. Requires admin or lead of the team.
func (s *Service) GetByID(ctx context.Context, id uint) (*Team, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckViewTeam(p, authz.Team{ID: id}); err != nil {
		return nil, err
	}

	return s.repo.GetByID(ctx, id)
}
