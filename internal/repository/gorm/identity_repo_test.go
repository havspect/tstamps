package gorm

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	gormdriver "gorm.io/gorm"

	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/oauth"
)

// seedIdentityWorkspace creates one workspace and one person inside it. The
// same email may be seeded in two workspaces: email is unique per workspace.
func seedIdentityWorkspace(t *testing.T, db *gormdriver.DB, slug, email string) (*Workspace, *User) {
	t.Helper()
	ctx := context.Background()

	ws := &Workspace{Slug: slug}
	if err := db.WithContext(ctx).Create(ws).Error; err != nil {
		t.Fatalf("create workspace %s: %v", slug, err)
	}

	u := &User{
		Email:              email,
		Name:               "Person " + slug,
		PasswordHash:       "hash-" + slug,
		Timezone:           "Europe/Berlin",
		WeeklyHours:        32,
		IsAdmin:            true,
		Active:             true,
		MustChangePassword: true,
	}
	if err := db.WithContext(WithWorkspaceID(ctx, ws.ID)).Create(u).Error; err != nil {
		t.Fatalf("create user %s in %s: %v", email, slug, err)
	}
	return ws, u
}

func seedIdentityTeam(t *testing.T, db *gormdriver.DB, workspaceID uint, name string) *Team {
	t.Helper()
	team := &Team{Name: name}
	if err := db.WithContext(WithWorkspaceID(context.Background(), workspaceID)).Create(team).Error; err != nil {
		t.Fatalf("create team %s: %v", name, err)
	}
	return team
}

func seedIdentityMembership(t *testing.T, db *gormdriver.DB, workspaceID, teamID, userID uint, role string) {
	t.Helper()
	m := &TeamMembership{TeamID: teamID, UserID: userID, Role: role}
	if err := db.WithContext(WithWorkspaceID(context.Background(), workspaceID)).Create(m).Error; err != nil {
		t.Fatalf("create membership team %d user %d: %v", teamID, userID, err)
	}
}

func TestIdentityStoreSessionRoundTrip(t *testing.T) {
	db := newTestDB(t)
	store := NewIdentityStore(db)
	ctx := context.Background()

	ws, user := seedIdentityWorkspace(t, db, "acme", "alice@example.com")
	other, otherUser := seedIdentityWorkspace(t, db, "globex", "bob@example.com")

	now := time.Now().UTC().Truncate(time.Second)
	want := auth.SessionRecord{
		WorkspaceID: ws.ID,
		UserID:      user.ID,
		TokenHash:   "session-hash-alice",
		ExpiresAt:   now.Add(time.Hour),
		CreatedAt:   now,
	}
	if err := store.CreateSession(ctx, want); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// The caller has no workspace yet, so the lookup must work from a bare ctx.
	got, err := store.SessionByTokenHash(ctx, want.TokenHash)
	if err != nil {
		t.Fatalf("SessionByTokenHash: %v", err)
	}
	if *got != want {
		t.Errorf("session record mismatch: got %+v, want %+v", *got, want)
	}

	if _, err := store.SessionByTokenHash(ctx, "session-hash-unknown"); !errors.Is(err, auth.ErrNotFound) {
		t.Errorf("unknown token hash: got %v, want auth.ErrNotFound", err)
	}

	// A session of another workspace is not deleted by a workspace-scoped call.
	otherSession := auth.SessionRecord{
		WorkspaceID: other.ID,
		UserID:      otherUser.ID,
		TokenHash:   "session-hash-bob",
		ExpiresAt:   now.Add(time.Hour),
		CreatedAt:   now,
	}
	if err := store.CreateSession(WithWorkspaceID(ctx, other.ID), otherSession); err != nil {
		t.Fatalf("CreateSession in second workspace: %v", err)
	}
	if err := store.DeleteSession(ctx, ws.ID, otherSession.TokenHash); err != nil {
		t.Fatalf("DeleteSession with foreign workspace: %v", err)
	}
	if _, err := store.SessionByTokenHash(ctx, otherSession.TokenHash); err != nil {
		t.Errorf("session of another workspace was deleted: %v", err)
	}

	if err := store.DeleteSession(ctx, ws.ID, want.TokenHash); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := store.SessionByTokenHash(ctx, want.TokenHash); !errors.Is(err, auth.ErrNotFound) {
		t.Errorf("session after delete: got %v, want auth.ErrNotFound", err)
	}
}

