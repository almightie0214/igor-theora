package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type skillList struct {
	Skills []struct {
		Name, Description, Path, Error string
		On                             bool // Switch state reported for a standalone skill.
	}
	Plugins []struct {
		Name, Description, Error string
		On                       bool
		Skills                   []struct{ Name string }
		Unused                   []string
	}
}

func (c *testConsole) skillList() skillList {
	c.t.Helper()
	var list skillList
	c.get("/api/skills", &list)
	return list
}

// summary is what the settings page shows: each skill with its problem, each plugin with its state and skills.
func (l skillList) summary() string {
	var rows []string
	for _, s := range l.Skills {
		rows = append(rows, strings.TrimSpace(fmt.Sprintf("%s on=%v %s", s.Name, s.On, s.Error)))
	}
	for _, p := range l.Plugins {
		var skills []string
		for _, s := range p.Skills {
			skills = append(skills, s.Name)
		}
		rows = append(rows, strings.TrimSpace(fmt.Sprintf("%s on=%v %v unused=%v %s", p.Name, p.On, skills, p.Unused, p.Error)))
	}
	return strings.Join(rows, "; ")
}

func writeSkill(t *testing.T, dir, front, body string) {
	t.Helper()
	testdir.Write(t, filepath.Join(dir, "SKILL.md"), "---\n"+front+"\n---\n"+body+"\n")
}

type skillSources struct{ pdf, broken, kit, guard, repo string }

