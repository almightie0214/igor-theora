package theora

import (
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/github"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// gitHub is what the console holds of GitHub: a connection to the GitHub server that the person turned on, over which it
// calls tools without a model, and what it read there. None of it outlives the console.
type gitHub struct {
	mu   sync.Mutex
	open *gitHubServer
	// GitHub takes no calls with limitedKey until that is over.
	limited    *github.Failure
	limitedKey string
	pulls      map[string]*pullRead
	lists      map[string]*pullList // by place
	repos      map[string]*repoRead // by place, for the GitHub screen
}

// gitHubServer is a connection. It ends some time after its last call, when a call finds it broken, and as soon as the
// person turns the server off or changes it.
type gitHubServer struct {
	name   string
	server config.MCPServer
	life   context.Context
	end    context.CancelFunc
	ready  chan struct{} // closed once there are calls, or an err
	calls  *session.MCPCalls
	err    error
	// These are guarded by gitHub.mu.
	using  int
	idle   *time.Timer
	proven bool // an answer came over it
}

const gitHubIdle = 5 * time.Minute

// toolset finds the only tools that an address of GitHub's server offers, as in https://api.githubcopilot.com/mcp/x/issues.
var toolset = regexp.MustCompile(`/x/([^/]+)`)

// gitHubNamed finds the server for a GitHub, such as github.com, among those that are on: the first by its name that offers
// the tools for pull requests.
func (a *consoleAPI) gitHubNamed(host string) (string, config.MCPServer, bool) {
	servers, _ := config.MCPTurnedOn(a.home, a.profile)
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		only := toolset.FindStringSubmatch(servers[name].URL)
		if servers[name].GitHub() == host && (only == nil || slices.Contains([]string{"all", "default", "pull_requests"}, only[1])) {
			return name, servers[name], true
		}
	}
	return "", config.MCPServer{}, false
}

// hosted is a repository at a GitHub, such as github.com.
type hosted struct {
	github.Repository
	host    string
	server  string // tells the server that is on for that GitHub from any other, empty without one
	actions bool   // false for an address restricted to pull requests or the default toolset
}

// hostedAt gives the one at a place such as github.com/almond-lab/demo-kit, nil where no GitHub is.
func (a *consoleAPI) hostedAt(place string) *hosted {
	parts := strings.Split(place, "/")
	if len(parts) != 3 {
		return nil
	}
	h := hosted{Repository: github.Repository{Owner: parts[1], Name: parts[2]}, host: strings.ToLower(parts[0])}
	if _, server, ok := a.gitHubNamed(h.host); ok {
		h.server = server.Key()
		only := toolset.FindStringSubmatch(server.URL)
		h.actions = only == nil || only[1] == "all"
	} else if h.host != "github.com" && !strings.HasSuffix(h.host, ".ghe.com") {
		return nil
	}
	h.Ask = func(ctx context.Context, tool string, args map[string]any) (string, error) {
		return a.askGitHub(ctx, h.host, tool, args)
	}
	return &h
}

// askGitHub calls a tool and gives its words, or a *github.Failure. A connection that worked may have ended meanwhile: what
// changes nothing is then asked once more over a new one, and so is what did not reach the server.
func (a *consoleAPI) askGitHub(ctx context.Context, host, tool string, args map[string]any) (string, error) {
	for again := false; ; again = true {
		s, err := a.useGitHub(host)
		if err != nil {
			return "", err
		}
		words, refused, err := s.call(ctx, tool, args)
		worked := a.leaveGitHub(s, err == nil, ctx.Err() == nil)
		switch {
		case err == nil && refused:
			return "", a.failedAt(s, github.Refusal(words, time.Now()), config.ErrMCPToken)
		case err == nil:
			return words, nil
		case ctx.Err() != nil:
			return "", ctx.Err()
		case !again && worked && (github.Reads(tool) || errors.Is(err, mcp.ErrSessionMissing)):
			continue
		}
		f := &github.Failure{Why: github.Offline, Said: err.Error()}
		if errors.Is(err, config.ErrMCPToken) || errors.Is(err, config.ErrMCPLogin) || errors.Is(err, config.ErrMCPRelogin) {
			f.Why = github.NoToken
		}
		return "", a.failedAt(s, f, err)
	}
}

// failedAt remembers what the next calls, or the settings, have to know of a failure.
func (a *consoleAPI) failedAt(s *gitHubServer, f *github.Failure, err error) error {
	f.Server = s.name
	switch f.Why {
	case github.NoToken:
		a.mcpConnected(s.name, s.server, session.MCPProbe{Err: err})
	case github.Limited:
		a.github.mu.Lock()
		defer a.github.mu.Unlock()
		a.github.limited, a.github.limitedKey = f, s.server.Key()
	}
	return f
}

func (a *consoleAPI) useGitHub(host string) (*gitHubServer, error) {
	name, server, ok := a.gitHubNamed(host)
	if !ok {
		return nil, &github.Failure{Why: github.Refused, Said: config.ErrMCPWithdrawn.Error()}
	}
	g := &a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.limited != nil && g.limitedKey == server.Key() && time.Now().Before(g.limited.Until) {
		return nil, g.limited
	}
	s := g.open
	if s == nil || s.life.Err() != nil || s.name != name || s.server.Key() != server.Key() {
		if s != nil {
			s.end()
		}
		s = a.openGitHub(name, server)
		g.open = s
	}
	s.using++
	s.idle.Stop()
	return s, nil
}

func (a *consoleAPI) openGitHub(name string, server config.MCPServer) *gitHubServer {
	life, end := context.WithCancel(a.ctx)
	s := &gitHubServer{name: name, server: server, life: life, end: end, ready: make(chan struct{}), idle: time.AfterFunc(gitHubIdle, end)}
	a.wg.Go(func() {
		defer end()
		if server.URL == "" { // What the last console left of such workers goes first.
			s.err = a.conversations.WaitForFolders(life)
		}
		if s.err == nil {
			// Actions is not a default toolset. Leave explicitly scoped addresses alone.
			sets := ""
			if server.URL != "" && !toolset.MatchString(server.URL) {
				sets = "pull_requests,actions"
			}
			s.calls, s.err = a.mcpHost().Open(life, name, server, sets)
		}
		close(s.ready)
		if s.err != nil {
			return
		}
		<-life.Done()
		if err := s.calls.Close(); err != nil {
			a.output.report(lang.Errorf("GitHub 서버와의 연결을 정리하지 못함"), err)
		}
	})
	return s
}

func (s *gitHubServer) call(ctx context.Context, tool string, args map[string]any) (string, bool, error) {
	select {
	case <-ctx.Done():
		return "", false, ctx.Err()
	case <-s.ready:
	}
	if s.err != nil {
		return "", false, s.err
	}
	return s.calls.Call(ctx, tool, args)
}

// leaveGitHub ends one use of a connection, and the connection too when it did not answer someone who waited. It tells
// whether an answer had come over it before.
func (a *consoleAPI) leaveGitHub(s *gitHubServer, answered, waited bool) bool {
	a.github.mu.Lock()
	defer a.github.mu.Unlock()
	worked := s.proven
	if s.using--; s.using == 0 {
		s.idle.Reset(gitHubIdle)
	}
	if answered {
		s.proven = true
	} else if waited {
		s.end()
	}
	return worked
}

// checkGitHub ends the connection to a server that the person has taken away or changed.
func (a *consoleAPI) checkGitHub() {
	a.github.mu.Lock()
	defer a.github.mu.Unlock()
	if s := a.github.open; s != nil && config.CheckMCP(a.home, a.profile, s.name, s.server) != nil {
		s.end()
	}
}
