package authz_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/authz"
)

func TestPrincipal(t *testing.T) {
	p := &auth.Principal{UserID: 1, Roles: []string{auth.RoleMember}}

	tests := []struct {
		name    string
		ctx     context.Context
		want    *auth.Principal
		wantErr error
	}{
		{name: "empty context", ctx: context.Background(), wantErr: authz.ErrUnauthorized},
		{name: "nil principal", ctx: auth.WithPrincipal(context.Background(), nil), wantErr: authz.ErrUnauthorized},
		{name: "valid principal", ctx: auth.WithPrincipal(context.Background(), p), want: p},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := authz.Principal(tc.ctx)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Principal() error = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("Principal() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNilPrincipalUnauthorized(t *testing.T) {
	checks := []struct {
		name string
		fn   func(*auth.Principal) error
	}{
		{"CheckLogEntry", authz.CheckLogEntry},
		{"CheckModifyEntry", func(p *auth.Principal) error { return authz.CheckModifyEntry(p, authz.Entry{UserID: 1}) }},
		{"CheckDeleteEntry", func(p *auth.Principal) error { return authz.CheckDeleteEntry(p, authz.Entry{UserID: 1}) }},
		{"CheckRestoreEntry", authz.CheckRestoreEntry},
		{"CheckViewDeletedEntries", authz.CheckViewDeletedEntries},
		{"CheckManageProject", func(p *auth.Principal) error { return authz.CheckManageProject(p, authz.Project{TeamID: 1}) }},
		{"CheckRestoreProject", authz.CheckRestoreProject},
		{"CheckViewProject", func(p *auth.Principal) error { return authz.CheckViewProject(p, authz.Project{TeamID: 1}) }},
		{"CheckManageTeam", authz.CheckManageTeam},
		{"CheckViewTeam", func(p *auth.Principal) error { return authz.CheckViewTeam(p, authz.Team{ID: 1}) }},
		{"CheckManageUsers", authz.CheckManageUsers},
		{"CheckViewUsers", authz.CheckViewUsers},
		{"CheckViewAudit", authz.CheckViewAudit},
		{"CheckManagePlan", func(p *auth.Principal) error {
			return authz.CheckManagePlan(p, authz.Plan{UserID: 1, PersonTeamIDs: []uint{1}, ProjectTeamID: 1})
		}},
		{"CheckManageAvailability", func(p *auth.Principal) error {
			return authz.CheckManageAvailability(p, authz.Person{UserID: 1, TeamIDs: []uint{1}})
		}},
		{"CheckViewVacations", func(p *auth.Principal) error {
			return authz.CheckViewVacations(p, authz.Person{UserID: 1, TeamIDs: []uint{1}})
		}},
		{"CheckManageVacation", authz.CheckManageVacation},
	}

	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.fn(nil); !errors.Is(err, authz.ErrUnauthorized) {
				t.Errorf("%s(nil) = %v, want ErrUnauthorized", tc.name, err)
			}
		})
	}

	if _, err := authz.ReadScope(nil); !errors.Is(err, authz.ErrUnauthorized) {
		t.Errorf("ReadScope(nil) = %v, want ErrUnauthorized", err)
	}
}

