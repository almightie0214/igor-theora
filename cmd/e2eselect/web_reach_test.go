package main

import (
	"encoding/json"
	"testing"
)

func TestSelectWebReachability(t *testing.T) {
	t.Parallel()
	t.Run("barrel_reexport_single_decl", checkBarrelReexportSingleDecl)
	t.Run("plugin_modifications_stop_at_owner", checkPluginModifyStopsAtOwner)
	t.Run("plugin_deletion_and_host_expansion", checkPluginDeleteAndHostExpand)
	t.Run("css_import_chain_orphan_and_global", checkCSSImportChainOrphanAndGlobal)
}

func checkBarrelReexportSingleDecl(t *testing.T) {
	t.Parallel()
	f := newTestFixture(t, baseConsoleFiles())
	f.write(t, "web/src/data/a.ts", "export function readUsageMetric() { return 'usage-v2'; }\n")

	res := f.runSelect(t, []string{"M\tweb/src/data/a.ts"}, false, false)
	assertDecision(t, res.Decision, "specs", []string{"web/e2e/usage.spec.ts"})
	if !res.BuiltGraph {
		t.Fatal("expected codegraph build")
	}

	uiRes := f.runSelect(t, []string{"M\tweb/src/data/a.ts"}, true, false)
	assertDecision(t, uiRes.Decision, "run", nil)
}

func checkPluginModifyStopsAtOwner(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		file      string
		content   string
		wantSpecs []string
	}{
		{
			name:      "route_tsx_modify",
			file:      "web/src/screens/usage/route.tsx",
			content:   "import { UsageScreen } from './UsageScreen';\nexport default { name: 'usage', title: 'v2', Screen: UsageScreen };\n",
			wantSpecs: []string{"web/e2e/usage.spec.ts"},
		},
		{
			name:      "settings_tsx_modify",
			file:      "web/src/screens/accounts/settings.tsx",
			content:   "export default { id: 'accounts', label: 'accounts-v2' };\n",
			wantSpecs: []string{"web/e2e/accounts.spec.ts"},
		},
		{
			name:      "detailTab_tsx_modify",
			file:      "web/src/screens/log/detailTab.tsx",
			content:   "export function readLog(g: string, t: string) { return `/api/log/${g}/${t}` + '-v2'; }\nexport default { id: 'log', readLog };\n",
			wantSpecs: []string{"web/e2e/log.spec.ts"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newTestFixture(t, baseConsoleFiles())
			f.write(t, tc.file, tc.content)
			res := f.runSelect(t, []string{"M\t" + tc.file}, false, false)
			assertDecision(t, res.Decision, "specs", tc.wantSpecs)
		})
	}
}

