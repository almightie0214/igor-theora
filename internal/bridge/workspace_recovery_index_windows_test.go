//go:build theora_fixture && windows

package bridge

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestDevelopmentWorkspaceRecoveryRejectsReceiptedBrokenIndex(t *testing.T) {
	for _, kind := range []string{"missing", "corrupt"} {
		t.Run(kind, func(t *testing.T) {
			s, _, q, intent := workspaceRecoveryFixture(t)
			ctx := context.Background()
			source, err := s.rt.root.flow.ReadWorkspaceRecoverySource(ctx, q.Project, q.RunID)
			if err != nil {
				t.Fatal(err)
			}
			port := studio.WorktreeLeasePort{Validate: func(ctx context.Context, _ studio.WorktreeOrigin, path string) error {
				return s.rt.root.flow.ValidateWorkspaceRecovery(ctx, source, path)
			}}
			w, err := studio.RecoverWorktreeAllocation(ctx, intent, port)
			if err != nil {
				t.Fatal(err)
			}
			index := filepath.Join(w.GitDir, "index")
			if kind == "missing" {
				err = os.Remove(index)
			} else {
				err = os.WriteFile(index, []byte("corrupt index"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.recoverWorkspace(ctx, sessionWorkspaceRecoveryCommand{Project: q.Project, Run: q.RunID}); err == nil {
				t.Fatal("invalid index confirmed")
			}
			if _, err = s.rt.root.flow.ReadWorkspaceRecoverySource(ctx, q.Project, q.RunID); err != nil {
				t.Fatal("quarantine lost", err)
			}
		})
	}
}
