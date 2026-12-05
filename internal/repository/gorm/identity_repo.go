package gorm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/oauth"
	"gorm.io/gorm"
)

// IdentityStore is the GORM adapter for auth.Store.
type IdentityStore struct {
	db *gorm.DB
}

// NewIdentityStore returns an IdentityStore backed by db.
func NewIdentityStore(db *gorm.DB) *IdentityStore {
	return &IdentityStore{db: db}
}

var _ auth.Store = (*IdentityStore)(nil)

// workspaceDB returns the request's database handle scoped to workspaceID. The
// named workspace wins over whatever the context carries, so an adapter call
// cannot read another tenant's row by way of a stale context.
func (s *IdentityStore) workspaceDB(ctx context.Context, workspaceID uint) *gorm.DB {
	return DBFrom(ctx, s.db).WithContext(WithWorkspaceID(ctx, workspaceID))
}

// bypassDB returns the request's database handle that may look across
// workspaces. Only credential lookups use it: a presented secret names no
// workspace, and finding that workspace is the point of the lookup.
func (s *IdentityStore) bypassDB(ctx context.Context) *gorm.DB {
	return DBFrom(ctx, s.db).WithContext(WithBypassTenancy(ctx))
}

// SessionByTokenHash returns the session stored under tokenHash, or
// auth.ErrNotFound. Expiry is not filtered here; the identity module decides.
func (s *IdentityStore) SessionByTokenHash(ctx context.Context, tokenHash string) (*auth.SessionRecord, error) {
	var row Session
	if err := s.bypassDB(ctx).Where("token_hash = ?", tokenHash).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, auth.ErrNotFound
		}
		return nil, err
	}
	return &auth.SessionRecord{
		WorkspaceID: row.WorkspaceID,
		UserID:      row.UserID,
		TokenHash:   row.TokenHash,
		ExpiresAt:   row.ExpiresAt,
		CreatedAt:   row.CreatedAt,
	}, nil
}

// PersonalTokenByTokenHash returns the unrevoked personal token stored under
// tokenHash, or auth.ErrNotFound. Unreadable scopes are a real error, never
// auth.ErrNotFound: the module must fail closed instead of falling through to
// the OAuth branch with a token whose rights cannot be read.
func (s *IdentityStore) PersonalTokenByTokenHash(ctx context.Context, tokenHash string) (*auth.PersonalToken, error) {
	var row APIToken
	if err := s.bypassDB(ctx).Where("token_hash = ? AND revoked_at IS NULL", tokenHash).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, auth.ErrNotFound
		}
		return nil, err
	}
	scopes := []string{auth.ScopeRead, auth.ScopeWrite}
	if row.Scopes != "" {
		var parsed []string
		if err := json.Unmarshal([]byte(row.Scopes), &parsed); err != nil {
			return nil, fmt.Errorf("personal token %d: unreadable scopes: %w", row.ID, err)
		}
		if len(parsed) == 0 {
			return nil, fmt.Errorf("personal token %d: scope list is empty", row.ID)
		}
		scopes = parsed
	}
	return &auth.PersonalToken{
		ID:          row.ID,
		WorkspaceID: row.WorkspaceID,
		UserID:      row.UserID,
		Scopes:      scopes,
	}, nil
}

// TouchPersonalToken records that the token was used at at. The caller does not
// know the token's workspace yet, so the row is addressed by id alone.
func (s *IdentityStore) TouchPersonalToken(ctx context.Context, id uint, at time.Time) error {
	return s.bypassDB(ctx).Model(&APIToken{}).Where("id = ?", id).Update("last_used_at", at).Error
}

// AccountByID returns the person with userID inside workspaceID, or
// auth.ErrNotFound.
func (s *IdentityStore) AccountByID(ctx context.Context, workspaceID, userID uint) (*auth.Account, error) {
	var row User
	if err := s.workspaceDB(ctx, workspaceID).Where("id = ?", userID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, auth.ErrNotFound
		}
		return nil, err
	}
	return accountFromUser(&row), nil
}

// AccountByEmail returns the person with email inside workspaceID, or
// auth.ErrNotFound. Email is unique per workspace and stored lowercased.
func (s *IdentityStore) AccountByEmail(ctx context.Context, workspaceID uint, email string) (*auth.Account, error) {
	var row User
	if err := s.workspaceDB(ctx, workspaceID).Where("email = ?", strings.ToLower(email)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, auth.ErrNotFound
		}
		return nil, err
	}
	return accountFromUser(&row), nil
}

func accountFromUser(u *User) *auth.Account {
	return &auth.Account{
		ID:                 u.ID,
		WorkspaceID:        u.WorkspaceID,
		Email:              u.Email,
		Name:               u.Name,
		Timezone:           u.Timezone,
		WeeklyHours:        u.WeeklyHours,
		IsAdmin:            u.IsAdmin,
		Active:             u.Active,
		MustChangePassword: u.MustChangePassword,
		PasswordHash:       u.PasswordHash,
	}
}

