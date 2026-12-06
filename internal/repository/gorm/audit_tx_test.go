package gorm

import (
	"context"
	"errors"
	"testing"

	"github.com/havspect/tstamps/internal/audit"
	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/clock"
	"github.com/havspect/tstamps/internal/team"
	"github.com/havspect/tstamps/internal/user"
)

// failingRecorder stands in for the audit writer when its insert fails.
type failingRecorder struct {
	err error
}

func (r failingRecorder) Record(context.Context, string, string, uint, any) error {
	return r.err
}

func auditAdminCtx(workspaceID uint) context.Context {
	p := &auth.Principal{
		WorkspaceID: workspaceID,
		UserID:      1,
		Roles:       []string{auth.RoleAdmin},
	}
	return auth.WithPrincipal(WithWorkspaceID(context.Background(), workspaceID), p)
}

// An audit event that commits apart from its mutation is the failure ADR-0013
// forbids, so the writer refuses a context that carries no transaction.
func TestAuditRecordNeedsTransaction(t *testing.T) {
	db := newTestDB(t)
	repo := NewAuditRepository(db)
	ctx := WithWorkspaceID(context.Background(), 1)

	err := repo.Record(ctx, &audit.AuditEvent{
		Action:     "user.create",
		TargetType: "user",
		TargetID:   1,
	})
	if !errors.Is(err, ErrNoTransaction) {
		t.Fatalf("expected ErrNoTransaction outside a transaction, got %v", err)
	}

	var count int64
	db.Model(&AuditLog{}).Count(&count)
	if count != 0 {
		t.Errorf("expected no audit row outside a transaction, got %d", count)
	}
}

// The mutation rolls back when its event cannot be written.
func TestAuditFailureRollsBackTheMutation(t *testing.T) {
	db := newTestDB(t)
	uow := NewTxRunner(db)
	boom := errors.New("audit insert failed")
	recorder := failingRecorder{err: boom}
	ctx := auditAdminCtx(1)

	t.Run("user create", func(t *testing.T) {
		svc := user.New(NewUserRepository(db), uow, recorder, nil, clock.System{})
		_, _, err := svc.CreateUser(ctx, user.CreateInput{Email: "rollback@example.com", Name: "Rollback"})
		if !errors.Is(err, boom) {
			t.Fatalf("expected the audit error, got %v", err)
		}

		var count int64
		db.Model(&User{}).Where("email = ?", "rollback@example.com").Count(&count)
		if count != 0 {
			t.Errorf("expected no user row after the event failed, got %d", count)
		}
	})

	t.Run("team create", func(t *testing.T) {
		svc := team.New(NewTeamRepository(db), uow, nil, recorder, clock.System{})
		if _, err := svc.CreateTeam(ctx, "Rollback"); !errors.Is(err, boom) {
			t.Fatalf("expected the audit error, got %v", err)
		}

		var count int64
		db.Model(&Team{}).Where("name = ?", "Rollback").Count(&count)
		if count != 0 {
			t.Errorf("expected no team row after the event failed, got %d", count)
		}
	})
}
