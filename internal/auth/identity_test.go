package auth

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"
)

var testNow = time.Date(2026, 3, 4, 9, 30, 0, 0, time.UTC)

const (
	testWorkspaceID   = 7
	testUserID        = 11
	testSessionSecret = "session-cookie-value"
	testBearerSecret  = "ts_personal_token_value"
	testPassword      = "correct-horse-battery-staple"
)

// hashForTest returns the stored form of password for a seeded account.
func hashForTest(t *testing.T, password string) string {
	t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword(%q) error = %v, want nil", password, err)
	}
	return hash
}

func TestService_Resolve_Session(t *testing.T) {
	ctx := context.Background()
	sessionCred := Credential{Kind: CredentialSession, Secret: testSessionSecret}
	liveAccount := Account{
		ID:                 testUserID,
		WorkspaceID:        testWorkspaceID,
		Email:              "ada@example.com",
		Name:               "Ada Lovelace",
		Active:             true,
		MustChangePassword: true,
	}
	liveSession := SessionRecord{
		WorkspaceID: testWorkspaceID,
		UserID:      testUserID,
		TokenHash:   HashToken(testSessionSecret),
		ExpiresAt:   testNow.Add(time.Hour),
		CreatedAt:   testNow.Add(-time.Hour),
	}

	t.Run("live session resolves to its account", func(t *testing.T) {
		store := newFakeStore()
		store.addAccount(liveAccount)
		store.addSession(liveSession)
		svc := NewService(store, nil, fixedClock{now: testNow})

		got, err := svc.Resolve(ctx, sessionCred)
		if err != nil {
			t.Fatalf("Resolve() error = %v, want nil", err)
		}
		if got.WorkspaceID != testWorkspaceID || got.UserID != testUserID {
			t.Errorf("Resolve() workspace/user = %d/%d, want %d/%d", got.WorkspaceID, got.UserID, testWorkspaceID, testUserID)
		}
		if got.Email != liveAccount.Email {
			t.Errorf("Resolve() email = %q, want %q", got.Email, liveAccount.Email)
		}
		if got.Source != SourceSession {
			t.Errorf("Resolve() source = %q, want %q", got.Source, SourceSession)
		}
		if got.TokenID != liveSession.TokenHash {
			t.Errorf("Resolve() token id = %q, want the stored hash %q", got.TokenID, liveSession.TokenHash)
		}
		if want := []string{ScopeRead, ScopeWrite}; !slices.Equal(got.Scopes, want) {
			t.Errorf("Resolve() scopes = %v, want %v", got.Scopes, want)
		}
		if !got.MustChangePassword {
			t.Error("Resolve() must change password = false, want true")
		}
		if got.ClientID != "" {
			t.Errorf("Resolve() client id = %q, want empty", got.ClientID)
		}
		if n := store.called(methodAccountByID); n != 1 {
			t.Errorf("AccountByID called %d times, want 1", n)
		}
	})

	t.Run("only a session that expires later is live", func(t *testing.T) {
		tests := []struct {
			name      string
			expiresAt time.Time
			wantErr   error
		}{
			{"expired an hour ago", testNow.Add(-time.Hour), ErrUnauthenticated},
			{"expires at this instant", testNow, ErrUnauthenticated},
			{"expires in one second", testNow.Add(time.Second), nil},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeStore()
				store.addAccount(liveAccount)
				rec := liveSession
				rec.ExpiresAt = tc.expiresAt
				store.addSession(rec)
				svc := NewService(store, nil, fixedClock{now: testNow})

				_, err := svc.Resolve(ctx, sessionCred)
				if tc.wantErr != nil {
					if !errors.Is(err, tc.wantErr) {
						t.Fatalf("Resolve() error = %v, want %v", err, tc.wantErr)
					}
					if n := store.called(methodAccountByID); n != 0 {
						t.Errorf("AccountByID called %d times for an expired session, want 0", n)
					}
					return
				}
				if err != nil {
					t.Fatalf("Resolve() error = %v, want nil", err)
				}
			})
		}
	})

	t.Run("unknown token hash authenticates nobody", func(t *testing.T) {
		store := newFakeStore()
		store.addAccount(liveAccount)
		svc := NewService(store, nil, fixedClock{now: testNow})

		_, err := svc.Resolve(ctx, sessionCred)
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("Resolve() error = %v, want %v", err, ErrUnauthenticated)
		}
		if n := store.called(methodAccountByID); n != 0 {
			t.Errorf("AccountByID called %d times, want 0", n)
		}
	})

	t.Run("deactivated account authenticates nobody", func(t *testing.T) {
		inactive := liveAccount
		inactive.Active = false
		store := newFakeStore()
		store.addAccount(inactive)
		store.addSession(liveSession)
		svc := NewService(store, nil, fixedClock{now: testNow})

		_, err := svc.Resolve(ctx, sessionCred)
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("Resolve() error = %v, want %v", err, ErrUnauthenticated)
		}
		if n := store.called(methodLedTeamIDs); n != 0 {
			t.Errorf("LedTeamIDs called %d times for a deactivated account, want 0", n)
		}
	})

	t.Run("a store failure is not turned into ErrUnauthenticated", func(t *testing.T) {
		dbErr := errors.New("connection reset by peer")
		tests := []struct {
			name   string
			method string
		}{
			{"session lookup", methodSessionByTokenHash},
			{"account lookup", methodAccountByID},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeStore()
				store.addAccount(liveAccount)
				store.addSession(liveSession)
				store.fail(tc.method, dbErr)
				svc := NewService(store, nil, fixedClock{now: testNow})

				_, err := svc.Resolve(ctx, sessionCred)
				if !errors.Is(err, dbErr) {
					t.Fatalf("Resolve() error = %v, want it to be %v", err, dbErr)
				}
				if errors.Is(err, ErrUnauthenticated) {
					t.Error("Resolve() error is ErrUnauthenticated, want the store error")
				}
			})
		}
	})

	t.Run("roles come from the account and its led teams", func(t *testing.T) {
		tests := []struct {
			name     string
			isAdmin  bool
			ledTeams []uint
			want     []string
		}{
			{"admin without led teams", true, nil, []string{RoleAdmin}},
			{"member without led teams", false, nil, []string{RoleMember}},
			{"member leading teams", false, []uint{3, 5}, []string{RoleMember, RoleLead}},
			{"admin leading a team", true, []uint{3}, []string{RoleAdmin, RoleLead}},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				acc := liveAccount
				acc.IsAdmin = tc.isAdmin
				store := newFakeStore()
				store.addAccount(acc)
				store.addSession(liveSession)
				store.setLedTeams(testWorkspaceID, testUserID, tc.ledTeams)
				svc := NewService(store, nil, fixedClock{now: testNow})

				got, err := svc.Resolve(ctx, sessionCred)
				if err != nil {
					t.Fatalf("Resolve() error = %v, want nil", err)
				}
				if !slices.Equal(got.Roles, tc.want) {
					t.Errorf("Resolve() roles = %v, want %v", got.Roles, tc.want)
				}
				if !slices.Equal(got.LedTeamIDs, tc.ledTeams) {
					t.Errorf("Resolve() led team ids = %v, want %v", got.LedTeamIDs, tc.ledTeams)
				}
			})
		}
	})
}