func TestIdentityStorePersonalTokenByTokenHash(t *testing.T) {
	db := newTestDB(t)
	store := NewIdentityStore(db)
	ctx := context.Background()

	ws, user := seedIdentityWorkspace(t, db, "acme", "alice@example.com")
	wsCtx := WithWorkspaceID(ctx, ws.ID)

	now := time.Now().UTC().Truncate(time.Second)
	revokedAt := now.Add(-time.Minute)
	createToken := func(hash, scopes string, revoked bool) *APIToken {
		t.Helper()
		tok := &APIToken{
			UserID:    user.ID,
			Name:      hash,
			TokenHash: hash,
			ExpiresAt: now.AddDate(1, 0, 0),
			Scopes:    scopes,
			CreatedAt: now,
		}
		if revoked {
			tok.RevokedAt = &revokedAt
		}
		if err := db.WithContext(wsCtx).Create(tok).Error; err != nil {
			t.Fatalf("create token %s: %v", hash, err)
		}
		return tok
	}

	legacy := createToken("tok-legacy", "", false)
	createToken("tok-scoped", `["tstamps.read"]`, false)
	createToken("tok-revoked", "", true)
	createToken("tok-broken", "not-json", false)
	createToken("tok-null", "null", false)
	createToken("tok-empty", "[]", false)

	t.Run("legacy row grants read and write", func(t *testing.T) {
		tok, err := store.PersonalTokenByTokenHash(ctx, legacy.TokenHash)
		if err != nil {
			t.Fatalf("PersonalTokenByTokenHash: %v", err)
		}
		want := &auth.PersonalToken{
			ID:          legacy.ID,
			WorkspaceID: ws.ID,
			UserID:      user.ID,
			Scopes:      []string{auth.ScopeRead, auth.ScopeWrite},
		}
		if !reflect.DeepEqual(tok, want) {
			t.Errorf("token mismatch: got %+v, want %+v", tok, want)
		}
	})

	t.Run("stored scopes are parsed", func(t *testing.T) {
		tok, err := store.PersonalTokenByTokenHash(ctx, "tok-scoped")
		if err != nil {
			t.Fatalf("PersonalTokenByTokenHash: %v", err)
		}
		if !reflect.DeepEqual(tok.Scopes, []string{auth.ScopeRead}) {
			t.Errorf("scopes: got %v, want [%s]", tok.Scopes, auth.ScopeRead)
		}
	})

	t.Run("revoked token is not found", func(t *testing.T) {
		if _, err := store.PersonalTokenByTokenHash(ctx, "tok-revoked"); !errors.Is(err, auth.ErrNotFound) {
			t.Errorf("revoked token: got %v, want auth.ErrNotFound", err)
		}
	})

	t.Run("readable scopes are required", func(t *testing.T) {
		for _, hash := range []string{"tok-broken", "tok-null", "tok-empty"} {
			_, err := store.PersonalTokenByTokenHash(ctx, hash)
			if err == nil {
				t.Fatalf("%s: got nil error, want a wrapped failure", hash)
			}
			if errors.Is(err, auth.ErrNotFound) {
				t.Errorf("%s: got auth.ErrNotFound, want a real error so the module fails closed", hash)
			}
		}
	})

	t.Run("touch records the use without a workspace", func(t *testing.T) {
		usedAt := now.Add(5 * time.Minute)
		if err := store.TouchPersonalToken(ctx, legacy.ID, usedAt); err != nil {
			t.Fatalf("TouchPersonalToken: %v", err)
		}
		var row APIToken
		if err := db.WithContext(wsCtx).First(&row, legacy.ID).Error; err != nil {
			t.Fatalf("reload token: %v", err)
		}
		if row.LastUsedAt == nil || !row.LastUsedAt.Equal(usedAt) {
			t.Errorf("last_used_at: got %v, want %v", row.LastUsedAt, usedAt)
		}
	})
}

