package auth

import (
	"context"
	"time"
)

// Method names the fake store records calls for and lets a test fail.
const (
	methodSessionByTokenHash       = "SessionByTokenHash"
	methodPersonalTokenByTokenHash = "PersonalTokenByTokenHash"
	methodTouchPersonalToken       = "TouchPersonalToken"
	methodAccountByID              = "AccountByID"
	methodAccountByEmail           = "AccountByEmail"
	methodLedTeamIDs               = "LedTeamIDs"
	methodMemberships              = "Memberships"
	methodCreateSession            = "CreateSession"
	methodDeleteSession            = "DeleteSession"
)

// fixedClock is a clock.Clock frozen at one instant.
type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

// accountKey identifies a seeded account, the way the Store methods do.
type accountKey struct {
	workspaceID uint
	userID      uint
}

// emailKey identifies a seeded account by the email a caller may type.
type emailKey struct {
	workspaceID uint
	email       string
}

// touchedToken is one TouchPersonalToken call.
type touchedToken struct {
	id uint
	at time.Time
}

// deletedSession is one DeleteSession call.
type deletedSession struct {
	workspaceID uint
	tokenHash   string
}

// fakeStore is an in-memory Store. Seed it with addAccount, addSession and
// addPersonalToken, fail any single method with fail, and read what the code
// under test did back with called and the recorded slices. A lookup for a row
// that was never seeded returns ErrNotFound, as the real store does.
type fakeStore struct {
	sessions        map[string]SessionRecord
	personalTokens  map[string]PersonalToken
	accounts        map[accountKey]Account
	accountsByEmail map[emailKey]Account
	ledTeams        map[accountKey][]uint
	memberships     map[accountKey][]Membership

	failures map[string]error
	calls    map[string]int

	touchedTokens   []touchedToken
	createdSessions []SessionRecord
	deletedSessions []deletedSession
	lookedUpEmails  []string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		sessions:        map[string]SessionRecord{},
		personalTokens:  map[string]PersonalToken{},
		accounts:        map[accountKey]Account{},
		accountsByEmail: map[emailKey]Account{},
		ledTeams:        map[accountKey][]uint{},
		memberships:     map[accountKey][]Membership{},
		failures:        map[string]error{},
		calls:           map[string]int{},
	}
}

// addAccount seeds one account, reachable by ID and by its exact email.
func (f *fakeStore) addAccount(acc Account) {
	f.accounts[accountKey{workspaceID: acc.WorkspaceID, userID: acc.ID}] = acc
	f.accountsByEmail[emailKey{workspaceID: acc.WorkspaceID, email: acc.Email}] = acc
}

// addSession seeds one session under the hash it carries; a client presents
// the value that hashes to it.
func (f *fakeStore) addSession(rec SessionRecord) {
	f.sessions[rec.TokenHash] = rec
}

// addPersonalToken seeds one personal token under the hash of its raw value.
func (f *fakeStore) addPersonalToken(secret string, tok PersonalToken) {
	f.personalTokens[HashToken(secret)] = tok
}

// setLedTeams seeds the teams a person leads.
func (f *fakeStore) setLedTeams(workspaceID, userID uint, teamIDs []uint) {
	f.ledTeams[accountKey{workspaceID: workspaceID, userID: userID}] = teamIDs
}

// setMemberships seeds the teams a person belongs to.
func (f *fakeStore) setMemberships(workspaceID, userID uint, members []Membership) {
	f.memberships[accountKey{workspaceID: workspaceID, userID: userID}] = members
}

// fail makes one method return err instead of its seeded row.
func (f *fakeStore) fail(method string, err error) {
	f.failures[method] = err
}

// called reports how often the code under test called method.
func (f *fakeStore) called(method string) int {
	return f.calls[method]
}

func (f *fakeStore) SessionByTokenHash(_ context.Context, tokenHash string) (*SessionRecord, error) {
	f.calls[methodSessionByTokenHash]++
	if err := f.failures[methodSessionByTokenHash]; err != nil {
		return nil, err
	}
	rec, ok := f.sessions[tokenHash]
	if !ok {
		return nil, ErrNotFound
	}
	return &rec, nil
}

func (f *fakeStore) PersonalTokenByTokenHash(_ context.Context, tokenHash string) (*PersonalToken, error) {
	f.calls[methodPersonalTokenByTokenHash]++
	if err := f.failures[methodPersonalTokenByTokenHash]; err != nil {
		return nil, err
	}
	tok, ok := f.personalTokens[tokenHash]
	if !ok {
		return nil, ErrNotFound
	}
	return &tok, nil
}

func (f *fakeStore) TouchPersonalToken(_ context.Context, id uint, at time.Time) error {
	f.calls[methodTouchPersonalToken]++
	f.touchedTokens = append(f.touchedTokens, touchedToken{id: id, at: at})
	return f.failures[methodTouchPersonalToken]
}

func (f *fakeStore) AccountByID(_ context.Context, workspaceID, userID uint) (*Account, error) {
	f.calls[methodAccountByID]++
	if err := f.failures[methodAccountByID]; err != nil {
		return nil, err
	}
	acc, ok := f.accounts[accountKey{workspaceID: workspaceID, userID: userID}]
	if !ok {
		return nil, ErrNotFound
	}
	return &acc, nil
}

func (f *fakeStore) AccountByEmail(_ context.Context, workspaceID uint, email string) (*Account, error) {
	f.calls[methodAccountByEmail]++
	f.lookedUpEmails = append(f.lookedUpEmails, email)
	if err := f.failures[methodAccountByEmail]; err != nil {
		return nil, err
	}
	acc, ok := f.accountsByEmail[emailKey{workspaceID: workspaceID, email: email}]
	if !ok {
		return nil, ErrNotFound
	}
	return &acc, nil
}

func (f *fakeStore) LedTeamIDs(_ context.Context, workspaceID, userID uint) ([]uint, error) {
	f.calls[methodLedTeamIDs]++
	if err := f.failures[methodLedTeamIDs]; err != nil {
		return nil, err
	}
	return f.ledTeams[accountKey{workspaceID: workspaceID, userID: userID}], nil
}

func (f *fakeStore) Memberships(_ context.Context, workspaceID, userID uint) ([]Membership, error) {
	f.calls[methodMemberships]++
	if err := f.failures[methodMemberships]; err != nil {
		return nil, err
	}
	return f.memberships[accountKey{workspaceID: workspaceID, userID: userID}], nil
}

func (f *fakeStore) CreateSession(_ context.Context, rec SessionRecord) error {
	f.calls[methodCreateSession]++
	if err := f.failures[methodCreateSession]; err != nil {
		return err
	}
	f.createdSessions = append(f.createdSessions, rec)
	f.sessions[rec.TokenHash] = rec
	return nil
}

func (f *fakeStore) DeleteSession(_ context.Context, workspaceID uint, tokenHash string) error {
	f.calls[methodDeleteSession]++
	f.deletedSessions = append(f.deletedSessions, deletedSession{workspaceID: workspaceID, tokenHash: tokenHash})
	if err := f.failures[methodDeleteSession]; err != nil {
		return err
	}
	delete(f.sessions, tokenHash)
	return nil
}

// fakeGrants is a GrantResolver that returns one grant, or one error, and
// records every raw token it was asked about.
type fakeGrants struct {
	grant *Grant
	err   error

	calls int
	seen  []string
}

func (g *fakeGrants) ResolveGrant(_ context.Context, rawToken string) (*Grant, error) {
	g.calls++
	g.seen = append(g.seen, rawToken)
	if g.err != nil {
		return nil, g.err
	}
	return g.grant, nil
}
