package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/authz"
	"github.com/havspect/tstamps/internal/clock"
)

// Service coordinates audit event creation and access control. It is the only
// writer of audit events.
type Service struct {
	repo  Repository
	clock clock.Clock
}

var _ Recorder = (*Service)(nil)

// New creates a new audit Service.
func New(repo Repository, clk clock.Clock) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &Service{
		repo:  repo,
		clock: clk,
	}
}

// Record creates and appends an AuditEvent using actor provenance from ctx.
func (s *Service) Record(ctx context.Context, action, targetType string, targetID uint, changes any) error {
	changesStr, err := encodeChanges(changes)
	if err != nil {
		return err
	}
	return s.repo.Record(ctx, s.event(ctx, action, targetType, targetID, changesStr))
}

// event is the one place that turns the caller's authority into stored
// provenance: the personal token, the OAuth grant, the role and the clock time.
func (s *Service) event(ctx context.Context, action, targetType string, targetID uint, changes string) *AuditEvent {
	var (
		wsID      uint
		actorUID  uint
		tokenID   *uint
		clientID  string
		grantID   string
		actorRole string
	)

	if p, ok := auth.PrincipalFrom(ctx); ok && p != nil {
		wsID = p.WorkspaceID
		actorUID = p.UserID
		clientID = p.ClientID
		actorRole = p.PrimaryRole()
		if p.Source == auth.SourceOAuth {
			// An OAuth principal's TokenID names the grant's request, not a
			// personal API token.
			grantID = p.TokenID
		} else if tid, err := strconv.ParseUint(p.TokenID, 10, 64); err == nil {
			parsed := uint(tid)
			tokenID = &parsed
		}
	}

	now := s.clock.Now()
	return &AuditEvent{
		WorkspaceID:   wsID,
		At:            now,
		ActorUserID:   actorUID,
		ActorTokenID:  tokenID,
		ActorClientID: clientID,
		ActorGrantID:  grantID,
		ActorRole:     actorRole,
		Action:        action,
		TargetType:    targetType,
		TargetID:      targetID,
		Changes:       changes,
		CreatedAt:     now,
	}
}

// encodeChanges renders the audited fields as the JSON stored in the event.
func encodeChanges(changes any) (string, error) {
	if changes == nil {
		return "{}", nil
	}
	switch v := changes.(type) {
	case string:
		if v != "" {
			return v, nil
		}
		return "{}", nil
	case []byte:
		if len(v) > 0 {
			return string(v), nil
		}
		return "{}", nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("marshal audit changes: %w", err)
		}
		return string(b), nil
	}
}

// Query retrieves audit events matching filter. Only administrators are authorized.
func (s *Service) Query(ctx context.Context, filter QueryFilter) ([]AuditEvent, error) {
	p, _ := auth.PrincipalFrom(ctx)
	if err := authz.CheckViewAudit(p); err != nil {
		return nil, err
	}

	if filter.Limit <= 0 {
		filter.Limit = 200
	} else if filter.Limit > 1000 {
		filter.Limit = 1000
	}

	return s.repo.Query(ctx, filter)
}
