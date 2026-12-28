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
		shells = append(shells, shellChoice{s.ID, sandbox.ShellTitle(s.ID)})
	}
	return shells
}

func (a *consoleAPI) consoleSettings(*http.Request) (any, error) {
	console, _ := config.ReadConsole(a.home) // problems tells of a file that cannot be read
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
	}{console, languages, installedEditors(), programFiles, a.shells()}, nil
}

// saveConsoleSettings changes the settings the body names and leaves the rest. Archives that are now too old go at once.
func (a *consoleAPI) saveConsoleSettings(r *http.Request) (any, error) {
	was, now, err := a.changeConsole(func(c *config.Console) error { return decode(r, c, 1<<20) })
	if err != nil {
		return nil, err
	}
	defer a.settingsChanged()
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
		return was, now, &apiError{http.StatusConflict, lang.Errorf("화면 설정을 읽지 못해 저장하지 않았습니다: %w", err)}
	}
	now = was.Clone()
	if err = change(&now); err == nil {
		if err = clientError(config.SaveConsole(a.home, now)); err == nil {
			a.followConsole(now)
		}
	}
	return was, now, err
}

// followConsole has what runs by itself go by the settings.
func (a *consoleAPI) followConsole(now config.Console) {
	if now.Language != lang.Current() {
		lang.Set(now.Language)
		a.output.publish(DesktopEvent{Language: now.Language})
		a.attended(a.conversations.RefreshAttention())
	}
	a.checkAwake()
	a.conversations.SetDaily(now.Daily)
}

// rewriteConsoleSettings puts the first choices in the place of a file that cannot be read, and only of such a one.
func (a *consoleAPI) rewriteConsoleSettings(r *http.Request) (any, error) {
	if err := a.rewriteConsole(); err != nil {
		return nil, err
	}
	a.settingsChanged()
	return a.consoleSettings(r)
}

func (a *consoleAPI) rewriteConsole() error {
	a.consoleSettingsMu.Lock()
	defer a.consoleSettingsMu.Unlock()
	first, err := config.ReadConsole(a.home)
	if err == nil {
		return &apiError{http.StatusConflict, lang.Errorf("화면 설정을 읽을 수 있어 다시 쓰지 않았습니다")}
	}
	if err := config.SaveConsole(a.home, first); err != nil {
		return err
	}
	a.followConsole(first)
	return nil
}
