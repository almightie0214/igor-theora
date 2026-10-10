package gitops

import (
	"context"
	"testing"
)

func TestGitHubCreateIssue(t *testing.T) {
	h, path := fakeHosting(t)
	ctx := context.Background()
	t.Setenv("GH_TEST_OUTPUT", "https://github.com/org/repo/issues/23\n")
	n, link, records, err := h.CreateIssue(ctx, "Goal title", "body with spaces.md")
	if err != nil || n != 23 || link != "https://github.com/org/repo/issues/23" {
		t.Fatalf("issue=%d %s err=%v", n, link, err)
	}
	checkGh(t, h, path, records, "issue", "create", "--title", "Goal title", "--body-file", "body with spaces.md")
	for _, out := range []string{"bad URL", "http://github.com/org/repo/issues/23", "https://github.com/org/repo/pull/23", "https://github.com/org/repo/issues/0", "https://github.com/org/repo/issues/no-number"} {
		t.Setenv("GH_TEST_OUTPUT", out)
		if _, _, records, err := h.CreateIssue(ctx, "title", "body"); err == nil || len(records) != 1 {
			t.Fatalf("accepted %q: %v %v", out, records, err)
		}
	}
	t.Setenv("GH_TEST_EXIT", "7")
	if _, _, records, err := h.CreateIssue(ctx, "title", "body"); err == nil || len(records) != 1 || records[0].ExitCode != 7 {
		t.Fatalf("failure %v %v", records, err)
	}
}

func TestGitHubPRState(t *testing.T) {
	h, path := fakeHosting(t)
	ctx := context.Background()
	for _, want := range []string{"OPEN", "CLOSED", "MERGED"} {
		t.Setenv("GH_TEST_OUTPUT", `{"state":"`+want+`"}`)
		state, records, err := h.PRState(ctx, 42)
		if err != nil || state != want {
			t.Fatalf("state=%q err=%v", state, err)
		}
		checkGh(t, h, path, records, "pr", "view", "42", "--json", "state")
	}
	for _, out := range []string{"not json", "{}", `{"state":"unknown"}`} {
		t.Setenv("GH_TEST_OUTPUT", out)
		if _, records, err := h.PRState(ctx, 42); err == nil || len(records) != 1 {
			t.Fatalf("accepted %q: %v %v", out, records, err)
		}
	}
	if _, _, err := h.PRState(ctx, 0); err == nil {
		t.Fatal("accepted zero PR")
	}
	t.Setenv("GH_TEST_EXIT", "8")
	if _, records, err := h.PRState(ctx, 42); err == nil || records[0].ExitCode != 8 {
		t.Fatalf("command failure %v %v", records, err)
	}
}
