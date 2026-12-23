package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Console is how the person wants the console to look and act, the same on every device.
type Console struct {
	Theme     string   `json:"theme"`     // light, dark, or system
	Grouped   bool     `json:"grouped"`   // the sidebar groups conversations by project
	Send      string   `json:"send"`      // the key that sends: enter or ctrl-enter
	Reveal    string   `json:"reveal"`    // how a reply appears: by letter, word or paragraph
	Smooth    bool     `json:"smooth"`    // new words fade in
	Wrap      bool     `json:"wrap"`      // code wraps
	Sound     bool     `json:"sound"`     // a sound when the person is needed
	Work      string   `json:"work"`      // what a turn did: answer (only the answer), line or open
	Think     string   `json:"think"`     // summaries of the thinking: hide, fold or open
	Favorites []string `json:"favorites"` // projects listed first
}

func consolePath(home string) string { return filepath.Join(home, "config", "console.json") }

// ReadConsole gives the first choices until the person changes one.
func ReadConsole(home string) (Console, error) {
	c := Console{Theme: "system", Send: "enter", Reveal: "word", Smooth: true, Work: "line", Think: "fold", Favorites: []string{}}
	_, err := fileio.ReadJSON(consolePath(home), &c, true)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return c, err
}

// SaveConsole also drops the favorites whose folder is gone.
func SaveConsole(home string, c Console) error {
	for _, choice := range []struct {
		value string
		known []string
	}{{c.Theme, []string{"light", "dark", "system"}}, {c.Send, []string{"enter", "ctrl-enter"}}, {c.Reveal, []string{"letter", "word", "paragraph"}},
		{c.Work, []string{"answer", "line", "open"}}, {c.Think, []string{"hide", "fold", "open"}}} {
		if !slices.Contains(choice.known, choice.value) {
			return lang.Errorf("알 수 없는 화면 설정: %q", choice.value)
		}
	}
	c.Favorites = slices.DeleteFunc(append([]string{}, c.Favorites...), func(dir string) bool {
		_, err := os.Stat(dir)
		return errors.Is(err, os.ErrNotExist)
	})
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := fileio.EnsurePrivateDirectory(filepath.Dir(consolePath(home))); err != nil {
		return err
	}
	return fileio.WriteFile(consolePath(home), data, 0600)
}
