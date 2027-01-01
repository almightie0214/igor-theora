package permission_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

type example struct{ mode, action, target, want string }

// Decision table: classify requests in the selected project.
func TestPermissionDecisions(t *testing.T) {
	t.Parallel()
	home, profile := testdir.Home(t)
	project := testdir.New(t)
	rules, err := permission.Load(home, profile)
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(project, "docs")
	protected := filepath.Join(work, "private.txt")
	testdir.Write(t, protected, "fixture")
	for _, r := range []permission.Rule{
		{Action: "read", Target: protected, Effect: "deny", Project: project},
		{Action: "write", Target: protected, Effect: "deny", Project: project},
		{Action: "theora", Target: "task_stop", Effect: "allow"},
		{Action: "web", Target: "docs.test", Effect: "allow"},
		{Action: "mcp", Target: "github/delete_repo", Effect: "deny"},
		{Action: "web", Target: "ask.docs.test", Effect: "ask"},
		{Action: "web", Target: "github.com", Effect: "ask"},
		{Action: "write", Target: filepath.Join(home, "plugins", "kept", "**"), Effect: "deny"},
	} {
		if err := rules.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := rules.Add(permission.Rule{Action: "read", Target: filepath.Join(home, "archive", "**"), Effect: "allow"}); err == nil {
		t.Error("a rule loosened one that always applies")
	}
	cases := []example{
		{"default", "write", "draft.txt", "ask"},
		{"default", "read", protected, "deny"},
		{"auto", "write", filepath.Dir(project), "judge"},
		{"full", "write", filepath.Dir(project), "judge"},
		{"full", "write", "draft.txt", "allow"},
		{"full", "write", protected, "deny"},
		{"auto", "read", filepath.Join(profile, ".theora", "secrets", "sample.json"), "deny"},
		{"auto", "write", filepath.Join(home, "config", "console-token"), "deny"},
		{"auto", "write", filepath.Join(home, "data", "sandbox-folders.json"), "deny"},
		{"full", "write", filepath.Join(home, "bin", "theora.exe"), "deny"},
		{"full", "write", filepath.Join(home, "voice", "bin", "whisper-server.exe"), "deny"},
		{"full", "write", filepath.Join(home, "projects", "book", "internal.git", "config"), "deny"},
		{"auto", "write", filepath.Join(home, "projects", "book", "memory.md"), "judge"},
		{"full", "write", filepath.Join(home, "config", "new.json"), "deny"},
		{"full", "write", filepath.Join(home, "memory", "user.md"), "judge"},
		{"full", "write", filepath.Join(home, "skills", "notes", "SKILL.md"), "ask"},
		{"auto", "write", filepath.Join(home, "plugins", "kit", "hooks", "hooks.json"), "ask"},
		{"full", "write", filepath.Join(home, "plugins", "kept", "plugin.json"), "deny"},
		{"full", "write", ".git/config", "ask"},
		{"auto", "write", ".git/hooks/example", "ask"},
		{"default", "theora", "task_stop", "allow"},
		{"default", "theora", "task_run", "ask"},
		{"full", "theora", "task_add", "ask"},
		{"full", "theora", "schedule_add", "ask"},
		{"default", "web", "docs.test", "allow"},
		{"default", "web", "ask.docs.test", "ask"},
		{"default", "web", "github.com", "ask"},
		{"default", "web", "pypi.org", "allow"},
		{"full", "web", "other.test", "ask"},
		{"default", "mcp", "github/search", "ask"},
		{"full", "mcp", "github/search", "judge"},
		{"full", "mcp", "github/delete_repo", "deny"},
	}
	link := filepath.Join(project, "alias")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, work).CombinedOutput(); err != nil {
			t.Fatalf("junction: %v %s", err, out)
		}
		cases = append(cases, example{"auto", "read", `\\example\share\note.txt`, "ask"},
			example{"auto", "read", `\\.\NUL`, "deny"},
			example{"auto", "read", "note.txt:alt", "deny"},
			example{"auto", "read", "C:note.txt", "deny"})
	} else {
		if err := os.Symlink(work, link); err != nil {
			t.Fatal(err)
		}
		for _, target := range []string{"absent", "cycle"} {
			name := filepath.Join(project, target+"-link")
			dest := filepath.Join(project, target)
			want := "allow"
			if target == "cycle" {
				want = "ask"
				dest = name
			}
			if err := os.Symlink(dest, name); err != nil {
				t.Fatal(err)
			}
			cases = append(cases, example{"auto", "read", name, want})
		}

	}
	cases = append(cases, example{"auto", "read", filepath.Join(link, "private.txt"), "deny"})
	checkLinkedDecisions(t, rules, project)
	for _, c := range cases {
		t.Run(c.mode+" "+c.action+" "+c.target, func(t *testing.T) {
			d := rules.Decide(permission.At(project), c.mode, c.action, c.target)
			if d.Effect != c.want {
				t.Errorf("decision = %s, want %s", d.Effect, c.want)
			}
		})
	}
}

// checkLinkedDecisions asks from a linked checkout, whose files the rules know by their places in the project.
func checkLinkedDecisions(t *testing.T, rules *permission.Rules, project string) {
	t.Helper()
	linked := testdir.New(t)
	for _, c := range []example{
		{"full", "write", filepath.Join(linked, "docs", "private.txt"), "deny"},
		{"full", "write", filepath.Join(linked, "docs", "draft.txt"), "allow"},
		{"full", "write", filepath.Join(project, "docs", "draft.txt"), "judge"},
	} {
		if d := rules.Decide(permission.Place{Project: project, Folder: linked}, c.mode, c.action, c.target); d.Effect != c.want {
			t.Errorf("%s %s = %s, want %s", c.action, c.target, d.Effect, c.want)
		}
	}
}