func TestScopes(t *testing.T) {
	writeChecks := []struct {
		name string
		fn   func(*auth.Principal) error
	}{
		{"CheckLogEntry", authz.CheckLogEntry},
		{"CheckModifyEntry", func(p *auth.Principal) error { return authz.CheckModifyEntry(p, authz.Entry{UserID: p.UserID}) }},
		{"CheckDeleteEntry", func(p *auth.Principal) error { return authz.CheckDeleteEntry(p, authz.Entry{UserID: p.UserID}) }},
		{"CheckRestoreEntry", authz.CheckRestoreEntry},
		{"CheckManageProject", func(p *auth.Principal) error { return authz.CheckManageProject(p, authz.Project{TeamID: 10}) }},
		{"CheckRestoreProject", authz.CheckRestoreProject},
		{"CheckManageTeam", authz.CheckManageTeam},
		{"CheckManageUsers", authz.CheckManageUsers},
		{"CheckManagePlan", func(p *auth.Principal) error {
			return authz.CheckManagePlan(p, authz.Plan{UserID: 2, PersonTeamIDs: []uint{10}, ProjectTeamID: 10})
		}},
		{"CheckManageAvailability", func(p *auth.Principal) error {
			return authz.CheckManageAvailability(p, authz.Person{UserID: 2, TeamIDs: []uint{10}})
		}},
		{"CheckManageVacation", authz.CheckManageVacation},
	}

	readOnlyAdmin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}, Scopes: []string{auth.ScopeRead}}
	for _, tc := range writeChecks {
		t.Run("read-only "+tc.name, func(t *testing.T) {
			if err := tc.fn(readOnlyAdmin); !errors.Is(err, authz.ErrReadOnly) {
				t.Errorf("%s(read-only) = %v, want ErrReadOnly", tc.name, err)
			}
		})
	}

	writeAdmin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}, Scopes: []string{auth.ScopeWrite}}
	for _, tc := range writeChecks {
		t.Run("write-scope "+tc.name, func(t *testing.T) {
			if err := tc.fn(writeAdmin); err != nil {
				t.Errorf("%s(write-scope) = %v, want nil", tc.name, err)
			}
		})
	}

	emptyScopeAdmin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}}
	if err := authz.CheckManageTeam(emptyScopeAdmin); err != nil {
		t.Errorf("CheckManageTeam(empty scopes) = %v, want nil", err)
	}

	readChecks := []struct {
		name string
		fn   func(*auth.Principal) error
	}{
		{"CheckViewDeletedEntries", authz.CheckViewDeletedEntries},
		{"CheckViewProject", func(p *auth.Principal) error { return authz.CheckViewProject(p, authz.Project{TeamID: 10}) }},
		{"CheckViewTeam", func(p *auth.Principal) error { return authz.CheckViewTeam(p, authz.Team{ID: 10}) }},
		{"CheckViewUsers", authz.CheckViewUsers},
		{"CheckViewAudit", authz.CheckViewAudit},
		{"CheckViewVacations", func(p *auth.Principal) error { return authz.CheckViewVacations(p, authz.Person{UserID: 1}) }},
		{"ReadScope", func(p *auth.Principal) error { _, err := authz.ReadScope(p); return err }},
	}

	unrelatedScopeAdmin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}, Scopes: []string{"unrelated.scope"}}
	for _, tc := range readChecks {
		t.Run("read-scope "+tc.name, func(t *testing.T) {
			if err := tc.fn(readOnlyAdmin); err != nil {
				t.Errorf("%s(read-only) = %v, want nil", tc.name, err)
			}
			if err := tc.fn(writeAdmin); err != nil {
				t.Errorf("%s(write-scope) = %v, want nil", tc.name, err)
			}
			if err := tc.fn(unrelatedScopeAdmin); !errors.Is(err, authz.ErrForbidden) {
				t.Errorf("%s(unrelated scope) = %v, want ErrForbidden", tc.name, err)
			}
		})
	}
}

func TestEntryChecks(t *testing.T) {
	admin := &auth.Principal{UserID: 99, Roles: []string{auth.RoleAdmin}}
	lead := &auth.Principal{UserID: 20, Roles: []string{auth.RoleLead}, LedTeamIDs: []uint{10}}
	member := &auth.Principal{UserID: 10, Roles: []string{auth.RoleMember}}

	t.Run("log entry", func(t *testing.T) {
		for _, p := range []*auth.Principal{admin, lead, member} {
			if err := authz.CheckLogEntry(p); err != nil {
				t.Errorf("CheckLogEntry(%v) = %v, want nil", p.Roles, err)
			}
		}
	})

	t.Run("modify and delete require strict self-ownership", func(t *testing.T) {
		tests := []struct {
			name string
			p    *auth.Principal
			e    authz.Entry
			want error
		}{
			{"member own", member, authz.Entry{UserID: 10}, nil},
			{"member other", member, authz.Entry{UserID: 20}, authz.ErrForbidden},
			{"member zero", member, authz.Entry{UserID: 0}, authz.ErrForbidden},
			{"admin own", admin, authz.Entry{UserID: 99}, nil},
			{"admin other", admin, authz.Entry{UserID: 10}, authz.ErrForbidden},
			{"lead other", lead, authz.Entry{UserID: 10}, authz.ErrForbidden},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if err := authz.CheckModifyEntry(tc.p, tc.e); !errors.Is(err, tc.want) {
					t.Errorf("CheckModifyEntry = %v, want %v", err, tc.want)
				}
				if err := authz.CheckDeleteEntry(tc.p, tc.e); !errors.Is(err, tc.want) {
					t.Errorf("CheckDeleteEntry = %v, want %v", err, tc.want)
				}
			})
		}
	})
}