func TestIdentityStoreAccountWorkspaceScope(t *testing.T) {
	db := newTestDB(t)
	store := NewIdentityStore(db)
	ctx := context.Background()

	ws, alice := seedIdentityWorkspace(t, db, "acme", "alice@example.com")
	other, twin := seedIdentityWorkspace(t, db, "globex", "alice@example.com")

	want := auth.Account{
		ID:                 alice.ID,
		WorkspaceID:        ws.ID,
		Email:              "alice@example.com",
		Name:               "Person acme",
		Timezone:           "Europe/Berlin",
		WeeklyHours:        32,
		IsAdmin:            true,
		Active:             true,
		MustChangePassword: true,
		PasswordHash:       "hash-acme",
	}

	t.Run("every field is mapped", func(t *testing.T) {
		acc, err := store.AccountByID(ctx, ws.ID, alice.ID)
		if err != nil {
			t.Fatalf("AccountByID: %v", err)
		}
		if !reflect.DeepEqual(*acc, want) {
			t.Errorf("account mismatch: got %+v, want %+v", *acc, want)
		}
	})

	t.Run("a user id from another workspace is not found", func(t *testing.T) {
		if _, err := store.AccountByID(ctx, other.ID, alice.ID); !errors.Is(err, auth.ErrNotFound) {
			t.Errorf("AccountByID across workspaces: got %v, want auth.ErrNotFound", err)
		}
	})

	t.Run("the named workspace wins over the context", func(t *testing.T) {
		acc, err := store.AccountByID(WithWorkspaceID(ctx, other.ID), ws.ID, alice.ID)
		if err != nil {
			t.Fatalf("AccountByID: %v", err)
		}
		if acc.ID != alice.ID {
			t.Errorf("account ID: got %d, want %d", acc.ID, alice.ID)
		}
	})

	t.Run("email lookup is case insensitive and workspace scoped", func(t *testing.T) {
		acc, err := store.AccountByEmail(ctx, ws.ID, "ALICE@Example.COM")
		if err != nil {
			t.Fatalf("AccountByEmail: %v", err)
		}
		if acc.ID != alice.ID {
			t.Errorf("email lookup in first workspace: got %d, want %d", acc.ID, alice.ID)
		}

		acc, err = store.AccountByEmail(ctx, other.ID, "alice@example.com")
		if err != nil {
			t.Fatalf("AccountByEmail in second workspace: %v", err)
		}
		if acc.WorkspaceID != other.ID || acc.ID != twin.ID {
			t.Errorf("email lookup picked the wrong workspace row: got %+v, want workspace %d user %d", *acc, other.ID, twin.ID)
		}

		if _, err := store.AccountByEmail(ctx, ws.ID, "nobody@example.com"); !errors.Is(err, auth.ErrNotFound) {
			t.Errorf("unknown email: got %v, want auth.ErrNotFound", err)
		}
	})
}

func TestIdentityStoreLedTeamIDs(t *testing.T) {
	db := newTestDB(t)
	store := NewIdentityStore(db)
	ctx := context.Background()

	ws, alice := seedIdentityWorkspace(t, db, "acme", "alice@example.com")
	other, _ := seedIdentityWorkspace(t, db, "globex", "bob@example.com")

	platform := seedIdentityTeam(t, db, ws.ID, "Platform")
	design := seedIdentityTeam(t, db, ws.ID, "Design")
	ops := seedIdentityTeam(t, db, ws.ID, "Ops")
	outside := seedIdentityTeam(t, db, other.ID, "Outside")

	seedIdentityMembership(t, db, ws.ID, platform.ID, alice.ID, auth.RoleLead)
	seedIdentityMembership(t, db, ws.ID, ops.ID, alice.ID, auth.RoleMember)
	seedIdentityMembership(t, db, ws.ID, design.ID, alice.ID, auth.RoleLead)
	seedIdentityMembership(t, db, other.ID, outside.ID, alice.ID, auth.RoleLead)

	// The order is not part of the contract, only the set of teams.
	led, err := store.LedTeamIDs(ctx, ws.ID, alice.ID)
	if err != nil {
		t.Fatalf("LedTeamIDs: %v", err)
	}
	slices.Sort(led)
	want := []uint{design.ID, platform.ID}
	slices.Sort(want)
	if !slices.Equal(led, want) {
		t.Errorf("led teams: got %v, want %v", led, want)
	}

	led, err = store.LedTeamIDs(ctx, other.ID, alice.ID)
	if err != nil {
		t.Fatalf("LedTeamIDs in second workspace: %v", err)
	}
	if !slices.Equal(led, []uint{outside.ID}) {
		t.Errorf("led teams in second workspace: got %v, want [%d]", led, outside.ID)
	}
}

