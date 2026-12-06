package taskloop

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/session"
)

func (r *run) loadMCP() error {
	var invalid map[string]string
	r.mcp, invalid = config.LoadMCP()
	for _, name := range slices.Sorted(maps.Keys(invalid)) {
		status := session.MCPStatus{Name: name, Error: invalid[name]}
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
	if status.Error == "" {
		if r.mcp[status.Name].URL != "" {
			r.mcpProgress(status.String())
		}
		return nil
	}
	return r.decide("decision", "harness", strings.TrimSpace(piece+" MCP 설정"), "MCP "+status.Name+" 제외 후 계속", status.Detail())
}

func (r *run) mcpProgress(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintln(r.opts.Progress, line)
}
