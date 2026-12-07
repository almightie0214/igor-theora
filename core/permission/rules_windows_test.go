package permission_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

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
	} {
		t.Run(tc.mode+"_"+tc.action+"_"+tc.target, func(t *testing.T) {
			if d := r.Decide(project, tc.mode, tc.action, tc.target); d.Effect != tc.want {
				t.Fatalf("got %+v, want %s", d, tc.want)
			}
		})
	}
}