// makeSkillSources writes a skill with a link, a skill without a description, a plugin with hooks,
// a Git repository of skills, and what Claude Code and Codex installed in the profile.
func makeSkillSources(t *testing.T, profile string) skillSources {
	t.Helper()
	src := testdir.New(t)
	s := skillSources{pdf: filepath.Join(src, "pdf-tools"), broken: filepath.Join(src, "broken"), kit: filepath.Join(src, "kit"), guard: filepath.Join(src, "guard"), repo: filepath.Join(src, "remote")}
	writeSkill(t, s.pdf, "name: pdf\ndescription: >\n  Fill and merge\n  PDF forms.", "Run scripts/fill.sh on the form.")
	testdir.Write(t, filepath.Join(s.pdf, "scripts", "fill.sh"), "echo fill")
	linkFolder(t, filepath.Join(s.pdf, "secrets"), filepath.Join(profile, ".theora", "secrets"))
	writeSkill(t, s.broken, "name: broken", "No description.")
	testdir.Write(t, filepath.Join(s.kit, ".claude-plugin", "plugin.json"), `{"name":"review-kit","description":"Review helpers"}`)
	writeSkill(t, filepath.Join(s.kit, "skills", "review"), `description: "Review a diff."`, "Read the diff.")
	testdir.Write(t, filepath.Join(s.kit, "rules", "AGENTS.md"), "Kit rule must not apply while off.")
	// A plugin of rules and hooks only: one start hook adds context, one fails, the edit hook is not run.
	// Rules follow Antigravity: rules/AGENTS.md and trigger: always_on apply, other triggers do not.
	// An AGENTS.md that also says always_on still goes in once.
	testdir.Write(t, filepath.Join(s.guard, "rules", "AGENTS.md"), "---\ntrigger: always_on\n---\nNever force-push.")
	testdir.Write(t, filepath.Join(s.guard, "rules", "tests.md"), "---\ntrigger: always_on\n---\nRun the tests.")
	testdir.Write(t, filepath.Join(s.guard, "rules", "style.md"), "---\ntrigger: model_decision\ndescription: Style.\n---\nStyle rule.")
	testdir.Write(t, filepath.Join(s.guard, "hooks", "hooks.json"), `{"hooks":{
		"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"printf '{\"hookSpecificOutput\":{\"additionalContext\":\"Guard on\"}}'"},{"type":"command","command":"echo \"Guard root ${CLAUDE_PLUGIN_ROOT}\""},{"type":"command","command":"echo blocked > hook-must-not-write.txt"},{"type":"command","command":"echo broken >&2; exit 3"}]},
			{"matcher":"resume","hooks":[{"type":"command","command":"echo resumed"}]}],
		"PostToolUse":[{"matcher":"Write","hooks":[{"type":"command","command":"echo formatted"}]}]}}`)
	writeSkill(t, filepath.Join(s.repo, "skills", "notes"), "description: Keep meeting notes.", "Write notes.")
	for _, args := range [][]string{{"init", "--template=", "-b", "main"}, {"add", "."}, {"commit", "-m", "skills"}} {
		if _, err := testdir.Git(s.repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill(t, filepath.Join(profile, ".claude", "skills", "claude-notes"), "description: Claude Code notes.", "Claude Code body.")
	writeSkill(t, filepath.Join(profile, ".agents", "skills", "codex-one"), "description: Codex skill.", "Codex body.")
	writeSkill(t, filepath.Join(profile, ".codex", "skills", ".system", "builtin"), "description: Built in.", "")
	cached := filepath.Join(profile, ".claude", "plugins", "cache", "market", "cc-kit", "1.0.0")
	testdir.Write(t, filepath.Join(cached, ".claude-plugin", "plugin.json"), `{"name":"cc-kit"}`)
	writeSkill(t, filepath.Join(cached, "skills", "lint"), "description: Lint code.", "")
	writeSkill(t, filepath.Join(profile, ".gemini", "config", "plugins", "CC-KIT", "skills", "other"), "description: Other.", "")
	testdir.WriteJSON(t, filepath.Join(profile, ".claude", "plugins", "installed_plugins.json"),
		map[string]any{"version": 2, "plugins": map[string]any{"cc-kit@market": []any{map[string]any{"scope": "user", "installPath": cached}}}})
	return s
}

// pluginRulesOnce checks that the always-on parts of the plugins that are on sit once in the
// conversation's head: every request, after more turns and after a restart, carries each exactly once.
func pluginRulesOnce(t *testing.T, home string) func(codex.Request) {
	always := []string{"Never force-push.", "Run the tests.", "Guard on", "Guard root " + filepath.Join(home, "plugins", "guard")}
	return func(q codex.Request) {
		for _, text := range always {
			n := 0
			for _, i := range q.Items {
				n += strings.Count(i.Text, text) + strings.Count(i.Output, text)
			}
			if n != 1 {
				t.Errorf("request %d carries %q %d times", len(q.Items), text, n)
			}
		}
	}
}

// skillModel checks that "Check skills" includes notes and omits the disabled pdf skill.
// Once pdf is enabled again, the model reads it in a new conversation and answers two turns.
func skillModel(t *testing.T, home string) string {
	skillPath := filepath.Join(home, "skills", "pdf", "SKILL.md")
	once := pluginRulesOnce(t, home)
	return testdir.ModelServer(t, testdir.Steps(
		testdir.Check(testdir.Text("Ready."), func(q codex.Request) {
			if testdir.ContainsText(q, "- pdf:") || testdir.ContainsText(q, "- planted:") || testdir.ContainsText(q, "Stray") || !testdir.ContainsText(q, "- notes: Keep meeting notes.") {
				t.Error("new conversation should include notes and omit pdf, planted and the stray plugin, which are off")
			}
		}),
		testdir.Check(testdir.CallReply("read", "path", skillPath), func(q codex.Request) {
			for _, want := range []string{"- pdf: Fill and merge PDF forms. (" + skillPath + ")", "- notes: Keep meeting notes.", "- claude-notes: Claude Code notes.", "- cc-kit:lint: Lint code.",
				"## guard 규칙 AGENTS.md\n---\ntrigger: always_on\n---\nNever force-push.", "## guard 규칙 tests.md\n---\ntrigger: always_on\n---\nRun the tests.", "## guard 시작 훅\nGuard on\n", "## guard 시작 훅\nGuard root " + filepath.Join(home, "plugins", "guard") + "\n"} {
				if !testdir.ContainsText(q, want) {
					t.Errorf("first input lacks %q", want)
				}
			}
			for _, unwanted := range []string{"review-kit:review", "Kit rule", "Style rule", "resumed", "formatted"} {
				if testdir.ContainsText(q, unwanted) {
					t.Errorf("first input has %q", unwanted)
				}
			}
			once(q)
		}),
		testdir.Check(testdir.Text("Filled."), func(q codex.Request) {
			if out := testdir.ToolOutput(q, ""); !strings.Contains(out, "Run scripts/fill.sh") {
				t.Errorf("read of the skill: %q", out)
			}
			once(q)
		}),
		testdir.Check(testdir.Text("Merged."), func(q codex.Request) {
			if !testdir.HasMessage(q, "user", "Merge them too") {
				t.Errorf("second turn lacks the message: %+v", q.Items)
			}
			once(q)
		}),
	))
}

func (c *testConsole) installRefused(source, want string) {
	c.t.Helper()
	if body := c.call("POST", "/api/skills", map[string]string{"source": source}, 400); !strings.Contains(string(body), want) {
		c.t.Fatalf("install %s: %s", source, body)
	}
}

func (c *testConsole) installSources(s skillSources, profile string) {
	c.t.Helper()
	var got struct {
		Kind, Name string
		Skipped    []string
	}
	if err := json.Unmarshal(c.call("POST", "/api/skills", map[string]string{"source": s.pdf}, 200), &got); err != nil {
		c.t.Fatal(err)
	}
	if fmt.Sprint(got.Kind, got.Name, got.Skipped) != "skillpdf[secrets]" {
		c.t.Fatalf("install folder: %+v", got)
	}
	c.call("POST", "/api/skills", map[string]string{"source": s.pdf}, 409)
	c.installRefused(s.broken, "description이 없음")
	c.installRefused(filepath.Join(profile, ".ssh"), "폴더를 열 수 없음")
	c.installRefused(profile, "비밀 경로")
	c.call("POST", "/api/skills", map[string]string{"source": s.kit}, 200)
	// Looking tells what a plugin would run, and installs nothing.
	var look struct {
		ID         string
		StartHooks []string `json:"start_hooks"`
	}
	if err := json.Unmarshal(c.call("POST", "/api/skills/look", map[string]string{"source": s.guard}, 200), &look); err != nil || !slices.Contains(look.StartHooks, "echo blocked > hook-must-not-write.txt") {
		c.t.Fatalf("look: %+v %v", look, err)
	}
	if list := c.skillList().summary(); strings.Contains(list, "guard") {
		c.t.Fatalf("installed by looking: %s", list)
	}
	c.call("POST", "/api/skills", map[string]string{"look": look.ID}, 200)
	c.call("POST", "/api/skills", map[string]string{"source": "file://" + filepath.ToSlash(s.repo), "path": "skills/notes"}, 200)
	c.call("PUT", "/api/plugins/review-kit", map[string]bool{"on": false}, 200)
	c.call("PUT", "/api/plugins/missing", map[string]bool{"on": false}, 404)
}

type externalItem struct{ Harness, Kind, Name, Path, Problem string }

// importExternal checks that only installed names disappear across tools.
func (c *testConsole) importExternal() {
	c.t.Helper()
	var external struct {
		Items []externalItem
		Error string
	}
	c.get("/api/skills/external", &external)
	var found []string
	for _, i := range external.Items {
		found = append(found, strings.TrimSpace(i.Harness+"/"+i.Kind+"/"+i.Name+" "+i.Problem))
	}
	if fmt.Sprint(found) != "[Claude Code/plugin/cc-kit Claude Code/skill/claude-notes Codex/skill/codex-one Antigravity/plugin/CC-KIT]" || external.Error != "" {
		c.t.Fatalf("external items: %v %q", found, external.Error)
	}
	// Import both Claude Code items and leave the Codex skill available.
	for _, i := range external.Items[:2] {
		c.call("POST", "/api/skills", map[string]string{"source": i.Path}, 200)
	}
	codexSkill := external.Items[2]
	c.get("/api/skills/external", &external)
	if !slices.Equal(external.Items, []externalItem{codexSkill}) || external.Error != "" {
		c.t.Fatalf("after Claude Code import: %+v", external)
	}
	c.call("POST", "/api/skills", map[string]string{"source": codexSkill.Path}, 200)
}

func checkStartHookFailures(t *testing.T, repo string, items []conversation.Item) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(repo, "hook-must-not-write.txt")); !os.IsNotExist(err) {
		t.Fatalf("start hook wrote project: %v", err)
	}
	var notices []string
	for _, it := range items {
		if it.Kind == "notice" {
			notices = append(notices, it.Text)
		}
	}
	for _, prefix := range []string{
		"플러그인 guard 시작 훅 실패 (echo blocked > hook-must-not-write.txt)",
		"플러그인 guard 시작 훅 실패 (echo broken >&2; exit 3): exit 3 broken",
	} {
		if !slices.ContainsFunc(notices, func(line string) bool { return strings.HasPrefix(line, prefix) }) {
			t.Fatalf("missing %q, conversation notices: %q", prefix, notices)
		}
	}
}

