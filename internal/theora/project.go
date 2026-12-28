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

// projectTree reads the folders of a project that a person opened.
func (a *consoleAPI) projectTree(r *http.Request) (any, error) {
	q := r.URL.Query()
	folders, err := a.conversations.ProjectTree(r.Context(), q.Get("repo"), q["dir"])
	if err != nil {
		return nil, &apiError{400, err}
	}
	return map[string]any{"folders": folders}, nil
}

func (a *consoleAPI) projectChanged(r *http.Request) (any, error) {
	paths, err := a.conversations.ProjectChanged(r.Context(), r.URL.Query().Get("repo"))
	if err != nil {
		return nil, &apiError{400, err}
	}
	return map[string]any{"paths": paths}, nil
}

// projectHit is a line that holds the words, and how many more of its file do when it is the last one shown.
type projectHit struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
	More int    `json:"more,omitzero"`
}

func (a *consoleAPI) projectSearch(r *http.Request) (any, error) {
	q := r.URL.Query()
	words := q.Get("q")
	if words == "" {
		return nil, &apiError{400, lang.Errorf("찾을 글이 필요함")}
	}
	found, err := a.conversations.ProjectSearch(r.Context(), q.Get("repo"), words)
	if err != nil {
		return nil, &apiError{400, err}
	}
	hits := make([]projectHit, len(found.Lines))
	for i, l := range found.Lines {
		hits[i] = projectHit{l.Path, l.Number, l.Text, l.More}
	}
	return map[string]any{"hits": hits, "truncated": found.Truncated}, nil
}

// projectBranch reads only the branch in use, which lists and the message box show all the time, without starting Git.
func (a *consoleAPI) projectBranch(r *http.Request) (any, error) {
	dir, err := repoOf(r)
	if err != nil {
		return nil, err
	}
	project, branch, err := a.conversations.ProjectBranch(r.Context(), dir)
	return map[string]string{"project": project, "branch": branch}, clientError(err)
}

// projectGit reads what a menu of branches or commits offers, when it opens.
func (a *consoleAPI) projectGit(r *http.Request) (any, error) {
	dir, err := repoOf(r)
	if err != nil {
		return nil, err
	}
	git, err := a.conversations.ProjectGit(r.Context(), dir)
	return git, clientError(err)
}

func repoOf(r *http.Request) (string, error) {
	dir := r.URL.Query().Get("repo")
	if !filepath.IsAbs(dir) {
		return "", &apiError{400, lang.Errorf("프로젝트 절대 경로가 필요함")}
	}
	return dir, nil
}
