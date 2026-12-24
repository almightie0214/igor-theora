package theora

import (
	"net/http"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

type languageChoice struct {
	ID   lang.Language `json:"id"`
	Name string        `json:"name"`
}

type shellChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *consoleAPI) shells() []shellChoice {
	shells := []shellChoice{}
	for _, s := range sandbox.Shells() {
		shells = append(shells, shellChoice{s.ID, sandbox.ShellTitle(s.ID, a.language())})
	}
	return shells
}

func (a *consoleAPI) consoleSettings(*http.Request) (any, error) {
	console, err := config.ReadConsole(a.home)
	var languages []languageChoice
	for _, l := range lang.Languages() {
		languages = append(languages, languageChoice{l, l.Name()})
	}
	return struct {
		config.Console
		Languages []languageChoice `json:"languages"`
		// What this computer can open files with, for a screen on it.
		Editors  []config.Editor `json:"editors"`
		Programs []string        `json:"programs"`
		Shells   []shellChoice   `json:"shells"`
	}{console, languages, installedEditors(), programFiles, a.shells()}, err
}

// saveConsoleSettings changes the settings the body names and leaves the rest. Archives that are now too old go at once.
func (a *consoleAPI) saveConsoleSettings(r *http.Request) (any, error) {
	was, now, err := a.changeConsole(func(c *config.Console) error { return decode(r, c, 1<<20) })
	if err != nil {
		return nil, err
	}
	defer a.settingsChanged()
	a.checkAwake()
	if now.DeleteAfter != was.DeleteAfter {
		if err := a.sweepItems(r.Context(), false); err != nil {
			return nil, lang.Errorf("설정은 저장했지만 보관본을 지우지 못했습니다: %w", err)
		}
	}
	return a.consoleSettings(r)
}

func (a *consoleAPI) changeConsole(change func(*config.Console) error) (was, now config.Console, err error) {
	a.consoleSettingsMu.Lock()
	defer a.consoleSettingsMu.Unlock()
	if was, err = config.ReadConsole(a.home); err != nil {
		return was, now, err
	}
	now = was
	if err = change(&now); err == nil {
		err = clientError(config.SaveConsole(a.home, now))
	}
	return was, now, err
}