func TestService_Resolve_Bearer_PersonalToken(t *testing.T) {
	ctx := context.Background()
	account := Account{ID: testUserID, WorkspaceID: testWorkspaceID, Email: "ada@example.com", Active: true}

	tests := []struct {
		name       string
		token      PersonalToken
		wantScopes []string
	}{
		{
			name:       "scopes come from the store",
			token:      PersonalToken{ID: 42, WorkspaceID: testWorkspaceID, UserID: testUserID, Scopes: []string{ScopeRead}},
			wantScopes: []string{ScopeRead},
		},
		{
			name:       "empty scopes stay empty",
			token:      PersonalToken{ID: 43, WorkspaceID: testWorkspaceID, UserID: testUserID},
			wantScopes: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			store.addAccount(account)
			store.addPersonalToken(testBearerSecret, tc.token)
			grants := &fakeGrants{grant: &Grant{WorkspaceID: testWorkspaceID, UserID: testUserID, TokenID: "grant-1"}}
			svc := NewService(store, grants, fixedClock{now: testNow})

			got, err := svc.Resolve(ctx, Credential{Kind: CredentialBearer, Secret: testBearerSecret})
			if err != nil {
				t.Fatalf("Resolve() error = %v, want nil", err)
			}
			if got.Source != SourceBearer {
				t.Errorf("Resolve() source = %q, want %q", got.Source, SourceBearer)
			}
			wantTokenID := strconv.FormatUint(uint64(tc.token.ID), 10)
			if got.TokenID != wantTokenID {
				t.Errorf("Resolve() token id = %q, want %q", got.TokenID, wantTokenID)
			}
			if !slices.Equal(got.Scopes, tc.wantScopes) {
				t.Errorf("Resolve() scopes = %v, want %v", got.Scopes, tc.wantScopes)
			}
			if len(got.Scopes) != len(tc.wantScopes) {
				t.Errorf("Resolve() scope count = %d, want %d", len(got.Scopes), len(tc.wantScopes))
			}
			if got.ClientID != "" {
				t.Errorf("Resolve() client id = %q, want empty for a personal token", got.ClientID)
			}
			if n := store.called(methodTouchPersonalToken); n != 1 {
				t.Errorf("TouchPersonalToken called %d times, want 1", n)
			}
			if len(store.touchedTokens) != 1 {
				t.Fatalf("TouchPersonalToken recorded %d tokens, want 1", len(store.touchedTokens))
			}
			if got := store.touchedTokens[0]; got.id != tc.token.ID || !got.at.Equal(testNow) {
				t.Errorf("TouchPersonalToken(id=%d, at=%v), want (%d, %v)", got.id, got.at, tc.token.ID, testNow)
			}
			if grants.calls != 0 {
				t.Errorf("ResolveGrant called %d times for a personal token, want 0", grants.calls)
			}
		})
	}
}

