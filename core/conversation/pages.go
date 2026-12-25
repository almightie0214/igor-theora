package conversation

import (
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

// newBrowser makes the one that the pages of all conversations are in.
func (e *Engine) newBrowser() (*browser.Browser, error) {
	profiles, err := config.BrowserProfiles(e.Profile)
	return browser.New(browser.Options{Profiles: profiles, Own: e.OwnPort, Denied: e.pageDenied, Changed: e.PagesChanged,
		Report: func(err error) { e.Report(lang.Textf("브라우저 정리"), err) }}), err
}

// pageDenied tells whether a web rule of the project keeps the pages of a conversation from a host.
func (e *Engine) pageDenied(conversation, host string) bool {
	host, err := permission.NormalizeHost(host)
	if err != nil {
		return true
	}
	c, err := e.Store.Conversation(conversation)
	if err != nil {
		return true
	}
	e.settings.Lock()
	defer e.settings.Unlock()
	rules, err := e.loadRules()
	if err != nil {
		return true
	}
	allow, _, ruled := rules.Network(c.Project, host)
	return ruled && !allow
}

// served is an address of this computer, as a program prints where it can be reached.
var served = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]):\d+[^\s"'<>()|,]*`)

// servers finds the addresses of this computer that the shells and the background commands of a conversation printed, the latest first.
func (e *Engine) servers(id string) []string {
	screens := []*Screen{}
	for _, tab := range e.Terminals(id) {
		if tab.Ended() == nil {
			screens = append(screens, tab.Screen)
		}
	}
	for _, job := range e.Background(id) {
		if job.EndedAt.IsZero() {
			screens = append(screens, job.output)
		}
	}
	out := []string{}
	for _, s := range slices.Backward(screens) {
		for _, address := range slices.Backward(served.FindAllString(terminalEscape.ReplaceAllString(string(s.recent(screenKeep)), ""), -1)) {
			address = strings.NewReplacer("0.0.0.0", "localhost", "[::]", "localhost").Replace(strings.TrimRight(address, ".:;"))
			if u, err := browser.Address(address); err == nil && !e.OwnPort(browser.Port(u)) && !slices.Contains(out, address) && len(out) < pagesLimit {
				out = append(out, address)
			}
		}
	}
	return out
}
