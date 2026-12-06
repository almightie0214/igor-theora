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
	for _, tc := range []struct {
		mode, action, target, want string
		locked                     bool
	}{
		{"auto", "shell", "git status || git push main", "ask", false},
		{"auto", "shell", "git pushx", "allow", false},
		{"auto", "shell", "echo 'one | del x' && git status", "deny", false},
		{"auto", "shell", "echo \"one | del x\" && git status", "allow", false},
		{"auto", "shell", "echo \"a; del b\"; cmd &  del x", "deny", false},
		{"default", "shell", "git status | echo hi", "ask", false},
		{"default", "shell", "git status && git status -s", "allow", false},
		{"auto", "shell", "git push\r\nDEL x", "deny", false},
		{"default", "read", "README.md", "allow", false},
		{"edit", "read", `SRC\sub\pRivaTe0.txt`, "deny", false},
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

// Shapes that the cmd.exe parser or the Windows path namespace read differently
// from a plain split must not be allowed by an unrelated rule.
func TestUnjudgeableShapesAsk(t *testing.T) {
	home, project := testdir.Home(t), testdir.New(t)
	r, err := permission.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []permission.Rule{
		{Action: "shell", Target: "git status", Effect: "allow"},
		{Action: "shell", Target: "del", Effect: "deny"},
		{Action: "web", Target: "evil.com", Effect: "deny"},
		{Action: "web", Target: "example.com", Effect: "allow"},
	} {
		if err := r.Add(rule); err != nil {
			t.Fatal(err)
		}
	}
	// Administrative shares name the profile through the local SMB server.
	profile := os.Getenv("USERPROFILE")
	unc := func(prefix, name string) string { return prefix + profile[:1] + "$" + profile[2:] + `\` + name }
	for _, tc := range []struct{ mode, action, target, want string }{
		// A caret outside quotes makes the next quote literal.
		{"auto", "shell", `git status ^" & del x`, "deny"},
		{"default", "shell", `git status ^" & calc`, "ask"},
		{"default", "shell", `git status ^& calc`, "allow"},
		{"auto", "shell", `git status %X%`, "ask"},
		{"auto", "shell", `git status "%X%"`, "ask"},
		{"auto", "shell", `git status "unclosed`, "ask"},
		{"auto", "shell", `git status ^`, "ask"},
		{"auto", "shell", `(git status) & calc`, "ask"},
		{"auto", "shell", `git status > %TEMP%\x`, "ask"},
		{"auto", "shell", `git status > "` + filepath.Join(profile, ".ssh", "authorized keys") + `"`, "deny"},
		{"default", "shell", `git status >out.txt`, "ask"},
		{"edit", "shell", `git status 1>>out.txt 2>&1`, "allow"},
		{"default", "shell", `git status 2>&1`, "allow"},
		{"default", "shell", `git status > nul`, "allow"},
		// The first word is compared as cmd.exe resolves it.
		{"auto", "shell", `"del" x`, "deny"},
		{"auto", "shell", `DEL.exe x`, "deny"},
		{"auto", "shell", `@del x`, "deny"},
		{"auto", "shell", `del/q x`, "deny"},
		{"auto", "shell", `d^el x`, "deny"},
		{"auto", "shell", `curl.exe https://example.org`, "ask"},
		{"auto", "shell", `"curl" https://example.org`, "ask"},
		{"auto", "shell", `C:\Windows\System32\curl.exe https://example.org`, "ask"},
		{"default", "shell", `.\git.bat status`, "ask"},
		{"default", "shell", `"git" status`, "allow"},
		// Shell runners and cmd constructs hide a nested command line.
		{"auto", "shell", `cmd /c del x`, "ask"},
		{"auto", "shell", `cmd.exe /c calc`, "ask"},
		{"auto", "shell", `powershell -c calc`, "ask"},
		{"auto", "shell", `pwsh -c calc`, "ask"},
		{"auto", "shell", `start calc`, "ask"},
		{"auto", "shell", `call x.bat`, "ask"},
		{"auto", "shell", `wsl calc`, "ask"},
		{"auto", "shell", `bash -c calc`, "ask"},
		{"auto", "shell", `if exist x calc`, "ask"},
		// UNC paths reach local files through another name.
		{"default", "read", unc(`\\localhost\`, `.claude\.credentials.json`), "ask"},
		{"auto", "read", unc(`\\127.0.0.1\`, `.codex\auth.json`), "ask"},
		{"auto", "write", filepath.ToSlash(unc(`\\localhost\`, `.ssh\new-key`)), "ask"},
		{"auto", "read", unc(`\\?\UNC\localhost\`, `.ssh\id_ed25519`), "ask"},
		{"auto", "read", `\\?\C:\Windows\win.ini`, "deny"},
		// Git runs repository config and hooks.
		{"edit", "write", ".git/config", "ask"},
		{"auto", "write", ".git/hooks/pre-commit", "ask"},
		{"auto", "write", "vendor/sub/.git/config", "ask"},
		{"edit", "write", ".gitignore", "allow"},
		// Hosts are normalized and rules cover subdomains.
		{"default", "web", "EVIL.com.", "deny"},
		{"default", "web", "www.evil.com", "deny"},
		{"default", "web", "docs.example.com", "allow"},
		{"default", "web", "notexample.com", "ask"},
	} {
		t.Run(tc.mode+"_"+tc.action+"_"+tc.target, func(t *testing.T) {
			if d := r.Decide(project, tc.mode, tc.action, tc.target); d.Effect != tc.want {
				t.Fatalf("got %+v, want %s", d, tc.want)
			}
		})
	}
}