func TestService_Resolve_Bearer_OAuthGrant(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	store.addAccount(Account{ID: testUserID, WorkspaceID: testWorkspaceID, Email: "ada@example.com", Active: true})
	grants := &fakeGrants{grant: &Grant{
		WorkspaceID: testWorkspaceID,
		UserID:      testUserID,
		TokenID:     "grant-1",
		ClientID:    "cli-client",
		Scopes:      []string{ScopeRead, ScopeWrite},
	}}
	svc := NewService(store, grants, fixedClock{now: testNow})

	got, err := svc.Resolve(ctx, Credential{Kind: CredentialBearer, Secret: testBearerSecret})
	if err != nil {
		t.Fatalf("Resolve() error = %v, want nil", err)
	}
	if got.Source != SourceOAuth {
		t.Errorf("Resolve() source = %q, want %q", got.Source, SourceOAuth)
	}
	if got.ClientID != "cli-client" {
		t.Errorf("Resolve() client id = %q, want %q", got.ClientID, "cli-client")
	}
	if got.TokenID != "grant-1" {
		t.Errorf("Resolve() token id = %q, want %q", got.TokenID, "grant-1")
	}
	if want := []string{ScopeRead, ScopeWrite}; !slices.Equal(got.Scopes, want) {
		t.Errorf("Resolve() scopes = %v, want %v", got.Scopes, want)
	}
	if n := store.called(methodTouchPersonalToken); n != 0 {
		t.Errorf("TouchPersonalToken called %d times for an OAuth grant, want 0", n)
	}
	if grants.calls != 1 {
		t.Fatalf("ResolveGrant called %d times, want 1", grants.calls)
	}
	if grants.seen[0] != testBearerSecret {
		t.Errorf("ResolveGrant saw %q, want %q", grants.seen[0], testBearerSecret)
	}
}

