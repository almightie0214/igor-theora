//go:build theora_fixture && windows

package bridge

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/flow"
)

func TestCheckpointStartOfficialFullPublication(t *testing.T) {
	f := productPipelineFixture(t)
	repo := f.server.handler.config.Development.GitRepository
	head := developmentGit(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "preserved.txt"), []byte("change before Start\n"), 0600); err != nil {
		t.Fatal(err)
	}
	developmentGit(t, repo, "add", "preserved.txt")
	developmentGit(t, repo, "commit", "-qm", "preserved work")
	commit := developmentGit(t, repo, "rev-parse", "HEAD")
	reference := "refs/theora/checkpoints/publication-fixture"
	developmentGit(t, repo, "update-ref", reference, commit)
	draft := GoalDraft{Project: "project", RegistrationKey: strings.Repeat("c3", 32), Title: "Checkpoint publication", Template: "development", Tasks: []GoalDraftTask{{Title: "A", Content: "write a unique source record"}}}
	f.api(t, "/api/authoring/publish", draft, nil)
	var list flow.TaskListProjection
	f.api(t, "/api/flow/tasks/query", localQuery{Project: "project"}, &list)
	f.bundle = list.Goals[0].Bundle
	target := flow.ExecutionTarget{Project: "project", Goal: f.bundle.ID, Task: f.bundle.Tasks[0].ID}
	command := sessionStartCommand(t, f.server, target, "checkpoint-publication")
	command.Checkpoints = []flow.ExecutionStartCheckpoint{{Goal: target.Goal, Task: target.Task, Reference: reference}}
	receipt := checkpointStartAPI(t, f, command)
	if len(receipt.Workflows) != 1 || receipt.Workflows[0].StartCommit != commit {
		t.Fatal("Start did not freeze C", receipt)
	}
	developmentGit(t, repo, "update-ref", reference, head)
	if replay := checkpointStartAPI(t, f, command); !reflect.DeepEqual(receipt, replay) {
		t.Fatal("moving checkpoint ref changed accepted Start", replay)
	}
	waitProductCompletion(t, f, f.bundle)
	for _, stage := range []flow.DevelopmentStage{flow.DevelopmentImplement, flow.DevelopmentFinalize, flow.DevelopmentPrepare, flow.DevelopmentGate, flow.DevelopmentReview, flow.DevelopmentPublish} {
		if productStageRun(t, f, stage) == "" {
			t.Fatal("normal stage was bypassed", stage)
		}
	}
	published := developmentGit(t, f.target.GitRepository, "rev-parse", f.target.BranchRef)
	delta := developmentGit(t, f.target.GitRepository, "diff", "--name-only", head, published, "--")
	if !strings.Contains(delta, "preserved.txt") || len(strings.Fields(delta)) < 2 {
		t.Fatal("publication omitted pre-Start or new model work", delta)
	}
	if got := developmentGit(t, f.target.GitRepository, "show", published+":preserved.txt"); got != "change before Start" {
		t.Fatal("checkpoint content changed", got)
	}
}
