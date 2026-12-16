package theora

import (
	"net/http"
	"path/filepath"
)

func (a *consoleAPI) projectBranch(r *http.Request) (any, error) {
	dir := r.URL.Query().Get("repo")
	if !filepath.IsAbs(dir) {
		return nil, &apiError{400, "프로젝트 절대 경로가 필요함"}
	}
	branch, err := a.conversations.ProjectBranch(r.Context(), dir)
	if err != nil {
		return nil, clientError(err)
	}
	return map[string]string{"branch": branch}, nil
}
