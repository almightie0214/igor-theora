package permission_test

import (
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Broad write grants stay possible; the Git path lock still asks inside them.
func TestGitPathsAskInsideWriteGrants(t *testing.T) {
	project := testdir.New(t)
	r, err := permission.Load(testdir.Home(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Add(permission.Rule{Action: "write", Target: "**", Effect: "allow", Project: project}); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]string{".git": "ask", ".git/config": "ask", "sub/.git/hooks/check": "ask", ".git/modules/m/config": "ask", ".gitignore": "allow", "src/a.go": "allow"} {
		if d := r.Decide(project, "default", "write", target); d.Effect != want || (want == "ask") != (d.Reason != "") {
			t.Errorf("%s: %+v", target, d)
		}
	}
}

func TestApprovalReasonAndRedirects(t *testing.T) {
	project := testdir.New(t)
	r, err := permission.Load(testdir.Home(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []permission.Rule{
		{Action: "shell", Target: "echo", Effect: "allow"},
		{Action: "write", Target: "out.txt", Effect: "deny", Project: project},
	} {
		if err := r.Add(rule); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		line, dir, effect string
		reason            bool
	}{
		{"echo hi >", "", "ask", true},
		{"echo hi | cmd", "", "ask", true},
		{"echo hi | cmd >out.txt", "", "deny", false},
		{">out.txt echo hi", "", "deny", false},
		{"echo hi >out.txt", "docs", "allow", false},
		{"echo hi >../out.txt", filepath.Join(project, "docs"), "deny", false},
		{"echo hi >.git/config", "", "ask", true},
		{"echo hi >nul", "", "allow", false},
	} {
		d := r.DecideShell(project, "edit", tc.line, tc.dir)
		if d.Effect != tc.effect || (d.Reason != "") != tc.reason {
			t.Errorf("%q in %q: %+v", tc.line, tc.dir, d)
		}
	}
}

func TestWebRuleHostNames(t *testing.T) {
	r, err := permission.Load(testdir.Home(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"BÜCHER.example.", "127.0.0.1", "2001:db8::1"} {
		if err := r.Add(permission.Rule{Action: "web", Target: host, Effect: "deny"}); err != nil {
			t.Fatal(err)
		}
	}
	for host, want := range map[string]string{"sub.xn--bcher-kva.example": "deny", "notxn--bcher-kva.example": "ask", "127.0.0.1.": "deny", "sub.127.0.0.1": "ask", "2001:0db8:0:0::1": "deny"} {
		if d := r.Decide("", "auto", "web", host); d.Effect != want {
			t.Errorf("%q: %+v", host, d)
		}
	}
}
