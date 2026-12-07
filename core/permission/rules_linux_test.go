package permission_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestLinuxPermissions(t *testing.T) {
	home, project := testdir.Home(t), testdir.New(t)
	profile, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(profile, ".ssh")
	if err := os.MkdirAll(filepath.Join(locked, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(locked, "sub"), filepath.Join(project, "alias")); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"loop": "loop", "new-key": filepath.Join(locked, "future")} {
		if err := os.Symlink(target, filepath.Join(project, name)); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := permission.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := rules.Add(permission.Rule{Action: "write", Project: project, Target: "Public/**", Effect: "allow"}); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]string{"Public/new": "allow", "public/new": "ask"} {
		if got := rules.Decide(project, "default", "write", target); got.Effect != want {
			t.Errorf("%s = %+v", target, got)
		}
	}
	for _, tc := range []struct{ action, target, want string }{
		{"write", "alias/../new-key", "deny"},
		{"read", "loop", "ask"},
		{"write", "new-key", "deny"},
		{"read", "//" + locked + "/key", "deny"},
		{"shell", "git status; git push", "ask"},
		{"shell", "git status $OPTION", "ask"},
		{"shell", "echo hi > \"" + locked + "/new key\"", "deny"},
		{"shell", "echo hi > alias/../key", "deny"},
		{"shell", "echo hi > public.txt", "allow"},
		{"shell", "echo 'a|b'", "allow"},
		{"shell", "git 'push'", "ask"},
		{"shell", "cd subdir && echo hi >new", "ask"},
	} {
		if got := rules.Decide(project, "auto", tc.action, tc.target); got.Effect != tc.want {
			t.Errorf("%s %q = %+v, want %s", tc.action, tc.target, got, tc.want)
		}
	}
}
