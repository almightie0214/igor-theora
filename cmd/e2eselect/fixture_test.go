package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/gitops"
)

type testFixture struct {
	root string
	repo *gitops.Repo
}

func newTestFixture(t *testing.T, files map[string]string) *testFixture {
	t.Helper()
	root := t.TempDir()
	writeFiles(t, root, files)
	ctx := context.Background()
	repo, _, _ := gitops.InspectProject(ctx, root)
	if repo == nil {
		t.Fatal("gitops.InspectProject returned nil repo")
	}
	mustGit(t, repo, root, "init", "-b", "main")
	mustGit(t, repo, root, "add", "-A")
	mustGit(t, repo, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@local", "commit", "-qm", "base")
	opened, err := gitops.Open(ctx, root, "main")
	if err != nil {
		t.Fatalf("gitops.Open: %v", err)
	}
	return &testFixture{root: root, repo: opened}
}

func (f *testFixture) write(t *testing.T, rel, content string) {
	t.Helper()
	writeFiles(t, f.root, map[string]string{rel: content})
}

func (f *testFixture) remove(t *testing.T, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.root, filepath.FromSlash(rel))); err != nil {
		t.Fatalf("remove %s: %v", rel, err)
	}
}

func (f *testFixture) runSelect(t *testing.T, lines []string, uicheck, all bool) selectResult {
	t.Helper()
	opts := selectOptions{Root: f.root, UICheck: uicheck, All: all}
	if !all {
		opts.ChangedFile = writeChangedList(t, lines)
	}
	res, err := selectChanges(context.Background(), opts)
	if err != nil {
		t.Fatalf("selectChanges(uicheck=%v, all=%v, lines=%v): %v", uicheck, all, lines, err)
	}
	return res
}