func TestAdminOnlyChecks(t *testing.T) {
	admin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}}
	lead := &auth.Principal{UserID: 2, Roles: []string{auth.RoleLead}, LedTeamIDs: []uint{10}}
	member := &auth.Principal{UserID: 3, Roles: []string{auth.RoleMember}}

	checks := []struct {
		name string
		fn   func(*auth.Principal) error
	}{
		{"CheckRestoreEntry", authz.CheckRestoreEntry},
		{"CheckViewDeletedEntries", authz.CheckViewDeletedEntries},
		{"CheckRestoreProject", authz.CheckRestoreProject},
		{"CheckManageTeam", authz.CheckManageTeam},
		{"CheckManageUsers", authz.CheckManageUsers},
		{"CheckViewUsers", authz.CheckViewUsers},
		{"CheckViewAudit", authz.CheckViewAudit},
	}

	for _, tc := range checks {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.fn(admin); err != nil {
				t.Errorf("admin %s = %v, want nil", tc.name, err)
			}
			if err := tc.fn(lead); !errors.Is(err, authz.ErrForbidden) {
				t.Errorf("lead %s = %v, want ErrForbidden", tc.name, err)
			}
			if err := tc.fn(member); !errors.Is(err, authz.ErrForbidden) {
				t.Errorf("member %s = %v, want ErrForbidden", tc.name, err)
			}
		})
	}
}

