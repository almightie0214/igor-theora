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