func TestIdentityStoreMemberships(t *testing.T) {
	db := newTestDB(t)
	store := NewIdentityStore(db)
	ctx := context.Background()

	ws, alice := seedIdentityWorkspace(t, db, "acme", "alice@example.com")
	other, bob := seedIdentityWorkspace(t, db, "globex", "bob@example.com")

	design := seedIdentityTeam(t, db, ws.ID, "Design")
	platform := seedIdentityTeam(t, db, ws.ID, "Platform")
	outside := seedIdentityTeam(t, db, other.ID, "Outside")

	seedIdentityMembership(t, db, ws.ID, platform.ID, alice.ID, auth.RoleLead)
	seedIdentityMembership(t, db, ws.ID, design.ID, alice.ID, auth.RoleMember)
	seedIdentityMembership(t, db, other.ID, outside.ID, alice.ID, auth.RoleLead)

	got, err := store.Memberships(ctx, ws.ID, alice.ID)
	if err != nil {
		t.Fatalf("Memberships: %v", err)
	}
	want := []auth.Membership{
		{TeamID: design.ID, TeamName: "Design", Role: auth.RoleMember},
		{TeamID: platform.ID, TeamName: "Platform", Role: auth.RoleLead},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("memberships: got %+v, want %+v", got, want)
	}

	got, err = store.Memberships(ctx, other.ID, alice.ID)
	if err != nil {
		t.Fatalf("Memberships in second workspace: %v", err)
	}
	want = []auth.Membership{{TeamID: outside.ID, TeamName: "Outside", Role: auth.RoleLead}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("memberships in second workspace: got %+v, want %+v", got, want)
	}

	none, err := store.Memberships(ctx, ws.ID, bob.ID)
	if err != nil {
		t.Fatalf("Memberships for a user without teams: %v", err)
	}
	if none == nil {
		t.Error("memberships for a user without teams: got nil, want an empty slice")
	}
	if len(none) != 0 {
		t.Errorf("memberships for a user without teams: got %+v, want none", none)
	}
}

func TestOAuthGrantResolverResolvesGrant(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	ws, user := seedIdentityWorkspace(t, db, "acme", "alice@example.com")
	wsStore := NewOAuthStore(db, ws.ID)

	if err := wsStore.CreateClient(ctx, &oauth.Client{
		ClientID:     "client-1",
		ClientName:   "CLI",
		RedirectURIs: []string{"http://127.0.0.1/callback"},
	}); err != nil {
		t.Fatalf("CreateClient: %v", err)
	}

	// The provider knows no workspace: it can only find the token's workspace
	// through the signature pre-lookup the resolver does.
	provider := oauth.NewProvider(NewOAuthStore(db, 0), []byte("12345678901234567890123456789012"))

	req := oauth.NewRequest()
	req.ID = "req-oauth-1"
	req.Client = &oauth.DefaultClient{ID: "client-1"}
	req.Session = oauth.NewSession(user.ID, user.Email, strconv.FormatUint(uint64(user.ID), 10))
	req.GrantedScope = oauth.Arguments{auth.ScopeRead}

	rawToken, signature, err := provider.GenerateAccessToken(ctx, req)
	if err != nil {
		t.Fatalf("GenerateAccessToken: %v", err)
	}
	if err := wsStore.CreateAccessTokenSession(ctx, signature, req); err != nil {
		t.Fatalf("CreateAccessTokenSession: %v", err)
	}

	resolver := NewOAuthGrantResolver(db, provider)

	grant, err := resolver.ResolveGrant(ctx, rawToken)
	if err != nil {
		t.Fatalf("ResolveGrant: %v", err)
	}
	want := &auth.Grant{
		WorkspaceID: ws.ID,
		UserID:      user.ID,
		TokenID:     "req-oauth-1",
		ClientID:    "client-1",
		Scopes:      []string{auth.ScopeRead},
	}
	if !reflect.DeepEqual(grant, want) {
		t.Errorf("grant mismatch: got %+v, want %+v", grant, want)
	}

	if _, err := resolver.ResolveGrant(ctx, "not-an-access-token"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("unknown token: got %v, want auth.ErrUnauthenticated", err)
	}

	if _, err := NewOAuthGrantResolver(db, nil).ResolveGrant(ctx, rawToken); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("resolver without a provider: got %v, want auth.ErrUnauthenticated", err)
	}
}
