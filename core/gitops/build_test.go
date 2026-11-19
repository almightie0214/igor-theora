package gitops

import (
	"context"
	"testing"
)

func TestBuildChanged(t *testing.T) {
	t.Parallel()
	t.Run("history-shapes", checkBuildHistory)
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"roles/designer/tools.md", true},
		{"AGENTS.md", false},
		{"roles/AGENTS.md", true},
		{"contracts.go", true},
		{"docs/guide.md", false},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			r, dir, base := repository(t)
			put(t, dir, tc.path, "changed\n")
			gitTest(t, dir, "add", tc.path)
			gitTest(t, dir, "commit", "-qm", "change input")
			head := gitTest(t, dir, "rev-parse", "HEAD")
			got, err := r.BuildChanged(context.Background(), base, head)
			if err != nil || got != tc.want {
				t.Fatalf("BuildChanged = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}
