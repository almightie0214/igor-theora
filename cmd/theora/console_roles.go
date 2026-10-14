package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleRoleLists(roles config.Roles) map[string][]config.Role {
	return map[string][]config.Role{
		"implementer": roles.Implementer.Entries(),
		"reviewer":    roles.Reviewer.Entries(),
		"maestro":     roles.Maestro.Entries(),
		"briefer":     roles.Briefer.Entries(),
		"designer":    roles.Designer.Entries(),
		"babysitter":  consoleWatchEntries(roles.Babysitter),
		"curator":     consoleWatchEntries(roles.Curator),
		"retro":       consoleWatchEntries(roles.Retro),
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
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "designer", "babysitter", "curator", "retro"} {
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
	for name, parent := range map[string]string{"maestro": "implementer", "briefer": "maestro", "designer": "maestro"} {
		if _, ok := fields.Roles[name]; !ok {
			inherited[name] = parent
		}
	}
	return inherited
}

func consoleArrayRoles(data json.RawMessage) (config.Roles, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return config.Roles{}, err
	}
	for _, name := range []string{"implementer", "reviewer", "maestro", "briefer", "designer"} {
		raw := bytes.TrimSpace(fields[name])
		if len(raw) == 0 || raw[0] != '[' {
			return config.Roles{}, fmt.Errorf("roles.%s must be an array", name)
		}
	}
	// The settings UI represents off as an empty optional array.
	for _, name := range []string{"babysitter", "curator", "retro"} {
		raw, ok := fields[name]
		if !ok {
			continue
		}
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 || raw[0] != '[' {
			return config.Roles{}, fmt.Errorf("roles.%s must be an array", name)
		}
		var entries []config.Role
		if err := json.Unmarshal(raw, &entries); err != nil {
			return config.Roles{}, err
		}
		if len(entries) == 0 {
			delete(fields, name)
		}
	}
	data, _ = json.Marshal(fields)
	var roles config.Roles
	if err := decodeConsole(data, &roles); err != nil {
		return config.Roles{}, err
	}
	return roles, nil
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
