package taskloop

import (
	"fmt"
	"maps"
	"slices"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
)

func (r *run) loadMCP() error {
	var invalid map[string]error
	r.mcp, invalid = config.MCPTurnedOn(r.opts.Home, r.opts.Profile)
	r.mcpDropped = map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(invalid)) {
		status := session.MCPStatus{Name: name, MCPProbe: session.MCPProbe{Err: invalid[name]}}
		r.mcpWarnings += "\n" + status.String()
		if err := r.recordMCP("", "harness", "", status); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) recordMCP(piece, role, path string, status session.MCPStatus) error {
	if err := r.event(piece, role, "mcp", status.String(), path); err != nil {
		return err
	}
	if status.Err == nil {
		if r.liveMCP()[status.Name].URL != "" {
			r.mcpProgress(status.String())
		}
		return nil
	}
	// A dropped server stays out of the Task's later sessions, so one decision covers it.
	r.mu.Lock()
	first := !r.mcpDropped[status.Name]
	if first {
		r.mcpDropped[status.Name] = true
		r.mcp = maps.Clone(r.mcp)
		delete(r.mcp, status.Name)
	}
	r.mu.Unlock()
	if !first {
		return nil
	}
	situation := lang.Say("MCP 설정")
	if piece != "" {
		situation = lang.Say("%s MCP 설정", piece)
	}
	return r.decide("decision", "harness", situation, lang.Say("MCP %s 제외 후 계속", status.Name), status.Detail())
}

func (r *run) checkMCP(name string, opened config.MCPServer) error {
	return config.CheckMCP(r.opts.Home, r.opts.Profile, name, opened)
}

func (r *run) liveMCP() map[string]config.MCPServer {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.mcp
}

// Progress has its own lock; the run state lock is not needed to print.
func (r *run) mcpProgress(line string) { fmt.Fprintln(r.opts.Progress, line) }