func TestService_Resolve_Bearer_Errors(t *testing.T) {
	ctx := context.Background()
	bearerCred := Credential{Kind: CredentialBearer, Secret: testBearerSecret}
	account := Account{ID: testUserID, WorkspaceID: testWorkspaceID, Email: "ada@example.com", Active: true}

	t.Run("a personal token lookup failure stops before the grant resolver", func(t *testing.T) {
		dbErr := errors.New("db is down")
		store := newFakeStore()
		store.addAccount(account)
		store.fail(methodPersonalTokenByTokenHash, dbErr)
		grants := &fakeGrants{grant: &Grant{WorkspaceID: testWorkspaceID, UserID: testUserID, TokenID: "grant-1"}}
		svc := NewService(store, grants, fixedClock{now: testNow})

		_, err := svc.Resolve(ctx, bearerCred)
		if !errors.Is(err, dbErr) {
			t.Fatalf("Resolve() error = %v, want it to be %v", err, dbErr)
		}
		if errors.Is(err, ErrUnauthenticated) {
			t.Error("Resolve() error is ErrUnauthenticated, want the store error")
		}
		if grants.calls != 0 {
			t.Errorf("ResolveGrant called %d times after a store failure, want 0", grants.calls)
		}
		if n := store.called(methodAccountByID); n != 0 {
			t.Errorf("AccountByID called %d times, want 0", n)
		}
		if n := store.called(methodTouchPersonalToken); n != 0 {
			t.Errorf("TouchPersonalToken called %d times, want 0", n)
		}
	})

	t.Run("a grant resolver that finds nothing authenticates nobody", func(t *testing.T) {
		tests := []struct {
			name   string
			grants *fakeGrants
		}{
			{"grant resolver returns ErrNotFound", &fakeGrants{err: ErrNotFound}},
			{"grant resolver returns no grant", &fakeGrants{}},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeStore()
				store.addAccount(account)
				svc := NewService(store, tc.grants, fixedClock{now: testNow})

				_, err := svc.Resolve(ctx, bearerCred)
				if !errors.Is(err, ErrUnauthenticated) {
					t.Fatalf("Resolve() error = %v, want %v", err, ErrUnauthenticated)
				}
				if tc.grants.calls != 1 {
					t.Errorf("ResolveGrant called %d times, want 1", tc.grants.calls)
				}
				if n := store.called(methodAccountByID); n != 0 {
					t.Errorf("AccountByID called %d times, want 0", n)
				}
			})
		}
	})

	t.Run("without a grant resolver a bearer is only a personal token", func(t *testing.T) {
		store := newFakeStore()
		store.addAccount(account)
		svc := NewService(store, nil, fixedClock{now: testNow})

		_, err := svc.Resolve(ctx, bearerCred)
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("Resolve() error = %v, want %v", err, ErrUnauthenticated)
		}
		if n := store.called(methodPersonalTokenByTokenHash); n != 1 {
			t.Errorf("PersonalTokenByTokenHash called %d times, want 1", n)
		}
		if n := store.called(methodAccountByID); n != 0 {
			t.Errorf("AccountByID called %d times, want 0", n)
		}
	})
}

func TestService_Resolve_RejectsUnusableCredentials(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		cred Credential
	}{
		{"empty session secret", Credential{Kind: CredentialSession}},
		{"empty bearer secret", Credential{Kind: CredentialBearer}},
		{"unknown credential kind", Credential{Kind: CredentialKind("magic"), Secret: "s3cret"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			svc := NewService(store, &fakeGrants{grant: &Grant{}}, fixedClock{now: testNow})

			_, err := svc.Resolve(ctx, tc.cred)
			if !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("Resolve() error = %v, want %v", err, ErrUnauthenticated)
			}
			if n := store.called(methodSessionByTokenHash); n != 0 {
				t.Errorf("SessionByTokenHash called %d times, want 0", n)
			}
			if n := store.called(methodPersonalTokenByTokenHash); n != 0 {
				t.Errorf("PersonalTokenByTokenHash called %d times, want 0", n)
			}
		})
	}
}

