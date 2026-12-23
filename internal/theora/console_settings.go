package theora

import (
	"net/http"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

type languageChoice struct {
	ID   lang.Language `json:"id"`
	Name string        `json:"name"`
}

type consoleChoices struct {
	config.Console
	Language lang.Language `json:"language"`
}

func (a *consoleAPI) consoleChoices() (consoleChoices, error) {
	console, err := config.ReadConsole(a.home)
	return consoleChoices{console, a.language()}, err
}

func (a *consoleAPI) consoleSettings(*http.Request) (any, error) {
	choices, err := a.consoleChoices()
	var languages []languageChoice
	for _, l := range lang.Languages() {
		languages = append(languages, languageChoice{l, l.Name()})
	}
	return struct {
		consoleChoices
		Languages []languageChoice `json:"languages"`
		// What this computer can open files with, for a screen on it.
		Editors  []config.Editor `json:"editors"`
		Programs []string        `json:"programs"`
	}{choices, languages, installedEditors(), programFiles}, err
}

// saveConsoleSettings changes the settings the body names and leaves the rest.
func (a *consoleAPI) saveConsoleSettings(r *http.Request) (any, error) {
	a.consoleSettingsMu.Lock()
	defer a.consoleSettingsMu.Unlock()
	choices, err := a.consoleChoices()
	if err != nil {
		return nil, err
	}
	if err := decode(r, &choices, 1<<20); err != nil {
		return nil, err
	}
	if err := config.SaveConsole(a.home, choices.Console); err != nil {
		return nil, clientError(err)
	}
	if err := config.SaveLanguage(a.home, choices.Language); err != nil {
		return nil, clientError(err)
	}
	a.settingsChanged()
	a.checkAwake()
	return a.consoleSettings(r)
}
