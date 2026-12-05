package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/havspect/tstamps/internal/demo"
	gormrepo "github.com/havspect/tstamps/internal/repository/gorm"
)

// Bootstrap is the state the Go shell stamps into index.html before the SPA
// starts. A signed-in first load needs no round trip to /api/v1/me, and the SPA
// knows that a server, not the Vite dev server, rendered the page.
type Bootstrap struct {
	SessionLoaded bool           `json:"session_loaded"`
	User          *MeResponse    `json:"user"`
	Hosted        bool           `json:"hosted"`
	Workspace     string         `json:"workspace,omitempty"`
	Demo          []demo.Account `json:"demo,omitempty"`
	Legal         bool           `json:"legal"`
}

// workspaceSlugKey carries the slug the root handler resolved for a /w/{slug}
// path, so the shell can name the workspace and compare it with the session.
type workspaceSlugKey struct{}

// WithWorkspaceSlug records the workspace slug of the request in ctx. The root
// handler sets it next to the workspace ID it resolves for /w/{slug}.
func WithWorkspaceSlug(ctx context.Context, slug string) context.Context {
	return context.WithValue(ctx, workspaceSlugKey{}, slug)
}

func workspaceSlugFrom(ctx context.Context) string {
	slug, _ := ctx.Value(workspaceSlugKey{}).(string)
	return slug
}

// shellBootstrap builds the JSON payload for one shell request. The shell runs
// outside withAuth, so this reads the session cookie with the same helpers
// /api/v1/me uses; the only workspace it may describe is the one in the URL.
func (s *Server) shellBootstrap(hosted bool, r *http.Request) ([]byte, error) {
	ctx := r.Context()
	out := Bootstrap{
		SessionLoaded: true,
		Hosted:        hosted,
		Workspace:     workspaceSlugFrom(ctx),
		Legal:         s.deps.LegalDir != "",
	}
	if s.deps.Demo {
		out.Demo = demo.Accounts()
	}

	if _, cookieVal, ok := sessionToken(r); ok {
		user, err := s.bootstrapUser(ctx, cookieVal, out.Workspace)
		if err != nil {
			return nil, err
		}
		out.User = user
	}

	return json.Marshal(out)
}

// bootstrapUser returns the signed-in user for the shell, or nil. A session for
// another workspace, or a page with no workspace in the URL, stays anonymous:
// the SPA then signs in again through /w/{slug} instead of rendering one
// workspace's data under another workspace's path.
func (s *Server) bootstrapUser(ctx context.Context, cookieVal, slug string) (*MeResponse, error) {
	p, sessionWorkspaceID := s.authenticateSession(ctx, cookieVal)
	if p == nil {
		return nil, nil
	}

	urlWorkspaceID, ok := gormrepo.WorkspaceIDFrom(ctx)
	if !ok {
		// The root homepage and the workspace prompt have no /w/{slug} to
		// compare against; staying anonymous there is ordinary, not an alarm.
		return nil, nil
	}
	if urlWorkspaceID != sessionWorkspaceID {
		slog.WarnContext(ctx, "session workspace does not match the URL workspace; the shell stays anonymous",
			"user_id", p.UserID,
			"session_workspace_id", sessionWorkspaceID,
			"url_workspace_id", urlWorkspaceID,
			"workspace", slug)
		return nil, nil
	}

	var u gormrepo.User
	if err := s.deps.DB.WithContext(gormrepo.WithBypassTenancy(ctx)).First(&u, p.UserID).Error; err != nil {
		return nil, err
	}
	me, err := s.buildMeResponse(ctx, &u)
	if err != nil {
		return nil, err
	}
	return &me, nil
}
