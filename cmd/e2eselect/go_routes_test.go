//theora:reads cmd/theora/*.go
package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSelectGoServerRoutes(t *testing.T) {
	t.Parallel()
	t.Run("real_repo_console_routes_ast", checkRealRepoConsoleRoutesAST)
	t.Run("non_console_and_cli_only_skip", checkNonConsoleAndCLIOnlySkip)
	t.Run("console_routes_matchers_dynamic_i18n_roles", checkConsoleRoutesMatchersDynamicI18nRoles)
	t.Run("shell_routes_and_fail_open", checkShellRoutesAndFailOpen)
}

func repoRoot() string {
	return filepath.Join("..", "..")
}

func checkRealRepoConsoleRoutesAST(t *testing.T) {
	t.Parallel()
	parsed, err := parseConsoleAST(repoRoot())
	if err != nil {
		t.Fatalf("parseConsoleAST(repo): %v", err)
	}
	if len(parsed.routeGroups) < 53 {
		t.Fatalf("routeGroups count = %d; want >= 53", len(parsed.routeGroups))
	}
	names := make([]string, 0, len(parsed.routeGroups))
	for name := range parsed.routeGroups {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		routes := extractGroupRoutes(name, parsed.funcs)
		if len(routes) == 0 {
			t.Fatalf("group %s extracted 0 routes", name)
		}
		for _, rt := range routes {
			if rt.unknown || len(rt.patterns) == 0 {
				t.Fatalf("group %s has unknown route: %+v", name, rt)
			}
		}
	}
}

func serverFixtureFiles() map[string]string {
	files := baseConsoleFiles()
	files["cmd/theora/console_routes.go"] = fixtureConsoleRoutesGo
	files["cmd/theora/handlers.go"] = fixtureConsoleHandlersGo
	return files
}

const fixtureConsoleRoutesGo = `package main

import "strings"

type consoleRoute struct {
	path  string
	match func(string) bool
	shell bool
	api   func() int
	serve func() int
}

func consolePostRoute(path string, fn func() int) consoleRoute {
	return consoleRoute{path: path, serve: fn}
}

func consoleJoinRoutes(groups ...[]consoleRoute) []consoleRoute {
	var out []consoleRoute
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

func consoleRoutes() []consoleRoute {
	return consoleJoinRoutes(
		consoleUsageAPIRoutes(),
		consoleCompareRoutes(),
		consoleDesignRoutes(),
		consoleLogRoutes(),
		consoleStatusRoutes(),
		consoleTaskRoutes(),
		consoleInboxRoutes(),
		consoleLifecycleWriteRoutes(),
		consoleProjectWriteRoutes(),
		consoleMCPWriteRoutes(),
		consoleExecutionWriteRoutes(),
		consoleRolesRoutes(),
		consoleCLIUsageRoutes(),
		consoleCLIRunRoutes(),
		consoleMixedUnmappedRoutes(),
	)
}

func uiHandlerRoutes() []consoleRoute { return consoleRoutes() }
func uicheckCommand() int             { return len(uiHandlerRoutes()) }
func uicheckQuestions() int           { return 1 }
func unusedCLICommand() int           { return nonConsoleHelper() }
func nonConsoleHelper() int           { return 1 }

func compareReportPath(path, prefix string) bool { return strings.HasPrefix(path, prefix) }
func designAddress(path, prefix string) (int, bool) {
	return 1, strings.HasPrefix(path, prefix)
}
func consoleLogAddress(path, prefix string) bool {
	_, ok := strings.CutPrefix(path, prefix)
	return ok
}
`