func TestService_Login(t *testing.T) {
	ctx := context.Background()
	passwordHash := hashForTest(t, testPassword)
	activeAccount := Account{
		ID:           testUserID,
		WorkspaceID:  testWorkspaceID,
		Email:        "ada@example.com",
		Name:         "Ada Lovelace",
		Active:       true,
		PasswordHash: passwordHash,
	}
	inactiveAccount := activeAccount
	inactiveAccount.Active = false

	tests := []struct {
		name        string
		workspaceID uint
		account     *Account
		password    string
		wantErr     error
	}{
		{"happy path", testWorkspaceID, &activeAccount, testPassword, nil},
		{"wrong password", testWorkspaceID, &activeAccount, "wrong-password", ErrInvalidCredentials},
		{"unknown email", testWorkspaceID, nil, testPassword, ErrInvalidCredentials},
		{"deactivated account", testWorkspaceID, &inactiveAccount, testPassword, ErrInvalidCredentials},
		{"no workspace", 0, &activeAccount, testPassword, ErrNoWorkspace},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			if tc.account != nil {
				store.addAccount(*tc.account)
			}
			svc := NewService(store, nil, fixedClock{now: testNow})

			got, sess, err := svc.Login(ctx, tc.workspaceID, "ada@example.com", tc.password)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Login() error = %v, want %v", err, tc.wantErr)
				}
				if got != nil || sess != nil {
					t.Errorf("Login() = (%v, %v), want (nil, nil)", got, sess)
				}
				if n := store.called(methodCreateSession); n != 0 {
					t.Errorf("CreateSession called %d times, want 0", n)
				}
				if tc.workspaceID == 0 {
					if n := store.called(methodAccountByEmail); n != 0 {
						t.Errorf("AccountByEmail called %d times without a workspace, want 0", n)
					}
				}
				return
			}

			if err != nil {
				t.Fatalf("Login() error = %v, want nil", err)
			}
			if got == nil || sess == nil {
				t.Fatalf("Login() = (%v, %v), want a principal and a session", got, sess)
			}
			if got.Source != SourceSession {
				t.Errorf("Login() source = %q, want %q", got.Source, SourceSession)
			}
			// The principal must be able to end the session Login just opened,
			// so it carries that session's stored hash.
			if want := HashToken(sess.Token); got.TokenID != want {
				t.Errorf("Login() token id = %q, want the new session hash %q", got.TokenID, want)
			}
			if got.WorkspaceID != testWorkspaceID || got.UserID != testUserID {
				t.Errorf("Login() workspace/user = %d/%d, want %d/%d", got.WorkspaceID, got.UserID, testWorkspaceID, testUserID)
			}
			if want := []string{ScopeRead, ScopeWrite}; !slices.Equal(got.Scopes, want) {
				t.Errorf("Login() scopes = %v, want %v", got.Scopes, want)
			}
			if want := []string{RoleMember}; !slices.Equal(got.Roles, want) {
				t.Errorf("Login() roles = %v, want %v", got.Roles, want)
			}

			wantExpires := testNow.Add(SessionTTL)
			if !sess.ExpiresAt.Equal(wantExpires) {
				t.Errorf("Login() session expires at %v, want %v", sess.ExpiresAt, wantExpires)
			}
			if len(store.createdSessions) != 1 {
				t.Fatalf("CreateSession recorded %d sessions, want 1", len(store.createdSessions))
			}
			rec := store.createdSessions[0]
			if want := HashToken(sess.Token); rec.TokenHash != want {
				t.Errorf("CreateSession got token hash %q, want the hash of the returned token %q", rec.TokenHash, want)
			}
			if rec.TokenHash == sess.Token {
				t.Error("CreateSession got the raw token, want its hash")
			}
			if !rec.ExpiresAt.Equal(wantExpires) {
				t.Errorf("CreateSession got expires at %v, want %v", rec.ExpiresAt, wantExpires)
			}
			if !rec.CreatedAt.Equal(testNow) {
				t.Errorf("CreateSession got created at %v, want %v", rec.CreatedAt, testNow)
			}
			if rec.WorkspaceID != testWorkspaceID || rec.UserID != testUserID {
				t.Errorf("CreateSession got workspace/user %d/%d, want %d/%d", rec.WorkspaceID, rec.UserID, testWorkspaceID, testUserID)
			}
		})
	}
}

func TestService_Login_LowercasesAndTrimsEmail(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	store.addAccount(Account{
		ID:           testUserID,
		WorkspaceID:  testWorkspaceID,
		Email:        "ada@example.com",
		Active:       true,
		PasswordHash: hashForTest(t, testPassword),
	})
	svc := NewService(store, nil, fixedClock{now: testNow})

	if _, _, err := svc.Login(ctx, testWorkspaceID, "  Ada@Example.COM  ", testPassword); err != nil {
		t.Fatalf("Login() error = %v, want nil", err)
	}
	if len(store.lookedUpEmails) != 1 {
		t.Fatalf("AccountByEmail called %d times, want 1", len(store.lookedUpEmails))
	}
	if got, want := store.lookedUpEmails[0], "ada@example.com"; got != want {
		t.Errorf("AccountByEmail got email %q, want %q", got, want)
	}
}

