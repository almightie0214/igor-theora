package engine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/graph"
)

func implementAssetSpec(a *attemptState, spec *agent.Spec) {
	if a.task.ID == "goal-review" && a.conversation == nil && a.goalAssetText != "" {
		spec.Packet += a.goalAssetText
	}
}

func stageRecordsError(kind graph.Failure) bool {
	return kind == graph.InternalError || kind == graph.ContextOverflow
}

func reviewAssetSpec(a *attemptState, spec *agent.Spec) {
	spec.AssetRoot = a.assetRoot
	if a.reviewAssetRoot != "" {
		spec.AssetRoot = a.reviewAssetRoot
	}
	if len(a.goalMerges) > 0 && len(spec.DiffRanges) == 0 {
		spec.DiffRanges = goalMergeRanges(a.goalMerges)
	}
	if spec.Prior == nil {
		spec.Packet += a.goalAssetText
	}
}

func goalFixEvidenceSection(body string) string {
	if body == "" {
		return ""
	}
	return "\n# Goal review evidence\n\n기존 Task의 색인과 고정 검토 자료다. 현재 수정 Task의 게시 대상이 아니다.\n" + body
}

func (e *Engine) goalReviewAssetFiles(ctx context.Context, a *attemptState) (string, map[string][]byte, error) {
	files := make(map[string][]byte)
	var manifests strings.Builder
	for _, merge := range a.goalMerges {
		task := merge.Task
		runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
		if err != nil {
			return "", nil, err
		}
		item := &attemptState{task: task}
		if err := loadAssetCapture(item, runs); err != nil {
			return "", nil, err
		}
		captured, err := e.reviewAssetSnapshot(item)
		if err != nil {
			return "", nil, err
		}
		if len(captured) == 0 {
			continue
		}
		for name, data := range captured {
			files[path.Join(task.ID, fmt.Sprintf("a%d", task.Attempt), name)] = data
		}
		manifest := strings.ReplaceAll(item.assetManifest, "{assets}/", fmt.Sprintf("{assets}/%s/a%d/", task.ID, task.Attempt))
		fmt.Fprintf(&manifests, "\n# Asset manifest: %s\n\n%s\n", task.ID, manifest)
	}
	return manifests.String(), files, nil
}

func (e *Engine) ensureGoalMerges(ctx context.Context, a *attemptState) ([]goalReviewMerge, error) {
	if len(a.goalMerges) > 0 {
		return a.goalMerges, nil
	}
	merges, err := e.goalReviewMerges(ctx, a.task.GoalID)
	if err != nil {
		return nil, err
	}
	a.goalMerges = merges
	return merges, nil
}

func (e *Engine) goalFixImplementEvidence(ctx context.Context, a *attemptState) error {
	merges, err := e.ensureGoalMerges(ctx, a)
	if err != nil {
		return err
	}
	index, err := e.buildGoalReviewIndex(ctx, a.task.GoalID, merges, "implementer")
	if err != nil {
		return err
	}
	a.goalAssetText = goalFixEvidenceSection(index)
	return nil
}

// Completed Tasks supply historical evidence, never this fix's publication manifest.
func (e *Engine) goalFixAssets(ctx context.Context, a *attemptState) error {
	merges, err := e.ensureGoalMerges(ctx, a)
	if err != nil {
		return err
	}
	index, err := e.buildGoalReviewIndex(ctx, a.task.GoalID, merges, "reviewer")
	if err != nil {
		return err
	}
	state := *a
	state.goalMerges = merges
	manifests, files, err := e.goalReviewAssetFiles(ctx, &state)
	if err != nil {
		return err
	}
	a.goalAssetText = goalFixEvidenceSection(index + manifests)
	own, err := e.reviewAssetSnapshot(a)
	if err != nil {
		return err
	}
	for name, data := range own {
		files[name] = data
	}
	if len(files) == 0 {
		return nil
	}
	sum := sha256.Sum256([]byte(manifests + "\n" + a.assetDigest))
	base := filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID)
	root := filepath.Join(base, "goal-review", "reviews", fmt.Sprintf("%x", sum))
	if _, err := agent.WriteAsset(base, "goal-review/reviews", fmt.Sprintf("%x", sum), files, nil); err != nil {
		return err
	}
	a.reviewAssetRoot = root
	return nil
}