const fixtureConsoleHandlersGo = `package main

import (
	"strings"

	"example.org/app/core/config"
)

func usageAPIHandler() int     { return len("/") + 1 }
func compareReportHandler() int { return 1 }
func designHandler() int        { return 1 }
func logHandler() int           { return 1 }
func statusHandler() int        { return 1 }
func taskHandler() int          { return 1 }
func inboxHandler() int         { return 1 }
func lifecycleHandler() int     { return 1 }
func projectWriteHandler() int  { return 1 }
func mcpWriteHandler() int      { return 1 }
func executionHandler() int     { return 1 }
func rolesHandler() int         { return config.RoleContracts() }
func cliUsageHandler() int      { return 1 }
func cliRunHandler() int        { return 1 }
func mixedHandler() int         { return 1 }

func consoleUsageAPIRoutes() []consoleRoute {
	return []consoleRoute{{path: "/api/usage", api: usageAPIHandler}}
}
func consoleCompareRoutes() []consoleRoute {
	return []consoleRoute{
		{match: func(path string) bool { return compareReportPath(path, "/compare/report/") }, shell: true},
		{match: func(path string) bool { return compareReportPath(path, "/api/compare/report/") }, api: compareReportHandler},
	}
}
func consoleDesignRoutes() []consoleRoute {
	return []consoleRoute{
		{match: func(path string) bool { _, ok := designAddress(path, "/design/"); return ok }, shell: true},
		{match: func(path string) bool { _, ok := designAddress(path, "/api/design/"); return ok }, serve: designHandler},
	}
}
func consoleLogRoutes() []consoleRoute {
	return []consoleRoute{
		{match: func(path string) bool { return consoleLogAddress(path, "/api/log/") }, api: logHandler},
	}
}
func consoleStatusRoutes() []consoleRoute {
	return []consoleRoute{{match: func(path string) bool {
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		return parts[0] == "status" && (len(parts) == 1 || len(parts) == 2 && parts[1] != "")
	}, serve: statusHandler}}
}
func consoleTaskRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/", shell: true, api: taskHandler},
		{path: "/tasks", shell: true},
		{match: taskAddress, shell: true},
	}
}
func taskAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return len(parts) == 3 && parts[0] == "task"
}
func consoleInboxRoutes() []consoleRoute {
	return []consoleRoute{{path: "/inbox", shell: true, api: inboxHandler}}
}
func consoleLifecycleWriteRoutes() []consoleRoute {
	return []consoleRoute{
		consolePostRoute("/engine/start", lifecycleHandler),
		consolePostRoute("/engine/stop", lifecycleHandler),
		consolePostRoute("/ui/restart", lifecycleHandler),
		consolePostRoute("/ui/stop", lifecycleHandler),
	}
}
func consoleProjectWriteRoutes() []consoleRoute {
	var routes []consoleRoute
	for _, p := range []string{"/project/add", "/project/remove"} {
		routes = append(routes, consolePostRoute(p, projectWriteHandler))
	}
	return routes
}
func consoleMCPWriteRoutes() []consoleRoute {
	return []consoleRoute{
		consolePostRoute("/mcp/add", mcpWriteHandler),
		consolePostRoute("/mcp/delete", mcpWriteHandler),
	}
}
func consoleExecutionWriteRoutes() []consoleRoute {
	return []consoleRoute{
		consolePostRoute("/execution", executionHandler),
		consolePostRoute("/execution/priority", executionHandler),
	}
}
func consoleRolesRoutes() []consoleRoute {
	return []consoleRoute{{path: "/settings/roles", shell: true, api: rolesHandler}}
}
func consoleCLIUsageRoutes() []consoleRoute {
	return []consoleRoute{{match: consoleUsageAddress, serve: cliUsageHandler}}
}
func consoleUsageAddress(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	return len(parts) == 2 && parts[0] == "usage" && parts[1] != ""
}
func consoleCLIRunRoutes() []consoleRoute {
	return []consoleRoute{consolePostRoute("/run", cliRunHandler)}
}
func consoleMixedUnmappedRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/api/usage", api: mixedHandler},
		{path: "/api/totally-unknown", api: mixedHandler},
	}
}
`

