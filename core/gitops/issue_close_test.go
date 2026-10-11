package gitops

import (
	"context"
	"os"
	"testing"
)

func TestGitHubIssueClose(t *testing.T) {
	h, path := fakeHosting(t)
	ctx := context.Background()
	for _, comment := range []string{"", "Merged into main: abc"} {
		records, err := h.CloseIssue(ctx, 42, comment)
		if err != nil || len(records) != 1 {
			t.Fatal(records, err)
		}
		args := []string{"issue", "close", "42"}
		if comment != "" {
			args = append(args, "--comment", comment)
		}
		checkGh(t, h, path, records, args...)
	}
	t.Setenv("GH_TEST_EXIT", "7")
	records, err := h.CloseIssue(ctx, 42, "")
	if err == nil || len(records) != 1 || records[0].ExitCode != 7 || records[0].Stderr != "diagnostic" {
		t.Fatal(records, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, -1} {
		records, err := h.CloseIssue(ctx, n, "")
		if err == nil || len(records) != 1 || records[0].ExitCode != -1 {
			t.Fatal(records, err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("ran gh for invalid issue: %v", err)
		}
	}
}