func checkPluginDeleteAndHostExpand(t *testing.T) {
	t.Parallel()
	t.Run("delete_route_expands_to_boot", func(t *testing.T) {
		t.Parallel()
		f := newTestFixture(t, baseConsoleFiles())
		f.remove(t, "web/src/screens/usage/route.tsx")
		f.remove(t, "web/e2e/usage.spec.ts")
		f.write(t, "web/e2e/owners.json", removeOwnerKey(t, baseConsoleFiles()["web/e2e/owners.json"], "usage.spec.ts"))
		// Keep owners.json out of changed-file so we test route deletion directly.
		res := f.runSelect(t, []string{"D\tweb/src/screens/usage/route.tsx"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/boot.spec.ts"})
	})

	t.Run("delete_settings_plugin_expands_all_settings", func(t *testing.T) {
		t.Parallel()
		f := newTestFixture(t, baseConsoleFiles())
		f.remove(t, "web/src/screens/accounts/settings.tsx")
		f.remove(t, "web/e2e/accounts.spec.ts")
		f.write(t, "web/e2e/owners.json", removeOwnerKey(t, baseConsoleFiles()["web/e2e/owners.json"], "accounts.spec.ts"))
		res := f.runSelect(t, []string{"D\tweb/src/screens/accounts/settings.tsx"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/assistant.spec.ts", "web/e2e/settings.spec.ts", "web/e2e/theme.spec.ts"})
	})

	t.Run("delete_detailTab_plugin_expands_detail_tabs", func(t *testing.T) {
		t.Parallel()
		f := newTestFixture(t, baseConsoleFiles())
		f.remove(t, "web/src/screens/log/detailTab.tsx")
		f.remove(t, "web/e2e/log.spec.ts")
		f.write(t, "web/e2e/owners.json", removeOwnerKey(t, baseConsoleFiles()["web/e2e/owners.json"], "log.spec.ts"))
		res := f.runSelect(t, []string{"D\tweb/src/screens/log/detailTab.tsx"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/board.spec.ts", "web/e2e/decisions.spec.ts"})
	})

	t.Run("modify_settings_host_expands_all_settings_plugins", func(t *testing.T) {
		t.Parallel()
		f := newTestFixture(t, baseConsoleFiles())
		f.write(t, "web/src/screens/settings/SettingsScreen.tsx", "import { externalSections } from './contract';\nexport function SettingsScreen() { return externalSections().length + 42; }\n")
		res := f.runSelect(t, []string{"M\tweb/src/screens/settings/SettingsScreen.tsx"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/accounts.spec.ts", "web/e2e/assistant.spec.ts", "web/e2e/settings.spec.ts", "web/e2e/theme.spec.ts"})
	})

	t.Run("modify_detail_host_expands_all_detail_plugins", func(t *testing.T) {
		t.Parallel()
		f := newTestFixture(t, baseConsoleFiles())
		f.write(t, "web/src/screens/detail/TaskDetail.tsx", "import { externalDetailTabs } from './tabs';\nexport function TaskDetail() { return externalDetailTabs().length + 99; }\n")
		res := f.runSelect(t, []string{"M\tweb/src/screens/detail/TaskDetail.tsx"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/board.spec.ts", "web/e2e/decisions.spec.ts", "web/e2e/log.spec.ts"})
	})

	t.Run("modify_app_host_reaches_boot", func(t *testing.T) {
		t.Parallel()
		f := newTestFixture(t, baseConsoleFiles())
		f.write(t, "web/src/app/App.tsx", "export const appRoutes = Object.values(import.meta.glob('../screens/*/route.tsx', { eager: true, import: 'default' }));\nexport function App() { return appRoutes.length + 1; }\n")
		res := f.runSelect(t, []string{"M\tweb/src/app/App.tsx"}, false, false)
		assertDecision(t, res.Decision, "specs", []string{"web/e2e/boot.spec.ts"})
	})
}

func checkCSSImportChainOrphanAndGlobal(t *testing.T) {
	t.Parallel()
	f := newTestFixture(t, baseConsoleFiles())
	// Transitive CSS @import chain (sub.css -> usage.css -> UsageScreen.tsx) narrows to usage.
	f.write(t, "web/src/screens/usage/sub.css", ".usage-sub { color: green; }\n")
	res := f.runSelect(t, []string{"M\tweb/src/screens/usage/sub.css"}, false, false)
	assertDecision(t, res.Decision, "specs", []string{"web/e2e/usage.spec.ts"})

	// Orphan CSS not imported by any non-test web file fails open to all/run.
	f.write(t, "web/src/screens/usage/orphan.css", ".orphan { display: none; }\n")
	orphanE2E := f.runSelect(t, []string{"M\tweb/src/screens/usage/orphan.css"}, false, false)
	if orphanE2E.Decision.Mode != "all" || orphanE2E.Decision.Reason != "web/src/screens/usage/orphan.css" {
		t.Fatalf("orphan CSS e2e = %+v; want all with orphan path", orphanE2E.Decision)
	}
	orphanUI := f.runSelect(t, []string{"M\tweb/src/screens/usage/orphan.css"}, true, false)
	if orphanUI.Decision.Mode != "run" || orphanUI.Decision.Reason != "web/src/screens/usage/orphan.css" {
		t.Fatalf("orphan CSS uicheck = %+v; want run with orphan path", orphanUI.Decision)
	}

	// Global style under web/src/styles/** returns all/run without building graph.
	globalE2E := f.runSelect(t, []string{"M\tweb/src/styles/tokens.css"}, false, false)
	if globalE2E.Decision.Mode != "all" || globalE2E.BuiltGraph {
		t.Fatalf("global CSS e2e = %+v (built=%v); want all without graph", globalE2E.Decision, globalE2E.BuiltGraph)
	}
	globalUI := f.runSelect(t, []string{"M\tweb/src/styles/tokens.css"}, true, false)
	if globalUI.Decision.Mode != "run" || globalUI.BuiltGraph {
		t.Fatalf("global CSS uicheck = %+v (built=%v); want run without graph", globalUI.Decision, globalUI.BuiltGraph)
	}
}

func removeOwnerKey(t *testing.T, raw, drop string) string {
	t.Helper()
	var owners map[string][]string
	if err := json.Unmarshal([]byte(raw), &owners); err != nil {
		t.Fatal(err)
	}
	delete(owners, drop)
	data, err := json.MarshalIndent(owners, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}
