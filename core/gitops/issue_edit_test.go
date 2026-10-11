package gitops

import (
	"context"
	"path/filepath"
	"testing"
)

func TestGitHubIssueEditComment(t *testing.T) {
	h, path := fakeHosting(t)
	body := filepath.Join(h.ProjectPath, "card with spaces.md")
	for _, op := range []struct {
		name string
		send func(context.Context, int, string) ([]CommandResult, error)
	}{{"edit", h.EditIssue}, {"comment", h.CommentIssue}} {
		t.Run(op.name, func(t *testing.T) {
			records, err := op.send(context.Background(), 42, body)
			if err != nil || len(records) != 1 {
				t.Fatal(records, err)
			}
			checkGh(t, h, path, records, "issue", op.name, "42", "--body-file", body)
			records, err = op.send(context.Background(), 0, body)
			if err == nil || len(records) != 1 || records[0].ExitCode != -1 {
				t.Fatal(records, err)
			}
			t.Setenv("GH_TEST_EXIT", "6")
			records, err = op.send(context.Background(), 42, body)
			if err == nil || len(records) != 1 || records[0].ExitCode != 6 || records[0].Stderr != "diagnostic" {
				t.Fatal(records, err)
			}
		})
	}
}
