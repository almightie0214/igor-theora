package theora

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/provider"
)

// lowSpace is how little room on the disk of the home the person should hear of.
const lowSpace = 5 << 30

// unreadFile is a file of settings that cannot be read.
type unreadFile struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
	err    error
}

func (a *consoleAPI) problemRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/problems":                  a.problems,
		"POST /api/problems/reveal":          a.revealUnread,
		"POST /api/settings/console/rewrite": a.rewriteConsoleSettings,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// unreadSettings reads each file of settings, as those who use it do. One that is not there gives the first values.
func (a *consoleAPI) unreadSettings() (all int, files []unreadFile) {
	folder := filepath.Join(a.home, "config")
	secrets, _ := config.SecretsDir(a.profile)
	files = []unreadFile{}
	settings := []struct {
		folder, name string
		read         func() error
	}{
		{folder, "console.json", func() error { _, err := config.ReadConsole(a.home); return err }},
		{folder, "theora.json", a.readModelSettings},
		{folder, "permissions.json", func() error { _, err := permission.Load(a.home, a.profile); return err }},
		{folder, "turned-on.json", func() error { _, err := config.IsTurnedOn(a.home, config.MCPKind); return err }},
		{secrets, "mcp.json", func() error { _, errs := config.LoadMCP(a.profile); return errs["mcp.json"] }},
		{folder, "desktop.json", func() error { _, err := config.ReadDesktop(a.home); return err }},
	}
	for _, file := range settings {
		if err := file.read(); err != nil {
			files = append(files, unreadFile{file.name, filepath.Join(file.folder, file.name), err.Error(), err})
		}
	}
	return len(settings), files
}

func (a *consoleAPI) readModelSettings() error {
	if _, err := config.ReadSettings(a.home, 0); err != nil {
		return err
	}
	if _, err := provider.ReadCheckedRoles(a.home); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, _, err := config.TaskSettings(a.home)
	return err
}

// problems is what the person should mend: files of settings that cannot be read, and a disk that is nearly full.
func (a *consoleAPI) problems(r *http.Request) (any, error) {
	_, files := a.unreadSettings()
	if !slices.ContainsFunc(files, func(f unreadFile) bool { return f.Name == "theora.json" }) {
		if err := a.rebindMended(); err != nil {
			return nil, err
		}
	}
	free, err := fileio.FreeSpace(a.home)
	if err != nil {
		return nil, err
	}
	answer := map[string]any{"files": files, "here": r.Host == a.addr}
	if free < lowSpace {
		answer["low_space"] = free
	}
	return answer, nil
}

// rebindMended gives conversations the models again once theora.json was mended by hand, or can be written again. What still keeps
// Theora from writing it is told where the models are.
func (a *consoleAPI) rebindMended() error {
	a.rolesMu.Lock()
	defer a.rolesMu.Unlock()
	if !a.rolesUnread.Load() && a.whyUnsettled() == nil {
		return nil
	}
	err := a.bindRoles()
	if err == nil {
		a.settingsChanged()
	} else if a.whyUnsettled() == nil {
		return err
	}
	return nil
}

// revealUnread shows a file that cannot be read in the file manager.
func (a *consoleAPI) revealUnread(r *http.Request) (any, error) {
	if err := a.onThisPC(r); err != nil {
		return nil, err
	}
	var body struct{ Name string }
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	_, files := a.unreadSettings()
	i := slices.IndexFunc(files, func(f unreadFile) bool { return f.Name == body.Name })
	if i < 0 {
		return nil, &apiError{http.StatusNotFound, lang.Errorf("읽지 못한 설정 파일이 아님: %s", body.Name)}
	}
	return okResult(ShowFile(files[i].Path))
}
