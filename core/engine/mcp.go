package engine

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/config"
)

func (e *Engine) loadMCP() ([]agent.MCPServer, map[string]string, error) {
	dir, err := config.SettingsDir()
	if err != nil {
		return nil, nil, err
	}
	servers, invalid, loadErr := config.LoadMCP(filepath.Join(dir, "mcp.json"))
	var entries []agent.MCPServer
	for name, s := range servers {
		entries = append(entries, agent.MCPServer{Name: name, Command: s.Command, Env: s.Env, URL: s.URL, Token: s.Token, Tools: s.Tools, Transport: e.httpTransport()})
	}
	if loadErr != nil {
		reason := loadErr.Error()
		var pathErr *os.PathError
		if errors.As(loadErr, &pathErr) {
			reason = "cannot read mcp.json"
		}
		invalid["file"] = reason
	}
	return entries, invalid, nil
}

func (e *Engine) httpTransport() http.RoundTripper {
	if e.deps.DialContext == nil {
		return nil
	}
	return &http.Transport{DialContext: e.deps.DialContext}
}

// Invalid names can contain credentials, so run notes do not publish them.
func (e *Engine) runMCPServers() ([]agent.MCPServer, []agent.MCPServerStatus) {
	servers, invalid, err := e.loadMCP()
	if err != nil {
		return nil, []agent.MCPServerStatus{{Name: "file", State: "error", Error: "failed to locate MCP settings"}}
	}
	var names []string
	for name := range invalid {
		names = append(names, name)
	}
	sort.Strings(names)
	var statuses []agent.MCPServerStatus
	for i, name := range names {
		statuses = append(statuses, agent.MCPServerStatus{Name: fmt.Sprintf("invalid server %d", i+1), State: "error", Error: invalid[name]})
	}
	return servers, statuses
}
