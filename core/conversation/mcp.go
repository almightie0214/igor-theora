package conversation

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/github"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// mcpServers is how the MCP servers of a session stand, guarded by live.mu.
type mcpServers struct {
	servers map[string]config.MCPServer
	// opened tells how each server that the person did not take away since was opened, nil for a session that opens none.
	opened  map[string]string
	lost    map[string]error // why a server cannot be called
	refresh map[string]bool  // re-list tools without interrupting the current turn
}

// mcpTurnedOn is without the servers that the person kept out of this conversation.
func (l *live) mcpTurnedOn() (servers map[string]config.MCPServer, warnings map[string]error) {
	servers, warnings = config.MCPTurnedOn(l.Home, l.Profile)
	for name := range maps.Keys(servers) {
		if l.leftOut.Has(store.LeftServer + name) {
			delete(servers, name)
		}
	}
	return servers, warnings
}

func (l *live) openMCP(s *session.Session) {
	servers, warnings := l.mcpTurnedOn()
	opened := map[string]string{}
	for name, s := range servers {
		opened[name] = s.Key()
	}
	l.mu.Lock()
	l.mcp = mcpServers{servers: servers, opened: opened, lost: map[string]error{}, refresh: map[string]bool{}}
	l.mu.Unlock()
	for name, problem := range warnings {
		s.Brief += "\nMCP " + name + ": " + problem.Error()
	}
	s.Tools.MCP = servers
	s.Tools.RefreshMCP = func(name string) bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		refresh := l.mcp.refresh[name]
		delete(l.mcp.refresh, name)
		return refresh
	}
	s.Tools.CheckMCP = func(name string, opened config.MCPServer) error {
		err := config.CheckMCP(l.Home, l.Profile, name, opened)
		if errors.Is(err, config.ErrMCPWithdrawn) { // The session closes it, and does not open it again.
			l.mu.Lock()
			delete(l.mcp.opened, name)
			l.mu.Unlock()
		}
		return err
	}
}

func (l *live) connected(status session.MCPStatus) {
	l.mu.Lock()
	server := l.mcp.servers[status.Name]

	if status.Err != nil {
		l.mcp.lost[status.Name] = status.Err
	}
	l.mu.Unlock()
	if l.MCPConnected != nil && !errors.Is(status.Err, config.ErrMCPWithdrawn) {
		l.MCPConnected(server, status)
	}
}

// merges tells whether an MCP tool merges a pull request at GitHub. What was let once would cover any other one too, and
// nothing takes a merge back.
func (l *live) merges(target string) bool {
	name, tool, _ := strings.Cut(target, "/")
	l.mu.Lock()
	defer l.mu.Unlock()
	return tool == github.MergePull && l.mcp.servers[name].GitHub() != ""
}

// outdated tells that since the session opened the MCP servers the person turned on, changed, logged in to or reached one
// again. A card that waits and a command that runs in the background would go with the session, so those keep it. Callers
// hold l.mu.
func (l *live) outdated() bool {
	if l.mcp.opened == nil || l.pending != nil || l.exec != nil && slices.ContainsFunc(l.exec.jobs, func(j *Job) bool { return j.EndedAt.IsZero() }) {
		return false
	}
	servers, _ := l.mcpTurnedOn()
	for name, s := range servers {
		if key := s.Key(); key != l.mcp.opened[name] && (s.Login == nil || s.Login.LoggedIn()) {
			return true
		}
	}
	return false
}

// MCPWorks follows an explicit reconnect or login. A working connection can
// also have an outdated tool list or authorization. Never restart a session
// because it reported its own successful connection.
func (e *Engine) MCPWorks(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, l := range e.active {
		l.mu.Lock()
		if _, opened := l.mcp.servers[name]; opened {
			delete(l.mcp.opened, name)
			l.mcp.refresh[name] = true
		}
		l.mu.Unlock()
	}
}

// Login is a server that a conversation's session cannot call before the person logs in, or puts in a token where the
// server takes no login of Theora's.
type Login struct {
	Name  string `json:"name"`
	Token bool   `json:"token,omitempty"`
}

func (e *Engine) logins(id string) []Login {
	e.mu.Lock()
	l := e.active[id]
	e.mu.Unlock()
	if l == nil {
		return nil
	}
	l.mu.Lock()
	opened, lost := l.mcp.servers, maps.Clone(l.mcp.lost)
	l.mu.Unlock()
	maps.DeleteFunc(lost, func(_ string, err error) bool {
		return !errors.Is(err, config.ErrMCPLogin) && !errors.Is(err, config.ErrMCPRelogin) && !errors.Is(err, config.ErrMCPToken)
	})
	if len(lost) == 0 {
		return nil
	}
	servers, _ := config.MCPTurnedOn(e.Home, e.Profile)
	maps.DeleteFunc(lost, func(name string, _ error) bool {
		s, on := servers[name]
		return !on || s.URL != opened[name].URL || s.Token != "" || s.Login != nil && s.Login.LoggedIn()
	})
	var logins []Login
	for _, name := range slices.Sorted(maps.Keys(lost)) {
		logins = append(logins, Login{name, errors.Is(lost[name], config.ErrMCPToken)})
	}
	return logins
}
