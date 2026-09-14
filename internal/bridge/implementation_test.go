package bridge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestCaptureImplementationArtifact(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "source"), []byte("base"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "source")
	git("-c", "core.hooksPath=", "-c", "user.name=test", "-c", "user.email=test@localhost", "commit", "-qm", "base")
	q := flow.ExecutionRequest{Project: "p", Goal: "g", Task: "t", Node: "n", RunID: "run", Epoch: 1, ClaimToken: "claim", Inputs: map[string]flow.ArtifactBinding{"workspace": {ID: "workspace-artifact", Project: "p"}, "specification": {ID: "spec-artifact", Project: "p"}}}
	o := studio.WorktreeOrigin{Project: "p", Goal: "g", Task: "t", Node: "n", RunID: "run", Epoch: 1, ClaimToken: "claim"}
	port := studio.WorktreeLeasePort{Validate: func(context.Context, studio.WorktreeOrigin, string) error { return nil }}
	r, err := studio.AllocateWorktree(ctx, studio.WorktreeCommand{Origin: o, GitRepository: repo, Root: t.TempDir(), BaseCommit: git("rev-parse", "HEAD")}, port)
	if err != nil {
		t.Fatal(err)
	}
	c := studio.ImplementationCommand{Worktree: r, Commit: r.BaseCommit}
	a, err := CaptureImplementationArtifact(ctx, q, c, port)
	if err != nil {
		t.Fatal(err)
	}
	if a.Port != "implementation" || a.Type != "flow.development.implementation" || a.Version != 1 || sha256.Sum256(a.Payload) != a.Digest {
		t.Fatalf("invalid output: %+v", a)
	}
	if strings.Join(a.Sources, ",") != "spec-artifact,workspace-artifact" || strings.Contains(string(a.Payload), "claim") {
		t.Fatal("reference leaked into Flow lineage or secret payload")
	}
	var ref studio.ImplementationReference
	if err = json.Unmarshal(a.Payload, &ref); err != nil {
		t.Fatal(err)
	}
	if _, err = studio.ReadImplementation(ctx, repo, ref); err != nil {
		t.Fatal(err)
	}
	q.RunID = "other"
	if _, err = CaptureImplementationArtifact(ctx, q, c, port); err == nil {
		t.Fatal("mismatched Flow claim accepted")
	}
	q.RunID = "run"
	q.Inputs["workspace"] = flow.ArtifactBinding{ID: "foreign", Project: "other"}
	if _, err = CaptureImplementationArtifact(ctx, q, c, port); err == nil {
		t.Fatal("foreign source accepted")
	}
}
