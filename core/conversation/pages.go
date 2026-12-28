package conversation

import (
	"context"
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
	return browser.New(browser.Options{Profiles: profiles, Own: e.OwnPort, Denied: e.pageDenied, Shell: e.shellReaches, Changed: e.PagesChanged,
		Report: func(err error) { e.Report(lang.Errorf("브라우저 정리"), err) }}), err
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

// shellReaches tells whether the shell of a conversation gets to a host elsewhere, but asks no person. For a page the judge
// looks at it as for a command, and only while the conversation is at work, for the words that it goes by are of that.
func (e *Engine) shellReaches(ctx context.Context, conversation, host string, port int) bool {
	host, err := permission.NormalizeHost(host)
	if err != nil {
		return false
	}
	c, err := e.Store.Conversation(conversation)
	if err != nil {
		return false
	}
	mode, plans := c.Mode, c.Planning
	e.mu.Lock()
	l := e.active[conversation]
	e.mu.Unlock()
	var x *executor
	if l != nil {
		l.mu.Lock()
		x, mode, plans = l.exec, l.modeLocked(), l.readsLocked() != nil
		l.mu.Unlock()
	}
	e.settings.Lock()
	rules, err := e.loadRules()
	way := ""
	if err == nil {
		way = connection(rules, c.Project, mode, plans, host)
	}
	e.settings.Unlock()
	switch {
	case way == "free", way == "allow":
		return true
	case way == "judge" && x != nil && !browser.Itself(host):
		allow, _ := x.decideNetwork(ctx, host, port, []string{lang.Say("패널 브라우저에 연 이 PC의 페이지가 부름")})
		return allow
	}
	kept, err := e.kept(c, Pending{Action: "web", Target: host})
	return err == nil && kept != nil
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
