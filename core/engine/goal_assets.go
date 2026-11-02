package engine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
)

func reviewAssetSpec(a *attemptState, spec *agent.Spec) {
	spec.AssetRoot = a.assetRoot
	if a.reviewAssetRoot != "" {
		spec.AssetRoot = a.reviewAssetRoot
	}
	spec.Packet += a.goalAssetText
	if spec.Prior != nil {
		spec.RoundMessage += a.goalAssetText
	}
}

func (e *Engine) goalReviewAssetFiles(ctx context.Context, a *attemptState) (string, map[string][]byte, error) {
	files := make(map[string][]byte)
	var text strings.Builder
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
		if err := e.reviewDecisions(ctx, item); err != nil {
			return "", nil, err
		}
		if item.packet.Decisions != "" {
			fmt.Fprintf(&text, "\n# Decisions: %s\n\n%s\n", task.ID, item.packet.Decisions)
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
		fmt.Fprintf(&text, "\n# Asset manifest: %s\n\n%s\n", task.ID, manifest)
	}
	return text.String(), files, nil
}

// Completed Tasks supply historical evidence, never this fix's publication manifest.
func (e *Engine) goalFixAssets(ctx context.Context, a *attemptState) error {
	merges, err := e.goalReviewMerges(ctx, a.task.GoalID)
	if err != nil {
		return err
	}
	text, files, err := e.goalReviewAssetFiles(ctx, &attemptState{goalMerges: merges})
	if err != nil {
		return err
	}
	a.goalAssetText = ""
	if text != "" {
		a.goalAssetText = "\n# Goal review evidence\n\n기존 Task의 고정 검토 자료다. 현재 수정 Task의 게시 대상이 아니다.\n" + text
	}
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
	sum := sha256.Sum256([]byte(text + "\n" + a.assetDigest))
	base := filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID)
	root := filepath.Join(base, "goal-review", "reviews", fmt.Sprintf("%x", sum))
	if _, err := agent.WriteAsset(base, "goal-review/reviews", fmt.Sprintf("%x", sum), files, nil); err != nil {
		return err
	}
	a.reviewAssetRoot = root
	return nil
}
