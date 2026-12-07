package permission_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestDecisions(t *testing.T) {
	home, project := testdir.Home(t), testdir.New(t)
	r, err := permission.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "config", "permissions.json")); err != nil {
		t.Fatal(err)
	}
	for _, rule := range []permission.Rule{
		{Action: "shell", Target: "git status", Effect: "allow"},
		{Action: "shell", Target: "del", Effect: "deny"},
		{Action: "read", Target: "src/**/private*.txt", Effect: "deny", Project: project},
		{Action: "write", Target: "docs/*.md", Effect: "allow", Project: project},
	} {
		if err := r.Add(rule); err != nil {
			t.Fatal(err)
		}
	}
	denyQuoted, denyUpper, denyMixedPath := "allow", "ask", "allow"
	if runtime.GOOS == "windows" {
		denyQuoted, denyUpper, denyMixedPath = "deny", "deny", "deny"
	}
	for _, tc := range []struct {
		mode, action, target, want string
		locked                     bool
	}{
		{"auto", "shell", "git status || git push main", "ask", false},
		{"auto", "shell", "git pushx", "allow", false},
		{"auto", "shell", "echo 'one | del x' && git status", denyQuoted, false},
		{"auto", "shell", "echo \"one | del x\" && git status", "allow", false},
		{"auto", "shell", "echo \"a; del b\"; cmd &  del x", "deny", false},
		{"default", "shell", "git status | echo hi", "ask", false},
		{"default", "shell", "git status && git status -s", "allow", false},
		{"auto", "shell", "git push\r\nDEL x", denyUpper, false},
		{"default", "read", "README.md", "allow", false},
		{"edit", "read", `SRC\sub\pRivaTe0.txt`, denyMixedPath, false},
		{"edit", "read", "src/private1.txt", "deny", false},
		{"default", "write", "docs/one.md", "allow", false},
		{"default", "write", "docs/sub/one.md", "ask", false},
		{"default", "write", filepath.Join(home, "memory", "user.md"), "allow", false},
		{"default", "write", filepath.Join(home, "projects", "p", "memory.md"), "allow", false},
		{"edit", "write", "sub/../x", "allow", false},
		{"edit", "write", "../elsewhere/x", "ask", false},
		{"auto", "write", "../elsewhere/x", "allow", false},
		{"auto", "read", filepath.Join(home, "config", "console-token"), "deny", true},
		{"auto", "write", filepath.Join(home, "config", "console-token"), "deny", true},
		{"auto", "read", "~/.ssh/id_ed25519", "deny", true},
		{"auto", "write", "~/.netrc", "deny", true},
		{"auto", "read", "~/.theora/secrets/claude-auth-2.json", "deny", true},
		{"auto", "theora", "task_add", "ask", true},
		{"default", "theora", "todo", "allow", false},
		{"auto", "mcp", "github/read", "ask", false},
		{"default", "web", "web_search", "allow", false},
		{"auto", "web", "example.org", "ask", false},
	} {
		t.Run(tc.mode+"_"+tc.target, func(t *testing.T) {
			d := r.Decide(project, tc.mode, tc.action, tc.target)
			if d.Effect != tc.want || (d.Rule != nil && d.Rule.Locked) != tc.locked {
				t.Fatalf("%+v", d)
			}
		})
	}
}

func TestRuleEditsNeedSave(t *testing.T) {
	home, project := testdir.Home(t), testdir.New(t)
	r, err := permission.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Add(permission.Rule{Action: "shell", Target: "git status", Effect: "allow"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(0, r.List()[0]); err == nil {
		t.Fatal("removed locked rule")
	}
	if err := r.Add(permission.Rule{Action: "theora", Target: "task_add", Effect: "allow"}); err == nil {
		t.Fatal("overrode locked rule")
	}
	if err := r.Add(permission.Rule{Action: "read", Target: "~/.ssh/id*", Effect: "allow"}); err == nil {
		t.Fatal("overrode protected directory")
	}
	check := func(want string) {
		t.Helper()
		loaded, err := permission.Load(home)
		if err != nil {
			t.Fatal(err)
		}
		if got := loaded.Decide(project, "default", "shell", "git status").Effect; got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	check("ask")
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	check("allow")
	index := slices.IndexFunc(r.List(), func(rule permission.Rule) bool { return rule.Action == "shell" && rule.Target == "git status" })
	if err := r.Delete(index, r.List()[index]); err != nil {
		t.Fatal(err)
	}
	check("allow")
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	check("ask")
}

func TestLinkedPathUsesPhysicalDirectory(t *testing.T) {
	home, project := testdir.Home(t), testdir.New(t)
	profile := os.Getenv("USERPROFILE")
	for _, name := range []string{".ssh", "public"} {
		if err := os.Mkdir(filepath.Join(profile, name), 0700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(profile, name)
		if runtime.GOOS == "windows" {
			cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", "mklink", "/j", name, target)
			cmd.Dir = project
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("junction: %v, %s", err, out)
			}
		} else if err := os.Symlink(target, filepath.Join(project, name)); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := permission.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ mode, target, want string }{
		{"auto", ".ssh/new-key", "deny"},
		{"edit", "public/new-file", "ask"},
	} {
		if d := rules.Decide(project, tc.mode, "write", tc.target); d.Effect != tc.want {
			t.Errorf("write %s: %+v", tc.target, d)
		}
	}
}

// Only an ask that comes from a line the rules cannot judge is unjudged; a rule that asks stays a question.
func TestUnjudgedAndSandboxPaths(t *testing.T) {
	home, project := testdir.Home(t), testdir.New(t)
	r, err := permission.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]permission.Decision{
		"bash -c ls":                    {Effect: "ask", Unjudged: true},
		"git push origin":               {Effect: "ask"},
		"bash -c ls && git push origin": {Effect: "ask"},
		"git status":                    {Effect: "allow"},
	} {
		if d := r.DecideShell(project, "auto", line, ""); d.Effect != want.Effect || d.Unjudged != want.Unjudged {
			t.Errorf("%s: %+v", line, d)
		}
	}
	profile, err := os.UserHomeDir() // testdir isolates the profile
	if err != nil {
		t.Fatal(err)
	}
	git, secrets := filepath.Join(project, ".git"), filepath.Join(profile, ".theora", "secrets")
	for _, dir := range []string{filepath.Join(git, "hooks"), filepath.Join(git, "objects"), filepath.Join(home, "projects"), secrets} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"config", "HEAD"} {
		if err := os.WriteFile(filepath.Join(git, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read, write, err := r.SandboxPaths(project)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(read, secrets) || !slices.Contains(read, filepath.Join(home, "projects")) || !slices.Equal(write, []string{filepath.Join(git, "config"), filepath.Join(git, "hooks")}) {
		t.Fatal(read, write)
	}
}
