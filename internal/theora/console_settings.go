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

func (a *consoleAPI) consoleSettings(*http.Request) (any, error) {
	var languages []languageChoice
	for _, l := range lang.Languages() {
		languages = append(languages, languageChoice{l, l.Name()})
	}
	return map[string]any{"language": a.language(), "languages": languages}, nil
}

// saveConsoleSettings changes the settings the body names and leaves the rest.
func (a *consoleAPI) saveConsoleSettings(r *http.Request) (any, error) {
	body := struct {
		Language lang.Language `json:"language"`
	}{a.language()}
	if err := decode(r, &body, 1024); err != nil {
		return nil, err
	}
	if err := config.SaveLanguage(a.home, body.Language); err != nil {
		return nil, &apiError{400, err}
	}
	a.settingsChanged()
	return a.consoleSettings(r)
}
