//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestDevelopmentLongWorktreePath(t *testing.T) {
	rt, b := developmentRuntimeFixture(t)
	repo, _, target := developmentRepository(t)
	bundle := publishDevelopmentFixture(t, rt, target)
	root := t.TempDir()
	root = filepath.Join(root, strings.Repeat("w", 140-len(root)-1))
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	b.Development = &DevelopmentBinding{GitRepository: repo, IntegrationGitTarget: target, WorktreeRoot: root, Stage: flow.DevelopmentImplement}
	q := developmentClaim(t, rt, "long-workspace", developmentResources(bundle, root, repo, target.RepositoryRefKey))
	m, err := rt.root.flow.ReadClaimMaterial(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	w, err := rt.agents.developmentWorkspace(context.Background(), q, b, m)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("allocated original physical path (%d bytes): %s", len(w.Path), w.Path)
}