func TestService_Login_StoreErrorSurfaces(t *testing.T) {
	ctx := context.Background()
	dbErr := errors.New("db is down")
	store := newFakeStore()
	store.fail(methodAccountByEmail, dbErr)
	svc := NewService(store, nil, fixedClock{now: testNow})

	_, _, err := svc.Login(ctx, testWorkspaceID, "ada@example.com", testPassword)
	if !errors.Is(err, dbErr) {
		t.Fatalf("Login() error = %v, want it to be %v", err, dbErr)
	}
	if errors.Is(err, ErrInvalidCredentials) {
		t.Error("Login() error is ErrInvalidCredentials, want the store error")
	}
	if n := store.called(methodCreateSession); n != 0 {
		t.Errorf("CreateSession called %d times, want 0", n)
	}
}

func TestService_IssueSession(t *testing.T) {
	ctx := context.Background()

	t.Run("requires a workspace and a user", func(t *testing.T) {
		tests := []struct {
			name        string
			workspaceID uint
			userID      uint
		}{
			{"no workspace", 0, testUserID},
			{"no user", testWorkspaceID, 0},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeStore()
				svc := NewService(store, nil, fixedClock{now: testNow})

				sess, err := svc.IssueSession(ctx, tc.workspaceID, tc.userID)
				if !errors.Is(err, ErrNoWorkspace) {
					t.Fatalf("IssueSession() error = %v, want %v", err, ErrNoWorkspace)
				}
				if sess != nil {
					t.Errorf("IssueSession() session = %v, want nil", sess)
				}
				if n := store.called(methodCreateSession); n != 0 {
					t.Errorf("CreateSession called %d times, want 0", n)
				}
			})
		}
	})

	t.Run("stores the hash, not the raw token", func(t *testing.T) {
		store := newFakeStore()
		svc := NewService(store, nil, fixedClock{now: testNow})

		sess, err := svc.IssueSession(ctx, testWorkspaceID, testUserID)
		if err != nil {
			t.Fatalf("IssueSession() error = %v, want nil", err)
		}
		if sess.Token == "" {
			t.Error("IssueSession() token = empty, want a raw token")
		}
		wantExpires := testNow.Add(SessionTTL)
		if !sess.ExpiresAt.Equal(wantExpires) {
			t.Errorf("IssueSession() expires at %v, want %v", sess.ExpiresAt, wantExpires)
		}
		if len(store.createdSessions) != 1 {
			t.Fatalf("CreateSession recorded %d sessions, want 1", len(store.createdSessions))
		}
		rec := store.createdSessions[0]
		if rec.TokenHash == sess.Token {
			t.Error("CreateSession got the raw token, want its hash")
		}
		if want := HashToken(sess.Token); rec.TokenHash != want {
			t.Errorf("CreateSession got token hash %q, want %q", rec.TokenHash, want)
		}
		if !rec.ExpiresAt.Equal(wantExpires) {
			t.Errorf("CreateSession got expires at %v, want %v", rec.ExpiresAt, wantExpires)
		}
		if !rec.CreatedAt.Equal(testNow) {
			t.Errorf("CreateSession got created at %v, want %v", rec.CreatedAt, testNow)
		}
	})
}

