package auth

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/havspect/tstamps/internal/clock"
)

// Errors the identity module returns. Adapters translate them; none of them
// carries a row, a query or a driver message.
var (
	// ErrNotFound means the store holds no such row.
	ErrNotFound = errors.New("auth: not found")
	// ErrUnauthenticated means the credential does not identify a live account.
	ErrUnauthenticated = errors.New("auth: credential does not authenticate")
	// ErrInvalidCredentials means the email and password do not match.
	ErrInvalidCredentials = errors.New("auth: email or password is incorrect")
	// ErrNoWorkspace means a workspace-scoped call arrived without a workspace.
	ErrNoWorkspace = errors.New("auth: no workspace for this request")
)

// CredentialKind names what a caller presented.
type CredentialKind string

const (
	// CredentialSession is the value of the session cookie.
	CredentialSession CredentialKind = "session"
	// CredentialBearer is an Authorization: Bearer secret. It is either a
	// personal token or an OAuth access token; this module decides which, so no
	// adapter has to guess.
	CredentialBearer CredentialKind = "bearer"
)

// Credential is what a caller presents to prove who they are. Secret is the raw
// cookie value or bearer token; only its hash is ever stored.
type Credential struct {
	Kind   CredentialKind
	Secret string
}

// Account is the persisted person behind a credential.
type Account struct {
	ID                 uint
	WorkspaceID        uint
	Email              string
	Name               string
	Timezone           string
	WeeklyHours        int
	IsAdmin            bool
	Active             bool
	MustChangePassword bool
	PasswordHash       string // never logged, never returned by an adapter
}

// SessionRecord is a stored login session.
type SessionRecord struct {
	WorkspaceID uint
	UserID      uint
	TokenHash   string
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

// PersonalToken is a stored personal access token. The store returns it only
// while it is unrevoked, so this module never sees a revoked token.
type PersonalToken struct {
	ID          uint
	WorkspaceID uint
	UserID      uint
	Scopes      []string
}

// Grant is what an OAuth access token stands for.
type Grant struct {
	WorkspaceID uint
	UserID      uint
	TokenID     string
	ClientID    string
	Scopes      []string
}

// Membership is one team a person belongs to.
type Membership struct {
	TeamID   uint
	TeamName string
	Role     string
}

// Profile is a person's own record, for the "who am I" answer.
type Profile struct {
	Account     Account
	Memberships []Membership
}

// Session is a session to hand to the client. Token is the raw secret and is
// shown once; the store keeps only its hash.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

// Store is the persistence seam for identity. The implementation lives in
// internal/repository/gorm; nothing in this package knows about SQL.
//
// Known gap, kept as it was before this module existed: a personal token is
// filtered on revocation only. Its ExpiresAt column is not enforced anywhere.
type Store interface {
	SessionByTokenHash(ctx context.Context, tokenHash string) (*SessionRecord, error)
	PersonalTokenByTokenHash(ctx context.Context, tokenHash string) (*PersonalToken, error)
	TouchPersonalToken(ctx context.Context, id uint, at time.Time) error
	AccountByID(ctx context.Context, workspaceID, userID uint) (*Account, error)
	AccountByEmail(ctx context.Context, workspaceID uint, email string) (*Account, error)
	LedTeamIDs(ctx context.Context, workspaceID, userID uint) ([]uint, error)
	Memberships(ctx context.Context, workspaceID, userID uint) ([]Membership, error)
	CreateSession(ctx context.Context, rec SessionRecord) error
	DeleteSession(ctx context.Context, workspaceID uint, tokenHash string) error
}

// GrantResolver turns a raw OAuth access token into the grant it stands for.
type GrantResolver interface {
	ResolveGrant(ctx context.Context, rawToken string) (*Grant, error)
}

// Service resolves credentials to principals and owns the session lifecycle.
// It is the only place that decides who a caller is.
type Service struct {
	store  Store
	grants GrantResolver
	clock  clock.Clock
}

// NewService returns an identity service over store and grants. A nil grants
// resolver means OAuth access tokens do not authenticate.
func NewService(store Store, grants GrantResolver, clk clock.Clock) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &Service{store: store, grants: grants, clock: clk}
}

// Resolve turns a credential into the principal it stands for. It returns
// ErrUnauthenticated when the credential identifies nobody, and a real error
// when the store fails, so an adapter can tell a bad credential from a broken
// database.
func (s *Service) Resolve(ctx context.Context, cred Credential) (*Principal, error) {
	if cred.Secret == "" {
		return nil, ErrUnauthenticated
	}
	switch cred.Kind {
	case CredentialSession:
		return s.resolveSession(ctx, cred.Secret)
	case CredentialBearer:
		return s.resolveBearer(ctx, cred.Secret)
	default:
		return nil, ErrUnauthenticated
	}
}

func (s *Service) resolveSession(ctx context.Context, secret string) (*Principal, error) {
	rec, err := s.store.SessionByTokenHash(ctx, HashToken(secret))
	if err != nil {
		return nil, hideNotFound(err, ErrUnauthenticated)
	}
	if rec == nil || !s.clock.Now().Before(rec.ExpiresAt) {
		return nil, ErrUnauthenticated
	}
	acc, err := s.store.AccountByID(ctx, rec.WorkspaceID, rec.UserID)
	if err != nil {
		return nil, hideNotFound(err, ErrUnauthenticated)
	}
	return s.principal(ctx, acc, SourceSession, rec.TokenHash, []string{ScopeRead, ScopeWrite}, "")
}