// LedTeamIDs returns the teams the person leads in workspaceID.
func (s *IdentityStore) LedTeamIDs(ctx context.Context, workspaceID, userID uint) ([]uint, error) {
	var ids []uint
	if err := s.workspaceDB(ctx, workspaceID).Model(&TeamMembership{}).
		Where("user_id = ? AND role = ?", userID, auth.RoleLead).
		Pluck("team_id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

// Memberships returns the teams the person belongs to in workspaceID, ordered
// by team ID so the answer is stable. A person with no team gets an empty
// slice, not nil.
func (s *IdentityStore) Memberships(ctx context.Context, workspaceID, userID uint) ([]auth.Membership, error) {
	type membershipRow struct {
		TeamID uint
		Team   string
		Role   string
	}
	var rows []membershipRow
	err := s.workspaceDB(ctx, workspaceID).
		Table("team_memberships").
		Select("team_memberships.team_id, teams.name AS team, team_memberships.role").
		Joins("JOIN teams ON teams.id = team_memberships.team_id").
		Where("team_memberships.user_id = ?", userID).
		Where("team_memberships.workspace_id = ?", workspaceID).
		Where("teams.workspace_id = ?", workspaceID).
		Order("team_memberships.team_id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]auth.Membership, 0, len(rows))
	for _, row := range rows {
		out = append(out, auth.Membership{TeamID: row.TeamID, TeamName: row.Team, Role: row.Role})
	}
	return out, nil
}

// CreateSession stores a login session in the workspace the record names.
func (s *IdentityStore) CreateSession(ctx context.Context, rec auth.SessionRecord) error {
	row := Session{
		WorkspaceID: rec.WorkspaceID,
		UserID:      rec.UserID,
		TokenHash:   rec.TokenHash,
		ExpiresAt:   rec.ExpiresAt,
		CreatedAt:   rec.CreatedAt,
	}
	return s.workspaceDB(ctx, rec.WorkspaceID).Create(&row).Error
}

// DeleteSession removes the session stored under tokenHash inside workspaceID.
func (s *IdentityStore) DeleteSession(ctx context.Context, workspaceID uint, tokenHash string) error {
	return s.workspaceDB(ctx, workspaceID).Where("token_hash = ?", tokenHash).Delete(&Session{}).Error
}

// OAuthGrantResolver turns an OAuth access token into the grant it stands for.
type OAuthGrantResolver struct {
	db       *gorm.DB
	provider *oauth.Provider
}

// NewOAuthGrantResolver returns an OAuthGrantResolver over db and provider. A
// nil provider authenticates no OAuth token.
func NewOAuthGrantResolver(db *gorm.DB, provider *oauth.Provider) *OAuthGrantResolver {
	return &OAuthGrantResolver{db: db, provider: provider}
}

var _ auth.GrantResolver = (*OAuthGrantResolver)(nil)

// ResolveGrant introspects rawToken and returns the grant behind it. An OAuth
// token is not looked up by its own hash: its signature only names a workspace,
// which the introspection must then run in. So an unscoped request first finds
// that workspace, then introspects inside it.
func (r *OAuthGrantResolver) ResolveGrant(ctx context.Context, rawToken string) (*auth.Grant, error) {
	if r == nil || r.provider == nil {
		return nil, auth.ErrUnauthenticated
	}

	introspectCtx := ctx
	workspaceID, scoped := WorkspaceIDFrom(ctx)
	if !scoped {
		sig := r.provider.Strategy().AccessTokenSignature(ctx, rawToken)
		var row OAuthAccessToken
		err := DBFrom(ctx, r.db).WithContext(WithBypassTenancy(ctx)).
			Where("signature_hash = ?", sig).First(&row).Error
		if err == nil && row.WorkspaceID > 0 {
			workspaceID = row.WorkspaceID
			introspectCtx = WithWorkspaceID(ctx, workspaceID)
		}
	}

	sess := oauth.NewSession(0, "", "")
	tokenType, accessReq, err := r.provider.IntrospectToken(introspectCtx, rawToken, oauth.AccessToken, sess)
	if err != nil || tokenType != oauth.AccessToken || accessReq == nil || sess.UserID == 0 {
		return nil, auth.ErrUnauthenticated
	}
	if workspaceID == 0 {
		// A live OAuth token that names no workspace cannot be turned into a
		// principal. Report a real failure so it is not mistaken for a bad
		// credential.
		return nil, fmt.Errorf("%w: oauth access token of user %d has no workspace", auth.ErrNoWorkspace, sess.UserID)
	}

	clientID := ""
	if client := accessReq.GetClient(); client != nil {
		clientID = client.GetID()
	}
	return &auth.Grant{
		WorkspaceID: workspaceID,
		UserID:      sess.UserID,
		TokenID:     accessReq.GetID(),
		ClientID:    clientID,
		Scopes:      accessReq.GetGrantedScopes(),
	}, nil
}
