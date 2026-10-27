package main

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleRoleLists(roles config.Roles) map[string][]config.Role {
	return map[string][]config.Role{
		"implementer": consoleWatchEntries(roles.Implementer),
		"reviewer":    consoleWatchEntries(roles.Reviewer),
		"maestro":     consoleWatchEntries(roles.Maestro),
		"briefer":     consoleWatchEntries(roles.Briefer),
		"curator":     consoleWatchEntries(roles.Curator),
		"retro":       consoleWatchEntries(roles.Retro),
		"checker":     consoleWatchEntries(roles.Checker),
		"librarian":   consoleWatchEntries(roles.Librarian),
	}
}

func consoleWatchEntries(role config.Role) []config.Role {
	if role.Provider == "" {
		return []config.Role{}
	}
	return role.Entries()
}

func consoleRoleEntries(lists map[string][]config.Role) []config.Role {
	var entries []config.Role
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "curator", "retro", "checker", "librarian"} {
		entries = append(entries, lists[name]...)
	}
	return entries
}

func consoleRolesInherited(data []byte) map[string]string {
	var fields struct {
		Roles map[string]json.RawMessage `json:"roles"`
	}
	_ = json.Unmarshal(data, &fields)
	inherited := map[string]string{}
	for name, parent := range map[string]string{"maestro": "implementer", "briefer": "maestro"} {
		if _, ok := fields.Roles[name]; !ok {
			inherited[name] = parent
		}
	}
	return inherited
}

func consoleModelUsage(ctx context.Context, s *store.Store) (consoleRow, error) {
	rows, err := s.ModelUsage(ctx)
	if err != nil {
		return nil, err
	}
	result := []consoleRow{}
	var total store.ModelUsageRow
	for _, row := range rows {
		result = append(result, consoleModelUsageRow(row))
		total.Responses += row.Responses
		total.Input += row.Input
		total.Cached += row.Cached
		total.Output += row.Output
	}
	return consoleRow{"rows": result, "total": consoleModelUsageRow(total)}, nil
}

func consoleModelUsageRow(row store.ModelUsageRow) consoleRow {
	return consoleRow{"id": row.ID, "responses": row.Responses, "uncached": row.Input - row.Cached, "input": row.Input, "cached": row.Cached, "output": row.Output}
}