func TestService_Logout(t *testing.T) {
	ctx := context.Background()

	t.Run("a session principal ends its own session", func(t *testing.T) {
		store := newFakeStore()
		svc := NewService(store, nil, fixedClock{now: testNow})
		p := &Principal{
			WorkspaceID: testWorkspaceID,
			UserID:      testUserID,
			Source:      SourceSession,
			TokenID:     HashToken(testSessionSecret),
		}

		if err := svc.Logout(ctx, p); err != nil {
			t.Fatalf("Logout() error = %v, want nil", err)
		}
		if len(store.deletedSessions) != 1 {
			t.Fatalf("DeleteSession called %d times, want 1", len(store.deletedSessions))
		}
		got := store.deletedSessions[0]
		if got.workspaceID != testWorkspaceID {
			t.Errorf("DeleteSession got workspace %d, want %d", got.workspaceID, testWorkspaceID)
		}
		if got.tokenHash != p.TokenID {
			t.Errorf("DeleteSession got token hash %q, want %q", got.tokenHash, p.TokenID)
		}
	})

	t.Run("a token principal ends nothing", func(t *testing.T) {
		tests := []struct {
			name string
			p    *Principal
		}{
			{"bearer principal", &Principal{WorkspaceID: testWorkspaceID, Source: SourceBearer, TokenID: "42"}},
			{"oauth principal", &Principal{WorkspaceID: testWorkspaceID, Source: SourceOAuth, TokenID: "grant-1", ClientID: "cli-client"}},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				store := newFakeStore()
				svc := NewService(store, nil, fixedClock{now: testNow})

				if err := svc.Logout(ctx, tc.p); err != nil {
					t.Fatalf("Logout() error = %v, want nil", err)
				}
				if n := store.called(methodDeleteSession); n != 0 {
					t.Errorf("DeleteSession called %d times, want 0", n)
				}
			})
		}
	})

	t.Run("a nil principal cannot log out", func(t *testing.T) {
		store := newFakeStore()
		svc := NewService(store, nil, fixedClock{now: testNow})

		err := svc.Logout(ctx, nil)
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("Logout() error = %v, want %v", err, ErrUnauthenticated)
		}
		if n := store.called(methodDeleteSession); n != 0 {
			t.Errorf("DeleteSession called %d times, want 0", n)
		}
	})
}

func TestService_Resolve_LedTeamLookupMissIsUnauthenticated(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	store.addAccount(Account{
		ID:          testUserID,
		WorkspaceID: testWorkspaceID,
		Email:       "ada@example.com",
		Active:      true,
	})
	store.addSession(SessionRecord{
		WorkspaceID: testWorkspaceID,
		UserID:      testUserID,
		TokenHash:   HashToken(testSessionSecret),
		ExpiresAt:   testNow.Add(time.Hour),
		CreatedAt:   testNow,
	})
	store.fail(methodLedTeamIDs, ErrNotFound)
	svc := NewService(store, nil, fixedClock{now: testNow})

	got, err := svc.Resolve(ctx, Credential{Kind: CredentialSession, Secret: testSessionSecret})
	if !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Resolve() error = %v, want %v", err, ErrUnauthenticated)
	}
	if got != nil {
		t.Errorf("Resolve() = %v, want nil", got)
	}
}

func TestService_Profile(t *testing.T) {
	ctx := context.Background()

	t.Run("returns the account and its memberships", func(t *testing.T) {
		account := Account{
			ID:          testUserID,
			WorkspaceID: testWorkspaceID,
			Email:       "ada@example.com",
			Name:        "Ada Lovelace",
			Active:      true,
		}
		members := []Membership{
			{TeamID: 3, TeamName: "Platform", Role: RoleMember},
			{TeamID: 5, TeamName: "Core", Role: RoleLead},
		}
		store := newFakeStore()
		store.addAccount(account)
		store.setMemberships(testWorkspaceID, testUserID, members)
		svc := NewService(store, nil, fixedClock{now: testNow})
		p := &Principal{WorkspaceID: testWorkspaceID, UserID: testUserID, Source: SourceSession, TokenID: "token-hash"}

		got, err := svc.Profile(ctx, p)
		if err != nil {
			t.Fatalf("Profile() error = %v, want nil", err)
		}
		if got.Account != account {
			t.Errorf("Profile() account = %+v, want %+v", got.Account, account)
		}
		if !slices.Equal(got.Memberships, members) {
			t.Errorf("Profile() memberships = %v, want %v", got.Memberships, members)
		}
	})

	t.Run("a nil principal has no profile", func(t *testing.T) {
		store := newFakeStore()
		svc := NewService(store, nil, fixedClock{now: testNow})

		got, err := svc.Profile(ctx, nil)
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("Profile() error = %v, want %v", err, ErrUnauthenticated)
		}
		if got != nil {
			t.Errorf("Profile() = %v, want nil", got)
		}
		if n := store.called(methodAccountByID); n != 0 {
			t.Errorf("AccountByID called %d times, want 0", n)
		}
		if n := store.called(methodMemberships); n != 0 {
			t.Errorf("Memberships called %d times, want 0", n)
		}
	})
}