func checkNonConsoleAndCLIOnlySkip(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, file, oldStr, newStr string
	}{
		{"policy_pkg", "core/policy/p.go", "return 1", "return 2"},
		{"non_console_cli_func", "cmd/theora/console_routes.go", "func nonConsoleHelper() int           { return 1 }", "func nonConsoleHelper() int           { return 2 }"},
		{"cli_usage_route", "cmd/theora/handlers.go", "func cliUsageHandler() int      { return 1 }", "func cliUsageHandler() int      { return 2 }"},
		{"cli_run_route", "cmd/theora/handlers.go", "func cliRunHandler() int        { return 1 }", "func cliRunHandler() int        { return 2 }"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := serverFixtureFiles()
			f := newTestFixture(t, files)
			f.write(t, tc.file, strings.Replace(files[tc.file], tc.oldStr, tc.newStr, 1))
			e2eRes := f.runSelect(t, []string{"M\t" + tc.file}, false, false)
			assertDecision(t, e2eRes.Decision, "skip", nil)
			uiRes := f.runSelect(t, []string{"M\t" + tc.file}, true, false)
			assertDecision(t, uiRes.Decision, "skip", nil)
		})
	}
}

func checkConsoleRoutesMatchersDynamicI18nRoles(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, file, oldStr, newStr string
		wantSpecs                  []string
	}{
		{"usage_api_no_slash_false_positive", "cmd/theora/handlers.go", `func usageAPIHandler() int     { return len("/") + 1 }`, `func usageAPIHandler() int     { return len("/") + 2 }`, []string{"web/e2e/usage.spec.ts"}},
		{"compare_report_closure_binding", "cmd/theora/handlers.go", "func compareReportHandler() int { return 1 }", "func compareReportHandler() int { return 2 }", []string{"web/e2e/compare.spec.ts"}},
		{"design_closure_binding", "cmd/theora/handlers.go", "func designHandler() int        { return 1 }", "func designHandler() int        { return 2 }", []string{"web/e2e/workspace.spec.ts"}},
		{"log_closure_binding", "cmd/theora/handlers.go", "func logHandler() int           { return 1 }", "func logHandler() int           { return 2 }", []string{"web/e2e/log.spec.ts"}},
		{"status_segment_route_to_e2e", "cmd/theora/handlers.go", "func statusHandler() int        { return 1 }", "func statusHandler() int        { return 2 }", []string{"web/e2e/boot.spec.ts"}},
		{"header_runtime_lifecycle_to_boot", "cmd/theora/handlers.go", "func lifecycleHandler() int     { return 1 }", "func lifecycleHandler() int     { return 2 }", []string{"web/e2e/boot.spec.ts"}},
		{"project_plus_concat_dynamic_scan", "cmd/theora/handlers.go", "func projectWriteHandler() int  { return 1 }", "func projectWriteHandler() int  { return 2 }", []string{"web/e2e/projects.spec.ts"}},
		{"mcp_template_head_dynamic_scan", "cmd/theora/handlers.go", "func mcpWriteHandler() int      { return 1 }", "func mcpWriteHandler() int      { return 2 }", []string{"web/e2e/assistant.spec.ts"}},
		{"execution_plus_concat_dynamic_scan", "cmd/theora/handlers.go", "func executionHandler() int     { return 1 }", "func executionHandler() int     { return 2 }", []string{"web/e2e/board.spec.ts", "web/e2e/decisions.spec.ts", "web/e2e/log.spec.ts"}},
		{"translation_json_single_key", "core/lang/en/api.json", `"usage.title": "Usage v1"`, `"usage.title": "Usage v2"`, []string{"web/e2e/usage.spec.ts"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			files := serverFixtureFiles()
			f := newTestFixture(t, files)
			f.write(t, tc.file, strings.Replace(files[tc.file], tc.oldStr, tc.newStr, 1))
			e2eRes := f.runSelect(t, []string{"M\t" + tc.file}, false, false)
			assertDecision(t, e2eRes.Decision, "specs", tc.wantSpecs)
			uiRes := f.runSelect(t, []string{"M\t" + tc.file}, true, false)
			if tc.name == "status_segment_route_to_e2e" {
				// /status is only referenced directly by boot.spec.ts, not web/src screens.
				assertDecision(t, uiRes.Decision, "skip", nil)
			} else {
				assertDecision(t, uiRes.Decision, "run", nil)
			}
		})
	}

	t.Run("roles_embed_reaches_server_route", func(t *testing.T) {
		t.Parallel()
		files := serverFixtureFiles()
		// Route /settings/roles maps to target "roles-models"; add roles-models to this fixture.
		files["web/src/screens/roles-models/settings.tsx"] = "export default { id: 'roles-models' };\n"
		files["web/e2e/roles-models.spec.ts"] = "export const s = 'roles';\n"
		files["web/e2e/owners.json"] = strings.Replace(files["web/e2e/owners.json"], `"theme.spec.ts": [`, `"roles-models.spec.ts": ["roles-models"],`+"\n  "+`"theme.spec.ts": [`, 1)
		f := newTestFixture(t, files)
		f.write(t, "roles/implementer/AGENTS.md", "implementer rules v2\n")
		res := f.runSelect(t, []string{"M\troles/implementer/AGENTS.md"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/roles-models.spec.ts"})
	})
}

func checkShellRoutesAndFailOpen(t *testing.T) {
	t.Parallel()
	t.Run("shell_inbox", func(t *testing.T) {
		t.Parallel()
		files := serverFixtureFiles()
		f := newTestFixture(t, files)
		f.write(t, "cmd/theora/handlers.go", strings.Replace(files["cmd/theora/handlers.go"], "func inboxHandler() int         { return 1 }", "func inboxHandler() int         { return 2 }", 1))
		res := f.runSelect(t, []string{"M\tcmd/theora/handlers.go"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/inbox.spec.ts"})
	})

	t.Run("shell_task_includes_graph", func(t *testing.T) {
		t.Parallel()
		files := serverFixtureFiles()
		f := newTestFixture(t, files)
		f.write(t, "cmd/theora/handlers.go", strings.Replace(files["cmd/theora/handlers.go"], "func taskHandler() int          { return 1 }", "func taskHandler() int          { return 2 }", 1))
		res := f.runSelect(t, []string{"M\tcmd/theora/handlers.go"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/board.spec.ts", "web/e2e/decisions.spec.ts", "web/e2e/graph.spec.ts", "web/e2e/workspace.spec.ts"})
	})

	t.Run("mixed_group_with_one_unmapped_route_fails_open", func(t *testing.T) {
		t.Parallel()
		files := serverFixtureFiles()
		f := newTestFixture(t, files)
		f.write(t, "cmd/theora/handlers.go", strings.Replace(files["cmd/theora/handlers.go"], "func mixedHandler() int         { return 1 }", "func mixedHandler() int         { return 2 }", 1))
		e2eRes := f.runSelect(t, []string{"M\tcmd/theora/handlers.go"}, false, false)
		if e2eRes.Decision.Mode != "all" || !strings.Contains(e2eRes.Decision.Reason, "/api/totally-unknown") {
			t.Fatalf("mixed unmapped e2e = %+v; want all with /api/totally-unknown", e2eRes.Decision)
		}
		uiRes := f.runSelect(t, []string{"M\tcmd/theora/handlers.go"}, true, false)
		if uiRes.Decision.Mode != "run" || !strings.Contains(uiRes.Decision.Reason, "/api/totally-unknown") {
			t.Fatalf("mixed unmapped uicheck = %+v; want run with /api/totally-unknown", uiRes.Decision)
		}
	})

	t.Run("common_server_frame_fails_open", func(t *testing.T) {
		t.Parallel()
		files := serverFixtureFiles()
		f := newTestFixture(t, files)
		f.write(t, "cmd/theora/console_routes.go", strings.Replace(files["cmd/theora/console_routes.go"], "func uicheckQuestions() int           { return 1 }", "func uicheckQuestions() int           { return 2 }", 1))
		e2eRes := f.runSelect(t, []string{"M\tcmd/theora/console_routes.go"}, false, false)
		if e2eRes.Decision.Mode != "all" {
			t.Fatalf("uicheckQuestions e2e = %+v; want all", e2eRes.Decision)
		}
		uiRes := f.runSelect(t, []string{"M\tcmd/theora/console_routes.go"}, true, false)
		if uiRes.Decision.Mode != "run" {
			t.Fatalf("uicheckQuestions uicheck = %+v; want run", uiRes.Decision)
		}
	})
}
