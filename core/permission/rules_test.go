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

// TestDecisions feeds every shell, path, tool and web case through the entries the
// conversation calls. Each group of rows has its own project folder, so a project's
// rules cannot reach another group's rows.
//
// want is the effect, then " locked" when a locked rule decided, then " unjudged" when
// the ask comes only from a line the rules cannot judge (which always says why), else
// " reason" when the decision carries a reason for the approval card.
func TestDecisions(t *testing.T) {
	home, profile := testdir.Home(t)
	rules, redirects, gitGrant, linked, unix := testdir.New(t), testdir.New(t), testdir.New(t), testdir.New(t), testdir.New(t)
	locked := makeDecisionLinks(t, profile, linked, unix)
	r := loadDecisionRules(t, home, profile, rules, redirects, gitGrant, unix)
	for _, tc := range decisionRows(home, profile, locked, rules, redirects, gitGrant, linked, unix) {
		if tc.os != "" && tc.os != runtime.GOOS {
			continue
		}
		checkDecision(t, r, tc)
	}
}

// decisionCase is one row of the decision table; os limits it to one platform.
type decisionCase struct{ os, project, dir, mode, action, target, want string }

// makeDecisionLinks links the profile's .ssh and an ordinary folder into the linked project,
// and on Linux plants dangling, looping and aliasing links in the unix project. It returns
// the locked .ssh folder.
func makeDecisionLinks(t *testing.T, profile, linked, unix string) string {
	t.Helper()
	// A project link reaches the profile's .ssh and an ordinary folder through another name.
	for _, name := range []string{".ssh", "public"} {
		target := filepath.Join(profile, name)
		if err := os.MkdirAll(target, 0700); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", "mklink", "/j", name, target)
			cmd.Dir = linked
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("junction: %v, %s", err, out)
			}
		} else if err := os.Symlink(target, filepath.Join(linked, name)); err != nil {
			t.Fatal(err)
		}
	}
	locked := filepath.Join(profile, ".ssh")
	if runtime.GOOS == "linux" {
		if err := os.MkdirAll(filepath.Join(locked, "sub"), 0700); err != nil {
			t.Fatal(err)
		}
		for name, target := range map[string]string{"alias": filepath.Join(locked, "sub"), "loop": "loop", "new-key": filepath.Join(locked, "future")} {
			if err := os.Symlink(target, filepath.Join(unix, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return locked
}

// loadDecisionRules loads the rules with the saved rules each group of rows needs.
func loadDecisionRules(t *testing.T, home, profile, rules, redirects, gitGrant, unix string) *permission.Rules {
	t.Helper()
	r, err := permission.Load(home, profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []permission.Rule{
		{Action: "shell", Target: "git status", Effect: "allow", Project: rules},
		{Action: "shell", Target: "del", Effect: "deny", Project: rules},
		{Action: "read", Target: "src/**/private*.txt", Effect: "deny", Project: rules},
		{Action: "write", Target: "docs/*.md", Effect: "allow", Project: rules},
		{Action: "shell", Target: "echo", Effect: "allow", Project: redirects},
		{Action: "write", Target: "out.txt", Effect: "deny", Project: redirects},
		// Broad write grants stay possible; the Git path lock still asks inside them.
		{Action: "write", Target: "**", Effect: "allow", Project: gitGrant},
		{Action: "write", Target: "Public/**", Effect: "allow", Project: unix},
		{Action: "web", Target: "BÜCHER.example.", Effect: "deny"},
		{Action: "web", Target: "127.0.0.1", Effect: "deny"},
		{Action: "web", Target: "2001:db8::1", Effect: "deny"},
	} {
		if err := r.Add(rule); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// decisionRows is the decision table: each row's project folder, mode, action, target and
// expected decision.
func decisionRows(home, profile, locked, rules, redirects, gitGrant, linked, unix string) []decisionCase {
	return slices.Concat([]decisionCase{
		// Shell lines are split into commands and redirects before rules apply.
		{"", rules, "", "auto", "shell", "git status || git push main", "ask"},
		{"", rules, "", "auto", "shell", "git pushx", "allow"},
		{"windows", rules, "", "auto", "shell", "echo 'one | del x' && git status", "deny"},
		{"linux", rules, "", "auto", "shell", "echo 'one | del x' && git status", "allow"},
		{"", rules, "", "auto", "shell", "echo \"one | del x\" && git status", "allow"},
		{"", rules, "", "auto", "shell", "echo \"a; del b\"; cmd &  del x", "deny"},
		{"", rules, "", "default", "shell", "git status | echo hi", "ask"},
		{"", rules, "", "default", "shell", "git status && git status -s", "allow"},
		{"windows", rules, "", "auto", "shell", "git push\r\nDEL x", "deny"},
		{"linux", rules, "", "auto", "shell", "git push\r\nDEL x", "ask unjudged"},
		{"", rules, "", "default", "read", "README.md", "allow"},
		{"windows", rules, "", "edit", "read", `SRC\sub\pRivaTe0.txt`, "deny"},
		{"linux", rules, "", "edit", "read", `SRC\sub\pRivaTe0.txt`, "allow"},
		{"", rules, "", "edit", "read", "src/private1.txt", "deny"},
		{"", rules, "", "default", "write", "docs/one.md", "allow"},
		{"", rules, "", "default", "write", "docs/sub/one.md", "ask"},
		{"", rules, "", "default", "write", filepath.Join(home, "memory", "user.md"), "allow"},
		{"", rules, "", "default", "write", filepath.Join(home, "projects", "p", "memory.md"), "allow"},
		{"", rules, "", "edit", "write", "sub/../x", "allow"},
		{"", rules, "", "edit", "write", "../elsewhere/x", "ask"},
		{"", rules, "", "auto", "write", "../elsewhere/x", "allow"},
		{"", rules, "", "auto", "read", filepath.Join(home, "config", "console-token"), "deny locked"},
		{"", rules, "", "auto", "write", filepath.Join(home, "config", "console-token"), "deny locked"},
		{"", rules, "", "auto", "read", "~/.ssh/id_ed25519", "deny locked"},
		{"", rules, "", "auto", "write", "~/.netrc", "deny locked"},
		{"", rules, "", "auto", "read", "~/.theora/secrets/claude-auth-2.json", "deny locked"},
		{"", rules, "", "auto", "theora", "task_add", "ask locked reason"},
		{"", rules, "", "default", "theora", "todo", "allow"},
		{"", rules, "", "auto", "mcp", "github/read", "ask"},
		{"", rules, "", "default", "web", "web_search", "allow"},
		{"", rules, "", "auto", "web", "example.org", "ask"},
	}, windowsShapeRows(rules, profile), []decisionCase{
		// Redirect targets are judged as writes, relative to the command's folder.
		{"", redirects, "", "edit", "shell", "echo hi >", "ask unjudged"},
		{"", redirects, "", "edit", "shell", "echo hi | cmd", "ask unjudged"},
		{"", redirects, "", "edit", "shell", "echo hi | cmd >out.txt", "deny"},
		{"", redirects, "", "edit", "shell", ">out.txt echo hi", "deny"},
		{"", redirects, "docs", "edit", "shell", "echo hi >out.txt", "allow"},
		{"", redirects, filepath.Join(redirects, "docs"), "edit", "shell", "echo hi >../out.txt", "deny"},
		{"", redirects, "", "edit", "shell", "echo hi >.git/config", "ask locked reason"},
		{"", redirects, "", "edit", "shell", "echo hi >nul", "allow"},

		{"", gitGrant, "", "default", "write", ".git", "ask locked reason"},
		{"", gitGrant, "", "default", "write", ".git/config", "ask locked reason"},
		{"", gitGrant, "", "default", "write", "sub/.git/hooks/check", "ask locked reason"},
		{"", gitGrant, "", "default", "write", ".git/modules/m/config", "ask locked reason"},
		{"", gitGrant, "", "default", "write", ".gitignore", "allow"},
		{"", gitGrant, "", "default", "write", "src/a.go", "allow"},

		// Web rules match host names in their ASCII and canonical address forms.
		{"", "", "", "auto", "web", "sub.xn--bcher-kva.example", "deny"},
		{"", "", "", "auto", "web", "notxn--bcher-kva.example", "ask"},
		{"", "", "", "auto", "web", "127.0.0.1.", "deny"},
		{"", "", "", "auto", "web", "sub.127.0.0.1", "ask"},
		{"", "", "", "auto", "web", "2001:0db8:0:0::1", "deny"},

		// A linked path is judged by the physical folder it reaches.
		{"", linked, "", "auto", "write", ".ssh/new-key", "deny locked"},
		{"", linked, "", "edit", "write", "public/new-file", "ask"},
		// Only an ask that comes from a line the rules cannot judge is unjudged; a rule that asks stays a question.
		{"", linked, "", "auto", "shell", "bash -c ls", "ask unjudged"},
		{"", linked, "", "auto", "shell", "git push origin", "ask"},
		{"", linked, "", "auto", "shell", "bash -c ls && git push origin", "ask reason"},
		{"", linked, "", "auto", "shell", "git status", "allow"},

		// Linux paths are case sensitive, and links are followed even when they dangle or loop.
		{"linux", unix, "", "default", "write", "Public/new", "allow"},
		{"linux", unix, "", "default", "write", "public/new", "ask"},
		{"linux", unix, "", "auto", "write", "alias/../new-key", "deny locked"},
		{"linux", unix, "", "auto", "read", "loop", "ask unjudged"},
		{"linux", unix, "", "auto", "write", "new-key", "deny locked"},
		{"linux", unix, "", "auto", "read", "//" + locked + "/key", "deny locked"},
		{"linux", unix, "", "auto", "shell", "git status; git push", "ask"},
		{"linux", unix, "", "auto", "shell", "git status $OPTION", "ask unjudged"},
		{"linux", unix, "", "auto", "shell", "echo hi > \"" + locked + "/new key\"", "deny locked"},
		{"linux", unix, "", "auto", "shell", "echo hi > alias/../key", "deny locked"},
		{"linux", unix, "", "auto", "shell", "echo hi > public.txt", "allow"},
		{"linux", unix, "", "auto", "shell", "echo 'a|b'", "allow"},
		{"linux", unix, "", "auto", "shell", "git 'push'", "ask"},
		{"linux", unix, "", "auto", "shell", "cd subdir && echo hi >new", "ask unjudged"},
	})
}

// windowsShapeRows are the rows for shapes that cmd.exe or the Windows path namespace read
// differently from a plain split.
func windowsShapeRows(rules, profile string) []decisionCase {
	// Administrative shares name the profile through the local SMB server.
	unc := func(prefix, name string) string { return prefix + profile[:1] + "$" + profile[2:] + `\` + name }
	return []decisionCase{
		// Shapes that the cmd.exe parser or the Windows path namespace read differently
		// from a plain split must not be allowed by an unrelated rule.
		// A caret outside quotes makes the next quote literal.
		{"windows", rules, "", "auto", "shell", `git status ^" & del x`, "deny"},
		{"windows", rules, "", "default", "shell", `git status ^" & calc`, "ask"},
		{"windows", rules, "", "default", "shell", `git status ^& calc`, "allow"},
		{"windows", rules, "", "auto", "shell", `git status %X%`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `git status "%X%"`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `git status "unclosed`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `git status ^`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `(git status) & calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `git status > %TEMP%\x`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `git status > "` + filepath.Join(profile, ".ssh", "authorized keys") + `"`, "deny locked"},
		{"windows", rules, "", "default", "shell", `git status >out.txt`, "ask"},
		{"windows", rules, "", "edit", "shell", `git status 1>>out.txt 2>&1`, "allow"},
		{"windows", rules, "", "default", "shell", `git status 2>&1`, "allow"},
		{"windows", rules, "", "default", "shell", `git status > nul`, "allow"},
		// The first word is compared as cmd.exe resolves it.
		{"windows", rules, "", "auto", "shell", `"del" x`, "deny"},
		{"windows", rules, "", "auto", "shell", `DEL.exe x`, "deny"},
		{"windows", rules, "", "auto", "shell", `@del x`, "deny"},
		{"windows", rules, "", "auto", "shell", `del/q x`, "deny"},
		{"windows", rules, "", "auto", "shell", `d^el x`, "deny"},
		{"windows", rules, "", "auto", "shell", `curl.exe https://example.org`, "ask"},
		{"windows", rules, "", "auto", "shell", `"curl" https://example.org`, "ask"},
		{"windows", rules, "", "auto", "shell", `C:\Windows\System32\curl.exe https://example.org`, "ask"},
		{"windows", rules, "", "default", "shell", `.\git.bat status`, "ask"},
		{"windows", rules, "", "default", "shell", `"git" status`, "allow"},
		// Shell runners and cmd constructs hide a nested command line.
		{"windows", rules, "", "auto", "shell", `cmd /c del x`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `cmd.exe /c calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `powershell -c calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `pwsh -c calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `start calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `call x.bat`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `wsl calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `bash -c calc`, "ask unjudged"},
		{"windows", rules, "", "auto", "shell", `if exist x calc`, "ask unjudged"},
		// UNC paths reach local files through another name.
		{"windows", rules, "", "default", "read", unc(`\\localhost\`, `.claude\.credentials.json`), "ask unjudged"},
		{"windows", rules, "", "auto", "read", unc(`\\127.0.0.1\`, `.codex\auth.json`), "ask unjudged"},
		{"windows", rules, "", "auto", "write", filepath.ToSlash(unc(`\\localhost\`, `.ssh\new-key`)), "ask unjudged"},
		{"windows", rules, "", "auto", "read", unc(`\\?\UNC\localhost\`, `.ssh\id_ed25519`), "ask unjudged"},
		{"windows", rules, "", "auto", "read", `\\?\C:\Windows\win.ini`, "deny"},
	}
}

// checkDecision sends one row through the real decision entry and compares the effect.
func checkDecision(t *testing.T, r *permission.Rules, tc decisionCase) {
	t.Helper()
	var d permission.Decision
	if tc.action == "shell" {
		d = r.DecideShell(tc.project, tc.mode, tc.target, tc.dir)
	} else {
		d = r.Decide(tc.project, tc.mode, tc.action, tc.target)
	}
	got := d.Effect
	if d.Rule != nil && d.Rule.Locked {
		got += " locked"
	}
	if d.Unjudged {
		got += " unjudged"
		if d.Reason == "" {
			got += " without reason"
		}
	} else if d.Reason != "" {
		got += " reason"
	}
	if got != tc.want {
		t.Errorf("%s %s %q in %q %q: got %q, want %q (%+v)", tc.mode, tc.action, tc.target, tc.project, tc.dir, got, tc.want, d)
	}
}