func (s *Service) resolveBearer(ctx context.Context, secret string) (*Principal, error) {
	tok, err := s.store.PersonalTokenByTokenHash(ctx, HashToken(secret))
	switch {
	case err == nil && tok != nil:
		acc, err := s.store.AccountByID(ctx, tok.WorkspaceID, tok.UserID)
		if err != nil {
			return nil, hideNotFound(err, ErrUnauthenticated)
		}
		p, err := s.principal(ctx, acc, SourceBearer, strconv.FormatUint(uint64(tok.ID), 10), tok.Scopes, "")
		if err != nil {
			return nil, err
		}
		// Only a token that authenticated counts as used.
		_ = s.store.TouchPersonalToken(ctx, tok.ID, s.clock.Now())
		return p, nil
	case err != nil && !errors.Is(err, ErrNotFound):
		return nil, err
	}

	if s.grants == nil {
		return nil, ErrUnauthenticated
	}
	grant, err := s.grants.ResolveGrant(ctx, secret)
	if err != nil {
		return nil, hideNotFound(err, ErrUnauthenticated)
	}
	if grant == nil {
		return nil, ErrUnauthenticated
	}
	acc, err := s.store.AccountByID(ctx, grant.WorkspaceID, grant.UserID)
	if err != nil {
		return nil, hideNotFound(err, ErrUnauthenticated)
	}
	return s.principal(ctx, acc, SourceOAuth, grant.TokenID, grant.Scopes, grant.ClientID)
}

// principal builds the identity for a live account. An account that is missing
// or deactivated authenticates nobody.
func (s *Service) principal(ctx context.Context, acc *Account, source, tokenID string, scopes []string, clientID string) (*Principal, error) {
	if acc == nil || !acc.Active {
		return nil, ErrUnauthenticated
	}
	led, err := s.store.LedTeamIDs(ctx, acc.WorkspaceID, acc.ID)
	if err != nil {
		return nil, hideNotFound(err, ErrUnauthenticated)
	}
	roles := make([]string, 0, 2)
	if acc.IsAdmin {
		roles = append(roles, RoleAdmin)
	} else {
		roles = append(roles, RoleMember)
	}
	if len(led) > 0 {
		roles = append(roles, RoleLead)
	}
	return &Principal{
		WorkspaceID:        acc.WorkspaceID,
		UserID:             acc.ID,
		Email:              acc.Email,
		Roles:              roles,
		Scopes:             scopes,
		ClientID:           clientID,
		TokenID:            tokenID,
		Source:             source,
		LedTeamIDs:         led,
		MustChangePassword: acc.MustChangePassword,
	}, nil
}

// Login verifies an email and password inside one workspace and starts a
// session. Email is unique per workspace, so a caller without a workspace
// cannot be told which account it meant.
func (s *Service) Login(ctx context.Context, workspaceID uint, email, password string) (*Principal, *Session, error) {
	if workspaceID == 0 {
		return nil, nil, ErrNoWorkspace
	}
	acc, err := s.store.AccountByEmail(ctx, workspaceID, strings.ToLower(strings.TrimSpace(email)))
	if err != nil {
		return nil, nil, hideNotFound(err, ErrInvalidCredentials)
	}
	if acc == nil || !acc.Active || !VerifyPassword(acc.PasswordHash, password) {
		return nil, nil, ErrInvalidCredentials
	}
	p, err := s.principal(ctx, acc, SourceSession, "", []string{ScopeRead, ScopeWrite}, "")
	if err != nil {
		return nil, nil, err
	}
	sess, err := s.IssueSession(ctx, acc.WorkspaceID, acc.ID)
	if err != nil {
		return nil, nil, err
	}
	// Carry the session's hash, so this principal can end the session it opened.
	p.TokenID = HashToken(sess.Token)
	return p, sess, nil
}

// IssueSession starts a session for a person the caller has already
// established, such as the admin a signup just created.
func (s *Service) IssueSession(ctx context.Context, workspaceID, userID uint) (*Session, error) {
	if workspaceID == 0 || userID == 0 {
		return nil, ErrNoWorkspace
	}
	token, hash, err := NewSessionToken()
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	expires := now.Add(SessionTTL)
	rec := SessionRecord{
		WorkspaceID: workspaceID,
		UserID:      userID,
		TokenHash:   hash,
		ExpiresAt:   expires,
		CreatedAt:   now,
	}
	if err := s.store.CreateSession(ctx, rec); err != nil {
		return nil, err
	}
	return &Session{Token: token, ExpiresAt: expires}, nil
}

// Logout ends the session a principal came from. A principal that arrived on a
// token has no session to end, so this is a no-op for it.
func (s *Service) Logout(ctx context.Context, p *Principal) error {
	if p == nil {
		return ErrUnauthenticated
	}
	if p.Source != SourceSession || p.TokenID == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, p.WorkspaceID, p.TokenID)
}

// Profile returns the signed-in person's own record and team memberships.
func (s *Service) Profile(ctx context.Context, p *Principal) (*Profile, error) {
	if p == nil {
		return nil, ErrUnauthenticated
	}
	acc, err := s.store.AccountByID(ctx, p.WorkspaceID, p.UserID)
	if err != nil {
		return nil, err
	}
	members, err := s.store.Memberships(ctx, p.WorkspaceID, p.UserID)
	if err != nil {
		return nil, err
	}
	return &Profile{Account: *acc, Memberships: members}, nil
}

// hideNotFound replaces a missing row with the answer the caller may see, and
// lets a real failure through so an adapter can log it.
func hideNotFound(err error, replacement error) error {
	if errors.Is(err, ErrNotFound) {
		return replacement
	}
	return err
}
