package theora

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

func (a *consoleAPI) memoryRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/memory":          a.memory,
		"PUT /api/memory":          a.saveMemory,
		"GET /api/memory/external": a.externalGuides,
		"POST /api/memory/reveal":  a.revealMemory,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// memory reads what new conversations of the project in the query take in. here tells that the screen is on this computer.
func (a *consoleAPI) memory(r *http.Request) (any, error) {
	guides, err := a.conversations.Guides(r.URL.Query().Get("repo"))
	return map[string]any{"guides": guides, "here": r.Host == a.addr}, clientError(err)
}

// saveMemory writes the person's memory, or with a repo that of the project.
func (a *consoleAPI) saveMemory(r *http.Request) (any, error) {
	var body struct{ Repo, Text, Hash string }
	if err := decode(r, &body, 16<<20); err != nil {
		return nil, err
	}
	g, err := a.conversations.SaveMemory(body.Repo, body.Text, body.Hash)
	if errors.Is(err, conversation.ErrGuideChanged) {
		return nil, &apiError{http.StatusConflict, err}
	}
	if err == nil {
		a.settingsChanged()
	}
	return g, clientError(err)
}

func (a *consoleAPI) revealMemory(r *http.Request) (any, error) {
	if err := a.onThisPC(r); err != nil {
		return nil, err
	}
	var body struct{ Repo string }
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	guides, err := a.conversations.Guides(body.Repo)
	if err != nil {
		return nil, clientError(err)
	}
	g := guides[min(1, len(guides)-1)]
	if g.At.IsZero() {
		return nil, &apiError{http.StatusNotFound, lang.Errorf("파일이 없습니다")}
	}
	return okResult(openFileManager(g.Path))
}

type externalGuide struct {
	Tool string `json:"tool"`
	Path string `json:"path"`
	Text string `json:"text"`
}

// externalGuides reads what the person tells every session of the other agent tools on this computer.
func (a *consoleAPI) externalGuides(*http.Request) (any, error) {
	guides := []externalGuide{}
	for _, g := range []externalGuide{{"Claude Code", ".claude/CLAUDE.md", ""}, {"Codex", ".codex/AGENTS.md", ""}, {"Antigravity", ".gemini/GEMINI.md", ""}} {
		data, err := fileio.ReadFile(filepath.Join(a.profile, filepath.FromSlash(g.Path)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, clientError(err)
		}
		g.Path, g.Text = "~/"+g.Path, string(data)
		guides = append(guides, g)
	}
	return guides, nil
}
