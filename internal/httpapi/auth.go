package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/havspect/tstamps/internal/auth"
	"github.com/havspect/tstamps/internal/authz"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

type MembershipResponse struct {
	TeamID uint   `json:"team_id"`
	Team   string `json:"team"`
	Role   string `json:"role"`
}

type MeResponse struct {
	ID                 uint                 `json:"id"`
	Email              string               `json:"email"`
	Name               string               `json:"name"`
	Timezone           string               `json:"timezone"`
	WeeklyHours        int                  `json:"weekly_hours"`
	IsAdmin            bool                 `json:"is_admin"`
	MustChangePassword bool                 `json:"must_change_password"`
	Memberships        []MembershipResponse `json:"memberships"`
}

type LoginInput struct {
	Body struct {
		Email    string `json:"email" required:"true" format:"email"`
		Password string `json:"password" required:"true" minLength:"1"`
	}
}

type LoginOutput struct {
	SetCookie string `header:"Set-Cookie"`
	Body      MeResponse
}

type LogoutOutput struct {
	SetCookie string `header:"Set-Cookie"`
}

type MeOutput struct {
	Body MeResponse
}

type PasswordInput struct {
	Body struct {
		CurrentPassword string `json:"current_password" required:"true"`
		NewPassword     string `json:"new_password" required:"true" minLength:"8"`
	}
}

func (s *Server) authRoutes(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "auth-login",
		Method:      http.MethodPost,
		Path:        apiPrefix + "/auth/login",
		Tags:        []string{"auth"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusUnprocessableEntity, http.StatusInternalServerError},
	}, s.login)

	huma.Register(api, huma.Operation{
		OperationID:   "auth-logout",
		Method:        http.MethodPost,
		Path:          apiPrefix + "/auth/logout",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusInternalServerError},
	}, s.logout)

	huma.Register(api, huma.Operation{
		OperationID: "me",
		Method:      http.MethodGet,
		Path:        apiPrefix + "/me",
		Tags:        []string{"me"},
		Errors:      []int{http.StatusUnauthorized, http.StatusInternalServerError},
	}, s.me)

	huma.Register(api, huma.Operation{
		OperationID:   "me-password",
		Method:        http.MethodPost,
		Path:          apiPrefix + "/me/password",
		Tags:          []string{"me"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusUnprocessableEntity, http.StatusInternalServerError},
	}, s.changePassword)
}

func (s *Server) login(ctx context.Context, in *LoginInput) (*LoginOutput, error) {
	if s.deps.Identity == nil {
		return nil, problem(http.StatusServiceUnavailable, urnUnavailable, "identity service not available")
	}

	workspaceID, _ := gormrepo.WorkspaceIDFrom(ctx)
	p, sess, err := s.deps.Identity.Login(ctx, workspaceID, in.Body.Email, in.Body.Password)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		return nil, problem(http.StatusUnauthorized, urnInvalidCredentials, "email or password is incorrect")
	case errors.Is(err, auth.ErrNoWorkspace):
		return nil, problem(http.StatusBadRequest, urnInvalidInput, "a login needs a workspace")
	case err != nil:
		return nil, internal(err)
	}

	meResp, err := s.meResponse(ctx, p)
	if err != nil {
		return nil, internal(err)
	}

	cookie := &http.Cookie{
		Name:     sessionCookie,
		Value:    sess.Token,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL / time.Second),
		Expires:  sess.ExpiresAt.UTC(),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}

	return &LoginOutput{
		SetCookie: cookie.String(),
		Body:      meResp,
	}, nil
}

func (s *Server) logout(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p == nil {
		return nil, authz.ErrUnauthorized
	}
	if s.deps.Identity == nil {
		return nil, internal(errors.New("identity service not available"))
	}

	// A failed logout keeps the cookie: the session row is still live.
	if err := s.deps.Identity.Logout(ctx, p); err != nil {
		return nil, internal(err)
	}

	clearCookie := (&http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	}).String()

	return &LogoutOutput{SetCookie: clearCookie}, nil
}

func (s *Server) me(ctx context.Context, _ *struct{}) (*MeOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok || p == nil {
		return nil, fail(authz.ErrUnauthorized)
	}
	if s.deps.Identity == nil {
		return nil, problem(http.StatusServiceUnavailable, urnUnavailable, "identity service not available")
	}

	meResp, err := s.meResponse(ctx, p)
	if err != nil {
		return nil, internal(err)
	}

	return &MeOutput{Body: meResp}, nil
}

func (s *Server) changePassword(ctx context.Context, in *PasswordInput) (*struct{}, error) {
	if s.deps.UserService == nil {
		return nil, problem(http.StatusServiceUnavailable, urnUnavailable, "user service not available")
	}

	err := s.deps.UserService.ChangeOwnPassword(ctx, in.Body.CurrentPassword, in.Body.NewPassword)
	if err != nil {
		return nil, fail(err)
	}

	return &struct{}{}, nil
}

func (s *Server) meResponse(ctx context.Context, p *auth.Principal) (MeResponse, error) {
	prof, err := s.deps.Identity.Profile(ctx, p)
	if err != nil {
		return MeResponse{}, err
	}

	out := MeResponse{
		ID:                 prof.Account.ID,
		Email:              prof.Account.Email,
		Name:               prof.Account.Name,
		Timezone:           prof.Account.Timezone,
		WeeklyHours:        prof.Account.WeeklyHours,
		IsAdmin:            prof.Account.IsAdmin,
		MustChangePassword: prof.Account.MustChangePassword,
		Memberships:        make([]MembershipResponse, 0, len(prof.Memberships)),
	}
	for _, m := range prof.Memberships {
		out.Memberships = append(out.Memberships, MembershipResponse{
			TeamID: m.TeamID,
			Team:   m.TeamName,
			Role:   m.Role,
		})
	}

	return out, nil
}