func writeChangedList(t *testing.T, lines []string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "changed.txt")
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func mustGit(t *testing.T, repo *gitops.Repo, dir string, args ...string) string {
	t.Helper()
	out, err := repo.Local(context.Background(), dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}

func assertDecision(t *testing.T, got decision, wantMode string, wantSpecs []string) {
	t.Helper()
	if got.Mode != wantMode {
		t.Fatalf("decision = %+v; want mode %q (specs=%v)", got, wantMode, wantSpecs)
	}
	if !reflect.DeepEqual(got.Specs, wantSpecs) {
		t.Fatalf("decision.Specs = %v; want %v (full=%+v)", got.Specs, wantSpecs, got)
	}
}

func baseConsoleFiles() map[string]string {
	owners := map[string][]string{
		"boot.spec.ts":      {"boot"},
		"usage.spec.ts":     {"usage"},
		"compare.spec.ts":   {"compare"},
		"board.spec.ts":     {"board"},
		"graph.spec.ts":     {"graph"},
		"inbox.spec.ts":     {"inbox"},
		"projects.spec.ts":  {"projects"},
		"workspace.spec.ts": {"workspace"},
		"settings.spec.ts":  {"settings"},
		"accounts.spec.ts":  {"accounts"},
		"assistant.spec.ts": {"assistant"},
		"theme.spec.ts":     {"theme"},
		"decisions.spec.ts": {"decisions"},
		"log.spec.ts":       {"log"},
	}
	ownersBytes, _ := json.MarshalIndent(owners, "", "  ")
	files := map[string]string{
		"go.mod": "module example.org/app\n\ngo 1.26\n",
		"theora.gate.json": `{
  "sources": {
    "roots": ["."],
    "exclude": ["docs/**", "web/node_modules/**"]
  },
  "commands": [["go", "build", "./..."]]
}
`,
		"web/tsconfig.json":                             `{"compilerOptions":{"target":"ES2022","module":"ESNext","moduleResolution":"bundler","jsx":"react-jsx"}}`,
		"web/e2e/owners.json":                           string(ownersBytes) + "\n",
		"web/e2e/global-setup.ts":                       "export default function setup() { return 1; }\n",
		"web/e2e/chromium.ts":                           "export function launch() { return 'chromium'; }\n",
		"web/e2e/test.ts":                               "export function e2eHelper() { return 'ok'; }\n",
		"web/src/styles/tokens.css":                     ":root { --bg: #fff; }\n",
		"web/src/main.tsx":                              "import { App } from './app/App';\nexport function boot() { return App(); }\n",
		"web/src/app/App.tsx":                           "export const appRoutes = Object.values(import.meta.glob('../screens/*/route.tsx', { eager: true, import: 'default' }));\nexport function App() { return appRoutes.length; }\n",
		"web/src/data/a.ts":                             "export function readUsageMetric() { return 'usage-v1'; }\n",
		"web/src/data/b.ts":                             "export function readCompareMetric() { return 'compare-v1'; }\n",
		"web/src/data/index.ts":                         "export { readUsageMetric } from './a';\nexport { readCompareMetric } from './b';\n",
		"web/src/data/api.ts":                           "export function postApi(path: string) { const keep = path.startsWith('/settings/'); return keep ? path : path; }\n",
		"web/src/screens/usage/sub.css":                 ".usage-sub { color: red; }\n",
		"web/src/screens/usage/usage.css":               "@import './sub.css';\n.usage { color: blue; }\n",
		"web/src/screens/usage/UsageScreen.tsx":         "import './usage.css';\nimport { readUsageMetric } from '../../data';\nexport function UsageScreen() { const k = 'usage.title'; return readUsageMetric() + k + '/api/usage'; }\n",
		"web/src/screens/usage/route.tsx":               "import { UsageScreen } from './UsageScreen';\nexport default { name: 'usage', Screen: UsageScreen };\n",
		"web/src/screens/compare/CompareScreen.tsx":     "import { readCompareMetric } from '../../data';\nexport function CompareScreen() { const id = 'r1'; return readCompareMetric() + '/api/compare/report/' + id; }\n",
		"web/src/screens/compare/route.tsx":             "import { CompareScreen } from './CompareScreen';\nexport default { name: 'compare', Screen: CompareScreen };\n",
		"web/src/screens/board/BoardScreen.tsx":         "import { TaskDetail } from '../detail/TaskDetail';\nexport function BoardScreen() { return TaskDetail() + '/tasks'; }\n",
		"web/src/screens/board/route.tsx":               "import { BoardScreen } from './BoardScreen';\nexport default { name: 'board', Screen: BoardScreen };\n",
		"web/src/screens/graph/GraphScreen.tsx":         "export function GraphScreen() { return 'graph'; }\n",
		"web/src/screens/graph/route.tsx":               "import { GraphScreen } from './GraphScreen';\nexport default { name: 'graph', Screen: GraphScreen };\n",
		"web/src/screens/inbox/InboxScreen.tsx":         "export function InboxScreen() { return '/inbox'; }\n",
		"web/src/screens/inbox/route.tsx":               "import { InboxScreen } from './InboxScreen';\nexport default { name: 'inbox', Screen: InboxScreen };\n",
		"web/src/screens/projects/ProjectsScreen.tsx":   "export function ProjectsScreen(endpoint: string) { return <a href={`/settings/${endpoint}`}>{'/project/' + endpoint}</a>; }\n",
		"web/src/screens/projects/route.tsx":            "import { ProjectsScreen } from './ProjectsScreen';\nexport default { name: 'projects', Screen: ProjectsScreen };\n",
		"web/src/screens/workspace/WorkspaceScreen.tsx": "export function WorkspaceScreen(id: string) { return `/api/design/${id}`; }\n",
		"web/src/screens/workspace/route.tsx":           "import { WorkspaceScreen } from './WorkspaceScreen';\nexport default { name: 'workspace', Screen: WorkspaceScreen };\n",
		"web/src/screens/settings/contract.ts":          "const modules = import.meta.glob('../*/settings.tsx', { eager: true, import: 'default' });\nexport function externalSections() { return Object.values(modules); }\n",
		"web/src/screens/settings/SettingsScreen.tsx":   "import { externalSections } from './contract';\nexport function SettingsScreen(id: string) { const nav = () => navigate(`/settings/${id}`); return externalSections().length + (nav ? 1 : 0); }\nfunction navigate(p: string) { return p; }\n",
		"web/src/screens/settings/route.tsx":            "import { SettingsScreen } from './SettingsScreen';\nexport default { name: 'settings', Screen: SettingsScreen };\n",
		"web/src/screens/accounts/settings.tsx":         "export default { id: 'accounts', label: 'accounts-v1' };\n",
		"web/src/screens/assistant/settings.tsx":        "export function mcpOp(op: string) { return `/mcp/${op}`; }\nexport default { id: 'assistant', op: mcpOp };\n",
		"web/src/screens/theme/settings.tsx":            "export default { id: 'theme', label: 'theme-v1' };\n",
		"web/src/screens/detail/tabs.ts":                "const modules = import.meta.glob('../*/detailTab.tsx', { eager: true, import: 'default' });\nexport function externalDetailTabs() { return Object.values(modules); }\n",
		"web/src/screens/detail/TaskDetail.tsx":         "import { externalDetailTabs } from './tabs';\nexport function TaskDetail() { const suffix = '/priority'; return externalDetailTabs().length + ('/execution' + suffix); }\n",
		"web/src/screens/decisions/route.tsx":           "export default { name: 'decisions', label: 'decisions-v1' };\n",
		"web/src/screens/decisions/detailTab.tsx":       "export default { id: 'decision', label: 'decision-tab-v1' };\n",
		"web/src/screens/log/detailTab.tsx":             "export function readLog(g: string, t: string) { return `/api/log/${g}/${t}`; }\nexport default { id: 'log', readLog };\n",
		"core/lang/en/api.json":                         "{\n  \"usage.title\": \"Usage v1\",\n  \"other.title\": \"Other v1\"\n}\n",
		"contracts.go":                                  "package app\n\nimport \"embed\"\n\n//go:embed roles\nvar Contracts embed.FS\n",
		"roles/implementer/AGENTS.md":                   "implementer rules v1\n",
		"core/policy/p.go":                              "package policy\n\nfunc Unrelated() int { return 1 }\n",
		"core/config/roles.go":                          "package config\n\nimport root \"example.org/app\"\n\nfunc RoleContracts() int { _, _ = root.Contracts.ReadDir(\"roles\"); return 1 }\n",
	}
	for spec := range owners {
		files["web/e2e/"+spec] = "export const spec = '" + spec + "';\n"
	}
	files["web/e2e/boot.spec.ts"] = "import { e2eHelper } from './test';\nexport const checks = [e2eHelper(), '/status', '/status/goal'];\n"
	return files
}
