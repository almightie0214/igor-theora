package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/store"
)

func assetStageResult(data []byte, a *attemptState) ([]byte, error) {
	if (a.stage != "capture" && a.stage != "review") || a.assetDigest == "" {
		return data, nil
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	if value == nil {
		value = make(map[string]json.RawMessage)
	}
	value["asset_digest"], _ = json.Marshal(a.assetDigest)
	if a.stage == "capture" {
		value["asset_manifest"], _ = json.Marshal(a.assetManifest)
		value["asset_root"], _ = json.Marshal(a.assetRoot)
	}
	return json.Marshal(value)
}

type reviewAsset struct {
	Owner  string            `json:"owner"`
	Kind   string            `json:"kind"`
	Role   string            `json:"role,omitempty"`
	Name   string            `json:"name"`
	Digest string            `json:"digest"`
	Files  []reviewAssetFile `json:"files"`
}

type reviewAssetFile struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

func (e *Engine) freezeAssets(ctx context.Context, a *attemptState) (string, string, string, error) {
	runs, err := e.runsAfterRetry(ctx, a.task)
	if err != nil {
		return "", "", "", err
	}
	runs = currentAttemptRuns(runs, a.task.Attempt)
	candidates, err := e.attemptReviewAssets(ctx, runs)
	if err != nil {
		return "", "", "", err
	}
	if len(candidates) == 0 {
		return "", "", "", nil
	}
	base := filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID, a.task.ID, fmt.Sprintf("a%d", a.task.Attempt))
	files := map[string][]byte{}
	for i := range candidates {
		if err := collectReviewAsset(base, &candidates[i], files); err != nil {
			return "", "", "", err
		}
	}
	slices.SortFunc(candidates, func(a, b reviewAsset) int {
		return strings.Compare(a.Owner+"/"+a.Kind+"/"+a.Role+"/"+a.Name+"/"+a.Digest, b.Owner+"/"+b.Kind+"/"+b.Role+"/"+b.Name+"/"+b.Digest)
	})
	data, err := json.MarshalIndent(candidates, "", "  ")
	if err != nil {
		return "", "", "", err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	root := filepath.Join(base, "snapshots", digest)
	if err := publishReviewAssets(root, files); err != nil {
		return "", "", "", err
	}
	return string(data), root, digest, nil
}

func (e *Engine) attemptReviewAssets(ctx context.Context, runs []store.Run) ([]reviewAsset, error) {
	var err error
	var candidates []reviewAsset
	owner := int64(0)
	for _, run := range runs {
		if run.Stage != "implement" {
			continue
		}
		if owner == 0 {
			owner = run.ID
		}
		candidates, err = e.reviewAssetNotes(ctx, run, owner, candidates)
		if err != nil {
			return nil, err
		}
		lanes, err := e.deps.Store.LaneRuns(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		joined, err := e.joinedAssetLanes(ctx, run)
		if err != nil {
			return nil, err
		}
		for _, lane := range lanes {
			if !joined[lane.ID] {
				continue
			}
			candidates, err = e.reviewAssetNotes(ctx, lane, lane.ID, candidates)
			if err != nil {
				return nil, err
			}
		}
	}
	return candidates, nil
}

func (e *Engine) joinedAssetLanes(ctx context.Context, run store.Run) (map[int64]bool, error) {
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	joined := make(map[int64]bool)
	for _, event := range events {
		if event.Kind != agent.ToolResult {
			continue
		}
		var item struct {
			Name   string `json:"name"`
			Output string `json:"output"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &item); err != nil {
			return nil, err
		}
		if item.Name != "submit" && item.Name != "ask_user" {
			continue
		}
		for _, line := range strings.Split(item.Output, "\n") {
			var index int
			var id int64
			if _, err := fmt.Sscanf(line, "## lane %d run %d", &index, &id); err == nil && id > 0 {
				joined[id] = true
			}
		}
	}
	return joined, nil
}

func (e *Engine) reviewAssetNotes(ctx context.Context, run store.Run, owner int64, assets []reviewAsset) ([]reviewAsset, error) {
	events, err := e.deps.Store.Events(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, event := range events {
		if event.Kind != "note" {
			continue
		}
		var note struct {
			Asset *reviewAsset `json:"asset_candidate"`
		}
		if err := json.Unmarshal([]byte(event.Payload), &note); err != nil {
			return nil, err
		}
		if note.Asset == nil {
			continue
		}
		asset := *note.Asset
		if asset.Owner != strconv.FormatInt(owner, 10) || !reviewAssetValid(asset) {
			return nil, errors.New("invalid candidate note")
		}
		found := false
		for _, existing := range assets {
			if existing.Owner == asset.Owner && existing.Kind == asset.Kind && existing.Role == asset.Role && existing.Name == asset.Name && existing.Digest == asset.Digest {
				found = true
				break
			}
		}
		if !found {
			assets = append(assets, asset)
		}
	}
	return assets, nil
}

func (e *Engine) reviewAssetSnapshot(a *attemptState) (map[string][]byte, error) {
	if a.assetDigest == "" {
		if a.assetRoot != "" || a.assetManifest != "" {
			return nil, errors.New("incomplete asset snapshot")
		}
		return nil, nil
	}
	sum := sha256.Sum256([]byte(a.assetManifest))
	base := filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID, a.task.ID, fmt.Sprintf("a%d", a.task.Attempt), "snapshots", a.assetDigest)
	if fmt.Sprintf("%x", sum) != a.assetDigest || a.assetRoot != base {
		return nil, errors.New("asset snapshot identity mismatch")
	}
	var assets []reviewAsset
	if err := json.Unmarshal([]byte(a.assetManifest), &assets); err != nil || len(assets) == 0 {
		return nil, errors.New("invalid asset manifest")
	}
	if err := reviewAssetPath(base); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files, err := readReviewAssetFiles(root, assets)
	if err != nil {
		return nil, err
	}
	if err := matchReviewAssets(base, files); err != nil {
		return nil, err
	}
	return files, nil
}

func readReviewAssetFiles(root *os.Root, assets []reviewAsset) (map[string][]byte, error) {
	files := make(map[string][]byte)
	for _, asset := range assets {
		for _, file := range asset.Files {
			name := strings.TrimPrefix(file.Path, "{assets}/")
			if name == file.Path || !fs.ValidPath(name) || !strings.HasPrefix(name, "snapshot/") {
				return nil, errors.New("invalid snapshot path")
			}
			data, err := root.ReadFile(name)
			if err != nil {
				return nil, err
			}
			hash := sha256.Sum256(data)
			if fmt.Sprintf("%x", hash) != file.Digest {
				return nil, errors.New("snapshot file digest mismatch")
			}
			files[name] = data
		}
	}
	return files, nil
}

func (e *Engine) goalReviewAssets(ctx context.Context, a *attemptState) (string, string, error) {
	files := make(map[string][]byte)
	var text strings.Builder
	for _, merge := range a.goalMerges {
		task := merge.Task
		runs, err := e.deps.Store.Runs(ctx, ref(task), &task.Attempt)
		if err != nil {
			return "", "", err
		}
		item := &attemptState{task: task}
		if err := loadAssetCapture(item, runs); err != nil {
			return "", "", err
		}
		if err := e.reviewDecisions(ctx, item); err != nil {
			return "", "", err
		}
		if item.packet.Decisions != "" {
			fmt.Fprintf(&text, "\n# Decisions: %s\n\n%s\n", task.ID, item.packet.Decisions)
		}
		captured, err := e.reviewAssetSnapshot(item)
		if err != nil {
			return "", "", err
		}
		if len(captured) == 0 {
			continue
		}
		for name, data := range captured {
			files[path.Join(task.ID, name)] = data
		}
		manifest := strings.ReplaceAll(item.assetManifest, "{assets}/snapshot/", "{assets}/"+task.ID+"/snapshot/")
		fmt.Fprintf(&text, "\n# Asset manifest: %s\n\n%s\n", task.ID, manifest)
	}
	if len(files) == 0 {
		return text.String(), "", nil
	}
	sum := sha256.Sum256([]byte(text.String()))
	root := filepath.Join(e.deps.ProjectPath, ".theora", "agent-assets", a.task.GoalID, "goal-review", "snapshots", fmt.Sprintf("%x", sum))
	if err := publishReviewAssets(root, files); err != nil {
		return "", "", err
	}
	return text.String(), root, nil
}

func reviewAssetValid(a reviewAsset) bool {
	if !agent.AssetNameValid(a.Name) || len(a.Digest) != 64 {
		return false
	}
	if _, err := hex.DecodeString(a.Digest); err != nil || strings.ToLower(a.Digest) != a.Digest {
		return false
	}
	if a.Kind == "tool" {
		return a.Role == ""
	}
	return a.Kind == "skill" && slices.Contains([]string{"implementer", "reviewer", "cause", "maestro", "briefer", "curator", "designer", "retro", "checker", "librarian"}, a.Role)
}

func collectReviewAsset(base string, a *reviewAsset, output map[string][]byte) error {
	parts := []string{a.Owner, "tools", a.Name, a.Digest}
	if a.Kind == "skill" {
		parts = []string{a.Owner, "skills", a.Role, a.Name, a.Digest}
	}
	dir := filepath.Join(append([]string{base}, parts...)...)
	if err := reviewAssetPath(dir); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	files := map[string][]byte{}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("candidate contains a special file")
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		files[name] = data
		return nil
	})
	if err != nil {
		return err
	}
	if len(files) == 0 || agent.AssetDigest(files) != a.Digest {
		return fmt.Errorf("candidate digest mismatch: %s", dir)
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		rel := path.Join(append([]string{"snapshot"}, append(parts, name)...)...)
		sum := sha256.Sum256(files[name])
		a.Files = append(a.Files, reviewAssetFile{Path: "{assets}/" + rel, Digest: hex.EncodeToString(sum[:])})
		output[rel] = files[name]
	}
	return nil
}

func reviewAssetPath(name string) error {
	for current := filepath.Clean(name); ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("invalid asset path: %s", current)
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return nil
}

func publishReviewAssets(target string, files map[string][]byte) error {
	if err := reviewAssetPath(target); err != nil {
		return err
	}
	if _, err := os.Lstat(target); err == nil {
		return matchReviewAssets(target, files)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	if err := reviewAssetPath(parent); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name, data := range files {
		file := filepath.Join(stage, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(file, data, 0400); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, target); err != nil {
		if _, statErr := os.Lstat(target); statErr == nil {
			return matchReviewAssets(target, files)
		}
		return err
	}
	return nil
}

type assetContentMismatch struct{}

func (assetContentMismatch) Error() string { return "snapshot content differs" }

func matchReviewAssets(dir string, files map[string][]byte) error {
	if err := reviewAssetPath(dir); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	found := map[string][]byte{}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("snapshot contains a special file")
		}
		data, err := root.ReadFile(name)
		if err == nil {
			found[name] = data
		}
		return err
	})
	if err != nil {
		return err
	}
	if len(found) != len(files) || agent.AssetDigest(found) != agent.AssetDigest(files) {
		return assetContentMismatch{}
	}
	return nil
}
