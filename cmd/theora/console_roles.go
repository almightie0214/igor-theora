package main

import (
	"context"
	"encoding/json"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func consoleRoleName(code, value string) string {
	name := map[string]string{
		"designer": "설계자", "implementer": "구현자", "reviewer": "검토자", "maestro": "조율자",
		"briefer": "보고자", "curator": "정리자", "retro": "회고자", "checker": "착륙 확인", "librarian": "사서",
		"implement": "구현자", "review": "검토자", "design": "설계자", "design_review": "검토자",
		"brief": "보고자", "curate": "정리자", "check": "착륙 확인", "grade": "심판", "goal_review": "검토자",
		"gate": "Gate", "merge": "조율자", "watch": "감시",
	}[value]
	if name == "" {
		return value
	}
	return lang.Text(code, name)
}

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
