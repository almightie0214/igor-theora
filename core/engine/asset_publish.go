package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

type assetRequest struct {
	Candidate string `json:"candidate"`
	Commit    string `json:"commit"`
	Manifest  string `json:"manifest"`
	Root      string `json:"root"`
	Digest    string `json:"digest"`
}

type assetResult struct {
	Index  int    `json:"index"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

func (e *Engine) resetAssetState(ctx context.Context) error {
	if err := e.resetDecisions(ctx); err != nil {
		return err
	}
	return e.publishAssets(ctx)
}

// Record the exact reviewed snapshot before the durable Task transition.
func (e *Engine) requestAssets(ctx context.Context, task graph.Task, runID int64, commit string) error {
	runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
	if err != nil {
		return err
	}
	a := &attemptState{task: task}
	if err := loadAssetCapture(a, runs); err != nil {
		return err
	}
	if a.assetDigest == "" {
		return nil
	}
	var candidate string
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Stage == "review" && runs[i].Status == "succeeded" {
			candidate = runs[i].CandidateCommit
			break
		}
	}
	passed, err := e.assetReviewPassed(ctx, a, candidate)
	if err != nil {
		return err
	}
	if !passed || candidate == "" || !assetCompletionMatches(runs, runID, candidate, commit) {
		return errors.New("asset publication lacks matching review")
	}
	request := assetRequest{Candidate: candidate, Commit: commit, Manifest: a.assetManifest, Root: a.assetRoot, Digest: a.assetDigest}
	return e.writeAssetRequest(ctx, runID, request)
}

// The capture that froze the reviewed asset snapshot, so publication names that snapshot.
func loadAssetCapture(a *attemptState, runs []store.Run) error {
	for i := len(runs) - 1; i >= 0; i-- {
		run := runs[i]
		if run.Stage != "capture" || run.Status != "succeeded" {
			continue
		}
		var value struct {
			Manifest string `json:"asset_manifest"`
			Root     string `json:"asset_root"`
			Digest   string `json:"asset_digest"`
		}
		if err := json.Unmarshal([]byte(run.Result), &value); err != nil {
			return err
		}
		a.assetManifest, a.assetRoot, a.assetDigest = value.Manifest, value.Root, value.Digest
		return nil
	}
	return nil
}

// An unchanged capture may skip review and gate only when that candidate's checks and review passed and its gate succeeded.
func unchangedMergedFix(runs []store.Run) bool {
	capture := runs[len(runs)-1]
	var value struct {
		Candidate string `json:"candidate_commit"`
		Unchanged bool   `json:"unchanged"`
		Skipped   string `json:"skipped"`
	}
	if json.Unmarshal([]byte(capture.Result), &value) != nil || !value.Unchanged || value.Skipped != "checks_review_unchanged_after_merged_gate" || value.Candidate != capture.CandidateCommit {
		return false
	}
	for i := len(runs) - 2; i >= 0; i-- {
		run := runs[i]
		switch run.Stage {
		case "merge":
			next := mergeContinue(run)
			return next != nil && run.Round+1 == capture.Round && next.Candidate == value.Candidate && succeededCandidate(runs[:i], run.CandidateCommit)
		case "gate", "review", "prepare":
			return false
		}
	}
	return false
}

func assetCompletionMatches(runs []store.Run, runID int64, candidate, commit string) bool {
	for i, run := range runs {
		if run.ID != runID || run.Status != "succeeded" {
			continue
		}
		if run.Stage == "review" {
			return candidate == run.CandidateCommit && candidate == commit
		}
		if run.Stage != "merge" {
			return false
		}
		if candidate == run.CandidateCommit {
			return true
		}
		if i == 0 || runs[i-1].Stage != "capture" || !unchangedMergedFix(runs[:i]) {
			return false
		}
		for j := i - 2; j >= 0; j-- {
			if runs[j].Stage == "merge" {
				return runs[j].CandidateCommit == candidate
			}
		}
		return false
	}
	return false
}

func (e *Engine) writeAssetRequest(ctx context.Context, runID int64, request assetRequest) error {
	events, err := e.deps.Store.Events(ctx, runID)
	if err != nil {
		return err
	}
	for _, event := range events {
		var note struct {
			Request *assetRequest `json:"asset_request"`
		}
		if event.Kind == "note" && json.Unmarshal([]byte(event.Payload), &note) == nil && note.Request != nil {
			if *note.Request != request {
				return errors.New("asset request changed")
			}
			return nil
		}
	}
	return e.writeNote(ctx, runID, map[string]any{"asset_request": request})
}

// Only durable done Tasks authorize consumption; a prior request alone does not.
func (e *Engine) publishAssets(ctx context.Context) error {
	requests, err := e.deps.Store.PendingAssetRequests(ctx)
	if err != nil {
		return err
	}
	for _, item := range requests {
		var note struct {
			Request assetRequest `json:"asset_request"`
		}
		if err := json.Unmarshal([]byte(item.Payload), &note); err != nil {
			return err
		}
		finished := make(map[int]bool)
		for _, payload := range item.Results {
			var value struct {
				Result assetResult `json:"asset_result"`
			}
			if err := json.Unmarshal([]byte(payload), &value); err != nil {
				return err
			}
			if value.Result.Status == "published" || value.Result.Status == "conflict" {
				finished[value.Result.Index] = true
			}
		}
		task, err := e.deps.Store.Task(ctx, item.Ref)
		if err != nil {
			return err
		}
		if err := e.publishAssetRequest(ctx, task, item.RunID, note.Request, finished); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			e.deps.Logger.Warn("asset publication pending", "task", task.GoalID+"/"+task.ID, "error", err)
		}
	}
	return nil
}

func (e *Engine) publishAssetRequest(ctx context.Context, task graph.Task, runID int64, req assetRequest, finished map[int]bool) error {
	a := &attemptState{task: task, assetManifest: req.Manifest, assetRoot: req.Root, assetDigest: req.Digest}
	files, err := e.reviewAssetSnapshot(a)
	if err != nil {
		return fmt.Errorf("asset snapshot: %w", err)
	}
	var assets []reviewAsset
	if err := json.Unmarshal([]byte(req.Manifest), &assets); err != nil {
		return err
	}
	home, err := config.HomeDir()
	if err != nil {
		return err
	}
	if err := agent.InspectAssetPath(home); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	if err := agent.InspectAssetPath(home); err != nil {
		return err
	}
	lock := filepath.Join(home, "assets.lock")
	if err := decisionRegular(lock); err != nil {
		return err
	}
	release, err := codex.LockFile(ctx, lock)
	if err != nil {
		return err
	}
	defer release()
	for i, asset := range assets {
		if finished[i] {
			continue
		}
		status, err := publishHomeAsset(home, asset, files)
		if err != nil {
			return err
		}
		result := assetResult{Index: i, Status: status}
		if status == "conflict" {
			result.Reason = "home asset has different content"
			e.deps.Logger.Warn("asset publication conflict", "task", task.GoalID+"/"+task.ID, "name", asset.Name)
		}
		if err := e.writeNote(ctx, runID, map[string]any{"asset_result": result}); err != nil {
			return err
		}
	}
	return nil
}

func publishHomeAsset(home string, asset reviewAsset, snapshot map[string][]byte) (string, error) {
	if !reviewAssetValid(asset) {
		return "", errors.New("invalid reviewed asset")
	}
	parts := []string{asset.Owner, "tools", asset.Name, asset.Digest}
	if asset.Kind == "skill" {
		parts = []string{asset.Owner, "skills", asset.Role, asset.Name, asset.Digest}
	}
	prefix := path.Join(parts...) + "/"
	files := map[string][]byte{}
	for _, file := range asset.Files {
		name := strings.TrimPrefix(file.Path, "{assets}/")
		if !strings.HasPrefix(name, prefix) {
			return "", errors.New("asset file path mismatch")
		}
		files[strings.TrimPrefix(name, prefix)] = snapshot[name]
	}
	if len(files) == 0 || agent.AssetDigest(files) != asset.Digest {
		return "", errors.New("asset digest mismatch")
	}
	if asset.Kind == "skill" {
		return publishHomeSkill(home, asset, files)
	}
	return publishHomeTool(home, asset, files)
}

func publishHomeTool(home string, asset reviewAsset, files map[string][]byte) (string, error) {
	if _, err := agent.WriteAsset(home, "tools", asset.Name, files, nil); err != nil {
		if errors.Is(err, agent.ErrAssetDiffers) {
			return "conflict", nil
		}
		return "", err
	}
	return "published", nil
}

func publishHomeSkill(home string, asset reviewAsset, files map[string][]byte) (string, error) {
	data, ok := files[asset.Name+".md"]
	if !ok || len(files) != 1 {
		return "", errors.New("invalid skill snapshot")
	}
	target := filepath.Join(home, "skills", asset.Role, asset.Name+".md")
	if err := agent.InspectAssetPath(target); err != nil {
		return "", err
	}
	if old, err := os.ReadFile(target); err == nil {
		if !bytes.Equal(old, data) {
			return "conflict", nil
		}
		return "published", nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err := agent.InspectAssetPath(dir); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, ".skill-")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	err = errors.Join(err, file.Close())
	if err != nil {
		return "", err
	}
	return "published", os.Rename(file.Name(), target)
}
