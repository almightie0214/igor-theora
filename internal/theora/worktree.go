package theora

import (
	"context"
	"net/http"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/lang"
)

// worktreeRoutes are of the folders that conversations have for themselves, and of the branches these leave.
func (a *consoleAPI) worktreeRoutes(mux *http.ServeMux) {
	for name, act := range map[string]func(ctx context.Context, id string) error{
		"clear-worktree": a.conversations.ClearWorktree,
		"make-worktree":  a.conversations.EnsureFolder,
		"in-project":     a.conversations.WorkInProject,
	} {
		mux.HandleFunc("POST /api/conversations/{id}/"+name, a.jsonHandler(a.open(func(r *http.Request) (any, error) {
			return okResult(clientError(act(r.Context(), r.PathValue("id"))))
		})))
	}
	mux.HandleFunc("POST /api/projects/branch/delete", a.jsonHandler(func(r *http.Request) (any, error) {
		var b struct{ Repo, Name string }
		if err := decode(r, &b, 64<<10); err != nil {
			return nil, err
		}
		if !filepath.IsAbs(b.Repo) {
			return nil, &apiError{400, lang.Errorf("프로젝트 절대 경로가 필요함")}
		}
		was, err := a.conversations.DeleteBranch(r.Context(), b.Repo, b.Name)
		return map[string]string{"commit": was}, clientError(err)
	}))
}
