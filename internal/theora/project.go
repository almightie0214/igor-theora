package theora

import (
	"net/http"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// projects leaves out the folders of conversations started without a project; they are no one's project.
func (a *consoleAPI) projects(*http.Request) (any, error) {
	list, err := a.db.Projects()
	return slices.DeleteFunc(list, func(p store.Project) bool { return config.IsPlayground(a.profile, p.Repo) }), err
}

func (a *consoleAPI) projectFiles(r *http.Request) (any, error) {
	q := r.URL.Query()
	files, err := a.conversations.ProjectFiles(r.Context(), q.Get("repo"), q.Get("q"))
	if err != nil {
		return nil, &apiError{400, err}
	}
	return map[string]any{"files": files}, nil
}

func (a *consoleAPI) projectBranch(r *http.Request) (any, error) {
	dir := r.URL.Query().Get("repo")
	if !filepath.IsAbs(dir) {
		return nil, &apiError{400, lang.Errorf("프로젝트 절대 경로가 필요함")}
	}
	branch, err := a.conversations.ProjectBranch(r.Context(), dir)
	if err != nil {
		return nil, clientError(err)
	}
	return map[string]string{"branch": branch}, nil
}
