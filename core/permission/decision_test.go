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

// Decision table: classify file access and shell requests in their project and working directory.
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
		{Action: "shell", Target: "echo", Effect: "allow"},
		{Action: "shell", Target: "echo confirm", Effect: "ask", Project: project},
		{Action: "shell", Target: "echo forbidden", Effect: "deny", Project: project},
		{Action: "read", Target: protected, Effect: "deny", Project: project},
		{Action: "write", Target: protected, Effect: "deny", Project: project},
	} {
		if err := rules.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	type example struct{ mode, action, target, want string }
	cases := []example{
		{"default", "shell", "echo hello", "allow"},
		{"auto", "shell", "echo confirm now", "ask"},
		{"auto", "shell", "echo forbidden item", "deny"},
		{"auto", "shell", "echo ordinary && echo confirm", "ask"},
		{"auto", "shell", "echo ordinary | echo forbidden", "deny"},
		{"auto", "shell", "echo first\necho confirm", "ask"},
		{"default", "shell", `echo "two words"`, "allow"},
		{"auto", "shell", "echo value > private.txt", "deny"},
		{"auto", "shell", "echo value >> private.txt", "deny"},
		{"auto", "shell", "echo value < private.txt", "deny"},
		{"edit", "shell", "echo value > draft.txt", "allow"},
		{"auto", "shell", "echo hello 2>&1", "allow"},
		{"default", "write", "draft.txt", "ask"},
		{"default", "read", protected, "deny"},
		{"edit", "write", "draft.txt", "allow"},
		{"edit", "write", filepath.Dir(project), "ask"},
		{"auto", "read", filepath.Join(profile, ".theora", "secrets", "sample.json"), "deny"},
		{"auto", "write", filepath.Join(home, "config", "console-token"), "deny"},
		{"auto", "write", ".git/config", "ask"},
		{"auto", "write", ".git/hooks/example", "ask"},
	}
	link := filepath.Join(project, "alias")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/d", "/c", "mklink", "/J", link, work).CombinedOutput(); err != nil {
			t.Fatalf("junction: %v %s", err, out)
		}
		cases = append(cases, example{"auto", "read", `\\example\share\note.txt`, "ask"},
			example{"auto", "read", `\\.\NUL`, "deny"},
			example{"auto", "read", "note.txt:alt", "deny"},
			example{"auto", "read", "C:note.txt", "deny"},
			example{"default", "shell", `"C:\Tools\echo.exe" confirm`, "ask"},
			example{"auto", "shell", "echo %USERNAME%", "ask"},
			example{"auto", "shell", "cmd /c echo ok", "ask"},
			example{"auto", "shell", "echo hi > nul", "allow"})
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
		cases = append(cases, example{"auto", "shell", "echo *.md", "ask"},
			example{"auto", "shell", "echo $(pwd)", "ask"},
			example{"auto", "shell", "sh -c pwd", "ask"},
			example{"auto", "shell", "echo hi > /dev/null", "allow"},
			example{"auto", "shell", "/bin/echo confirm", "ask"})
	}
	cases = append(cases, example{"auto", "read", filepath.Join(link, "private.txt"), "deny"})
	for _, c := range cases {
		t.Run(c.mode+" "+c.action+" "+c.target, func(t *testing.T) {
			var d permission.Decision
			if c.action == "shell" {
				d = rules.DecideShell(project, c.mode, c.target, work)
			} else {
				d = rules.Decide(project, c.mode, c.action, c.target)
			}
			if d.Effect != c.want {
				t.Errorf("decision = %s, want %s", d.Effect, c.want)
			}
		})
	}
}