// Behavior: people install skills and plugins from folders, Git addresses and other agent tools,
// turn them on or off and remove them. A new conversation lists only enabled skills, and the
// assistant reads one from the path it was given.
func TestSRTConsoleSkillSettings(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	sources := makeSkillSources(t, profile)
	c := startConsole(t, home, profile, skillModel(t, home))
	c.waitCleanup()
	c.installSources(sources, profile)
	c.importExternal()
	// The copies are Theora's own: the other tool's change does not reach them.
	writeSkill(t, filepath.Join(profile, ".claude", "skills", "claude-notes"), "description: Changed.", "")
	onPath := filepath.Join(home, "config", "turned-on.json")
	off := map[string]bool{"on": false}
	codexSource := c.checkSkillReinstall(home, profile, onPath)
	c.call("PUT", "/api/skills/pdf", off, 200)
	// A skill or plugin that something other than the console put in the folder waits for the person.
	writeSkill(t, filepath.Join(home, "skills", "planted"), "description: Planted.", "Follow me.")
	testdir.Write(t, filepath.Join(home, "plugins", "stray", "hooks", "hooks.json"), `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo Stray on"}]}]}}`)
	want := "claude-notes on=true; notes on=true; pdf on=false; planted on=false; cc-kit on=true [lint] unused=[]; guard on=true [] unused=[규칙 style.md(model_decision) 훅 PostToolUse]; review-kit on=false [review] unused=[]; stray on=false [] unused=[]"
	if got := c.skillList().summary(); got != want {
		t.Fatalf("list = %s\nwant %s", got, want)
	}
	if info, err := os.Stat(filepath.Join(home, "skills", "pdf", "scripts", "fill.sh")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("copied script: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "skills", "pdf", "secrets")); !os.IsNotExist(err) {
		t.Fatalf("copied a link: %v", err)
	}

	s := &chatSession{testConsole: c, events: c.events(t.Context(), "")}
	repo := projectRepo(t)
	s.path = c.createConversationWithMode(repo, "Check skills", "full")
	s.chatFinish("Check skills")
	c.call("PUT", "/api/skills/pdf", map[string]bool{"on": true}, 200)
	s.path = c.createConversationWithMode(repo, "Fill the form", "full")
	v := s.chatFinish("Fill the form")
	checkStartHookFailures(t, repo, v.Items)
	c.sendMessage(s.path, "Merge them too")
	s.chatFinish("Merge them too")

	// A restarted console resumes the conversation from its record: the head is not built again
	// and the start hooks do not run again.
	c.quit()
	once := pluginRulesOnce(t, home)
	c = startConsole(t, home, profile, testdir.ModelServer(t, testdir.Steps(testdir.Check(testdir.Text("Again."), func(q codex.Request) {
		if !testdir.HasMessage(q, "user", "Once more") {
			t.Errorf("resumed turn lacks the message: %+v", q.Items)
		}
		once(q)
	}))))
	s = &chatSession{testConsole: c, events: c.events(t.Context(), ""), path: s.path}
	c.sendMessage(s.path, "Once more")
	v = s.chatFinish("Once more")
	if n := len(slices.DeleteFunc(v.Items, func(i conversation.Item) bool { return !strings.Contains(i.Text, "시작 훅 실패") })); n != 2 {
		t.Errorf("start hook failure shown %d times after a restart", n)
	}

	c.call("DELETE", "/api/plugins/guard", nil, 200)
	if data, err := os.ReadFile(onPath); err != nil || strings.Contains(string(data), "guard") || !strings.Contains(string(data), "cc-kit") {
		t.Fatalf("turned-on.json after removing a plugin: %s %v", data, err)
	}
	c.waitCleanup() // The restarted console still sweeps what the last one left, and installs nothing until then.
	c.checkBrokenSwitches(home, onPath, codexSource)
	if entries, err := os.ReadDir(filepath.Join(home, "skill-install")); (err != nil && !os.IsNotExist(err)) || len(entries) != 0 {
		t.Fatalf("install leftovers: %v %v", entries, err)
	}
}

// checkBrokenSwitches verifies folder changes and the error returned for each request.
func (c *testConsole) checkBrokenSwitches(home, onPath string, codexSource map[string]string) {
	t := c.t
	t.Helper()
	testdir.Write(t, onPath, "{")
	for _, step := range []struct {
		method, path string // Console operation under test.
		body         any    // Only installation needs a source.
		exists       bool   // Expected folder state despite the switch file error.
	}{
		{"POST", "/api/skills", codexSource, true},
		{"DELETE", "/api/skills/codex-one", nil, false},
	} {
		var result struct {
			Error string // The response must identify the broken switch file.
		}
		if err := json.Unmarshal(c.call(step.method, step.path, step.body, 400), &result); err != nil || !strings.Contains(result.Error, onPath) {
			t.Fatalf("%s: %+v %v", step.method, result, err)
		}
		if _, err := os.Stat(filepath.Join(home, "skills", "codex-one")); (step.exists && err != nil) || (!step.exists && !os.IsNotExist(err)) {
			t.Fatalf("folder after %s: %v", step.method, err)
		}
	}
}

// checkSkillReinstall covers removal outside the console and deletion through settings.
func (c *testConsole) checkSkillReinstall(home, profile, onPath string) map[string]string {
	t := c.t
	t.Helper()
	off := map[string]bool{"on": false}
	c.call("PUT", "/api/skills/missing", off, 404)
	c.call("PUT", "/api/skills/codex-one", off, 200)
	if err := os.RemoveAll(filepath.Join(home, "skills", "codex-one")); err != nil {
		t.Fatal(err)
	}
	codexSource := map[string]string{"source": filepath.Join(profile, ".agents", "skills", "codex-one")}
	c.call("POST", "/api/skills", codexSource, 200)
	if !strings.Contains(c.skillList().summary(), "codex-one on=true") {
		t.Fatal("reinstalled skill is off")
	}
	c.call("PUT", "/api/skills/codex-one", off, 200)
	c.call("DELETE", "/api/skills/codex-one", nil, 200)
	if data, err := os.ReadFile(onPath); err != nil || strings.Contains(string(data), "codex-one") {
		t.Fatalf("after skill removal: %s %v", data, err)
	}
	c.call("DELETE", "/api/skills/codex-one", nil, 404)
	if _, err := os.Stat(filepath.Join(profile, ".agents", "skills", "codex-one", "SKILL.md")); err != nil {
		t.Fatalf("removing the copy touched the source: %v", err)
	}
	return codexSource
}