func TestProjectChecks(t *testing.T) {
	admin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}}
	lead := &auth.Principal{UserID: 2, Roles: []string{auth.RoleLead}, LedTeamIDs: []uint{10}}
	emptyLead := &auth.Principal{UserID: 4, Roles: []string{auth.RoleLead}}
	member := &auth.Principal{UserID: 3, Roles: []string{auth.RoleMember}}

	t.Run("manage project", func(t *testing.T) {
		tests := []struct {
			name string
			p    *auth.Principal
			proj authz.Project
			want error
		}{
			{"admin any team", admin, authz.Project{TeamID: 99}, nil},
			{"lead led team", lead, authz.Project{TeamID: 10}, nil},
			{"lead other team", lead, authz.Project{TeamID: 20}, authz.ErrForbidden},
			{"lead zero team", lead, authz.Project{TeamID: 0}, authz.ErrForbidden},
			{"lead without led teams", emptyLead, authz.Project{TeamID: 10}, authz.ErrForbidden},
			{"member", member, authz.Project{TeamID: 10}, authz.ErrForbidden},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if err := authz.CheckManageProject(tc.p, tc.proj); !errors.Is(err, tc.want) {
					t.Errorf("CheckManageProject = %v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("view project", func(t *testing.T) {
		active := authz.Project{TeamID: 10, Archived: false}
		archived := authz.Project{TeamID: 10, Archived: true}

		for _, p := range []*auth.Principal{admin, lead, member} {
			if err := authz.CheckViewProject(p, active); err != nil {
				t.Errorf("CheckViewProject(active) for %v = %v, want nil", p.Roles, err)
			}
		}
		if err := authz.CheckViewProject(admin, archived); err != nil {
			t.Errorf("admin CheckViewProject(archived) = %v, want nil", err)
		}
		for _, p := range []*auth.Principal{lead, member} {
			if err := authz.CheckViewProject(p, archived); !errors.Is(err, authz.ErrForbidden) {
				t.Errorf("non-admin CheckViewProject(archived) = %v, want ErrForbidden", err)
			}
		}
	})
}

func TestTeamViewCheck(t *testing.T) {
	admin := &auth.Principal{UserID: 1, Roles: []string{auth.RoleAdmin}}
	lead := &auth.Principal{UserID: 2, Roles: []string{auth.RoleLead}, LedTeamIDs: []uint{10}}
	emptyLead := &auth.Principal{UserID: 4, Roles: []string{auth.RoleLead}}
	member := &auth.Principal{UserID: 3, Roles: []string{auth.RoleMember}}

	tests := []struct {
		name string
		p    *auth.Principal
		team authz.Team
		want error
	}{
		{"admin list", admin, authz.Team{}, nil},
		{"admin specific team", admin, authz.Team{ID: 20}, nil},
		{"lead list", lead, authz.Team{}, nil},
		{"lead led team", lead, authz.Team{ID: 10}, nil},
		{"lead other team", lead, authz.Team{ID: 20}, authz.ErrForbidden},
		{"empty lead list", emptyLead, authz.Team{}, authz.ErrForbidden},
		{"empty lead team", emptyLead, authz.Team{ID: 10}, authz.ErrForbidden},
		{"member list", member, authz.Team{}, authz.ErrForbidden},
		{"member specific team", member, authz.Team{ID: 10}, authz.ErrForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := authz.CheckViewTeam(tc.p, tc.team); !errors.Is(err, tc.want) {
				t.Errorf("CheckViewTeam = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPlanAndVacationChecks(t *testing.T) {
	admin := &auth.Principal{UserID: 9, Roles: []string{auth.RoleAdmin}}
	lead := &auth.Principal{UserID: 1, Roles: []string{auth.RoleLead}, LedTeamIDs: []uint{10}}
	emptyLead := &auth.Principal{UserID: 4, Roles: []string{auth.RoleLead}}
	member := &auth.Principal{UserID: 3, Roles: []string{auth.RoleMember}}

	t.Run("manage plan", func(t *testing.T) {
		tests := []struct {
			name string
			p    *auth.Principal
			plan authz.Plan
			want error
		}{
			{"admin anyone", admin, authz.Plan{UserID: 3, PersonTeamIDs: []uint{20}, ProjectTeamID: 20}, nil},
			{"lead self on led project", lead, authz.Plan{UserID: 1, PersonTeamIDs: []uint{10}, ProjectTeamID: 10}, nil},
			{"lead self on cross-team led project", lead, authz.Plan{UserID: 1, PersonTeamIDs: []uint{20}, ProjectTeamID: 10}, nil},
			{"lead team member on led project", lead, authz.Plan{UserID: 2, PersonTeamIDs: []uint{10}, ProjectTeamID: 10}, nil},
			{"lead foreign person on led project", lead, authz.Plan{UserID: 3, PersonTeamIDs: []uint{20}, ProjectTeamID: 10}, authz.ErrForbidden},
			{"lead team member on foreign project", lead, authz.Plan{UserID: 2, PersonTeamIDs: []uint{10}, ProjectTeamID: 20}, authz.ErrForbidden},
			{"empty lead", emptyLead, authz.Plan{UserID: 4, PersonTeamIDs: []uint{10}, ProjectTeamID: 10}, authz.ErrForbidden},
			{"member self", member, authz.Plan{UserID: 3, PersonTeamIDs: []uint{10}, ProjectTeamID: 10}, authz.ErrForbidden},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if err := authz.CheckManagePlan(tc.p, tc.plan); !errors.Is(err, tc.want) {
					t.Errorf("CheckManagePlan = %v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("manage availability", func(t *testing.T) {
		tests := []struct {
			name   string
			p      *auth.Principal
			person authz.Person
			want   error
		}{
			{"admin anyone", admin, authz.Person{UserID: 3, TeamIDs: []uint{20}}, nil},
			{"lead own row even without team overlap", lead, authz.Person{UserID: 1, TeamIDs: []uint{20}}, nil},
			{"lead team member", lead, authz.Person{UserID: 2, TeamIDs: []uint{10}}, nil},
			{"lead foreign person", lead, authz.Person{UserID: 3, TeamIDs: []uint{20}}, authz.ErrForbidden},
			{"empty lead own row", emptyLead, authz.Person{UserID: 4, TeamIDs: []uint{10}}, authz.ErrForbidden},
			{"member own row", member, authz.Person{UserID: 3, TeamIDs: []uint{10}}, authz.ErrForbidden},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if err := authz.CheckManageAvailability(tc.p, tc.person); !errors.Is(err, tc.want) {
					t.Errorf("CheckManageAvailability = %v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("view vacations", func(t *testing.T) {
		tests := []struct {
			name   string
			p      *auth.Principal
			person authz.Person
			want   error
		}{
			{"admin anyone", admin, authz.Person{UserID: 3, TeamIDs: []uint{20}}, nil},
			{"lead self", lead, authz.Person{UserID: 1, TeamIDs: []uint{20}}, nil},
			{"lead team member", lead, authz.Person{UserID: 2, TeamIDs: []uint{10}}, nil},
			{"lead foreign person", lead, authz.Person{UserID: 3, TeamIDs: []uint{20}}, authz.ErrForbidden},
			{"member self", member, authz.Person{UserID: 3, TeamIDs: []uint{20}}, nil},
			{"member other", member, authz.Person{UserID: 2, TeamIDs: []uint{20}}, authz.ErrForbidden},
			{"zero target", member, authz.Person{UserID: 0}, authz.ErrForbidden},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if err := authz.CheckViewVacations(tc.p, tc.person); !errors.Is(err, tc.want) {
					t.Errorf("CheckViewVacations = %v, want %v", err, tc.want)
				}
			})
		}
	})

	t.Run("manage vacation", func(t *testing.T) {
		for _, p := range []*auth.Principal{admin, lead, member} {
			if err := authz.CheckManageVacation(p); err != nil {
				t.Errorf("CheckManageVacation(%v) = %v, want nil", p.Roles, err)
			}
		}
	})
}

func TestReadScope(t *testing.T) {
	admin := &auth.Principal{UserID: 9, Roles: []string{auth.RoleAdmin}}
	lead := &auth.Principal{UserID: 1, Roles: []string{auth.RoleLead}, LedTeamIDs: []uint{10, 20}}
	emptyLead := &auth.Principal{UserID: 4, Roles: []string{auth.RoleLead}}
	member := &auth.Principal{UserID: 3, Roles: []string{auth.RoleMember}}

	tests := []struct {
		name string
		p    *auth.Principal
		want authz.RowScope
	}{
		{name: "admin", p: admin, want: authz.RowScope{All: true, SelfUserID: 9}},
		{name: "lead", p: lead, want: authz.RowScope{TeamIDs: []uint{10, 20}, SelfUserID: 1}},
		{name: "empty lead treated as member", p: emptyLead, want: authz.RowScope{SelfUserID: 4}},
		{name: "member", p: member, want: authz.RowScope{SelfUserID: 3}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := authz.ReadScope(tc.p)
			if err != nil {
				t.Fatalf("ReadScope() error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadScope() = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("row scope predicates", func(t *testing.T) {
		adminScope, _ := authz.ReadScope(admin)
		leadScope, _ := authz.ReadScope(lead)
		memberScope, _ := authz.ReadScope(member)

		if !adminScope.CanViewOthers() || !leadScope.CanViewOthers() || memberScope.CanViewOthers() {
			t.Errorf("CanViewOthers unexpected: admin=%v lead=%v member=%v",
				adminScope.CanViewOthers(), leadScope.CanViewOthers(), memberScope.CanViewOthers())
		}
		if !adminScope.IncludesTeam(99) || !leadScope.IncludesTeam(10) || leadScope.IncludesTeam(30) || leadScope.IncludesTeam(0) || memberScope.IncludesTeam(10) {
			t.Errorf("IncludesTeam unexpected")
		}
		if !adminScope.IncludesPerson(3, nil) ||
			!leadScope.IncludesPerson(1, nil) ||
			!leadScope.IncludesPerson(2, []uint{20}) ||
			leadScope.IncludesPerson(3, []uint{30}) ||
			!memberScope.IncludesPerson(3, []uint{30}) ||
			memberScope.IncludesPerson(2, []uint{10}) {
			t.Errorf("IncludesPerson unexpected")
		}
		if !adminScope.IncludesCell(3, 99) ||
			!leadScope.IncludesCell(1, 99) ||
			!leadScope.IncludesCell(2, 10) ||
			leadScope.IncludesCell(2, 30) ||
			!memberScope.IncludesCell(3, 99) ||
			memberScope.IncludesCell(2, 10) {
			t.Errorf("IncludesCell unexpected")
		}
	})
}
