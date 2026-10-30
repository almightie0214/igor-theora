package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAssetReview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newFixture(t, []graph.Task{{ID: "t1"}, {ID: "t2"}}, nil)
	a := laneAttempt(t, f)
	var mu sync.Mutex
	steps := [3]int{}
	f.provider.set("t1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		index := laneRequestIndex(req)
		mu.Lock()
		step := steps[index]
		steps[index]++
		mu.Unlock()
		if step < 2 {
			body := fmt.Sprintf("source-%d-version-%d", index, step)
			return response(toolCall("save_tool", map[string]any{"name": "check", "description": "check", "files": []map[string]string{{"path": "source.txt", "content": body}}}), toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": body}), toolCall("record_decision", map[string]any{"situation": fmt.Sprintf("decision-%d", index), "choice": "choice", "reason": "reason"})), nil
		}
		if index == 0 && step == 2 {
			return response(toolCall("delegate", map[string]any{"lanes": laneInputs()})), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "complete", "tests_run": []string{}})), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	manifest, root, digest, err := f.e.freezeAssets(f.ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	var assets []reviewAsset
	if err := json.Unmarshal([]byte(manifest), &assets); err != nil || len(assets) != 6 {
		t.Fatal(manifest, err)
	}
	checkReviewAssetFiles(t, root, assets)
	checkAssetLanePacket(t, f, a, manifest, root, digest)
	again, rootAgain, digestAgain, err := f.e.freezeAssets(f.ctx, a)
	if err != nil || again != manifest || rootAgain != root || digestAgain != digest {
		t.Fatal(again, rootAgain, digestAgain, err)
	}
	checkReviewAssetUpdate(t, f, a, digest)
	checkReviewAssetTamper(t, f, a, root, assets[0])
	for name, check := range map[string]func(*testing.T){
		"only": checkAssetOnlyReview, "changed": checkAssetChangedReview,
		"goal_fix": checkGoalFixAssets,
		"restart":  checkAssetRestart, "prior": checkAssetPriorChanged, "merged": checkAssetMergedPass,
		"line_candidate": func(t *testing.T) { checkAssetLineRestart(t, "candidate") },
		"line_merged":    func(t *testing.T) { checkAssetLineRestart(t, "merged") },
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			check(t)
		})
	}
	other := *a
	other.task.Attempt = 2
	if m, r, d, err := f.e.freezeAssets(f.ctx, &other); err != nil || m != "" || r != "" || d != "" {
		t.Fatal(m, r, d, err)
	}
}

func checkAssetLanePacket(t *testing.T, f *fixture, a *attemptState, manifest, root, digest string) {
	a.assetManifest, a.assetRoot, a.assetDigest = manifest, root, digest
	a.base, a.candidate = f.base, f.base
	if err := f.e.reviewPacket(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	a.packet.Role = "reviewer"
	packet := agent.BuildPacket(a.packet)
	for _, want := range []string{"decision-0", "decision-1", "decision-2", manifest} {
		if !strings.Contains(packet, want) {
			t.Fatalf("review packet missing %q: %s", want, packet)
		}
	}
}

func checkAssetOnlyReview(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": "outside git source"}), toolCall("record_decision", map[string]any{"situation": "need tool", "choice": "make skill", "reason": "shared work"})), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "candidate only", "tests_run": []string{}})), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			text := requestText(req)
			_, section, ok := strings.Cut(text, "# Asset manifest\n\n")
			if !ok || !strings.Contains(text, "need tool") || !strings.Contains(text, "make skill") {
				t.Errorf("review packet missing manifest or decision: %s", text)
				return codex.Response{}, fmt.Errorf("missing review evidence")
			}
			var assets []reviewAsset
			if err := json.NewDecoder(strings.NewReader(section)).Decode(&assets); err != nil || len(assets) != 1 || len(assets[0].Files) != 1 {
				return codex.Response{}, fmt.Errorf("invalid manifest %s: %v", section, err)
			}
			return response(toolCall("read_file", map[string]any{"path": assets[0].Files[0].Path})), nil
		}
		found := false
		for _, item := range req.Items {
			if item.Kind == "function_call_output" && strings.Contains(item.Output, "outside git source") {
				found = true
			}
		}
		if !found {
			t.Errorf("reviewer did not read candidate: %+v", req.Items)
			return codex.Response{}, fmt.Errorf("candidate not readable")
		}
		return passReview(), nil
	})
	f.until(func() bool { task := f.task("t1"); return task.Status == graph.Done || task.Status == graph.Blocked })
	task := f.task("t1")
	if task.Status != graph.Done || task.MergedCommit != f.base {
		t.Fatalf("candidate-only task: %+v base=%s log=%s", task, f.base, f.log.String())
	}
}

func checkAssetChangedReview(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0, 2:
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": fmt.Sprintf("version-%d", n)})), nil
		case 1:
			return response(toolCall("submit", map[string]any{"summary": "first", "tests_run": []string{}})), nil
		default:
			return response(toolCall("submit", map[string]any{"summary": "second", "tests_run": []string{}, "dispositions": []map[string]any{{"finding": 1, "action": "rejected", "reason": "reviewed choice"}}})), nil
		}
	})
	var first string
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		text := requestText(req)
		_, section, ok := strings.Cut(text, "# Asset manifest\n\n")
		if !ok {
			return codex.Response{}, fmt.Errorf("missing manifest")
		}
		var assets []reviewAsset
		if err := json.NewDecoder(strings.NewReader(section)).Decode(&assets); err != nil {
			return codex.Response{}, err
		}
		if n == 0 {
			first = assets[0].Digest
			return rejectReview(), nil
		}
		if len(assets) != 1 || assets[0].Digest == first || first == "" {
			return codex.Response{}, fmt.Errorf("changed candidates not reviewed: %+v", assets)
		}
		return passReview(1), nil
	})
	f.until(func() bool { task := f.task("t1"); return task.Status == graph.Done || task.Status == graph.Blocked })
	if task := f.task("t1"); task.Status != graph.Done || f.provider.count("t1/reviewer") != 2 {
		t.Fatalf("changed review: %+v log=%s", task, f.log.String())
	}
}

func checkAssetRestart(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": "restart bytes"}), toolCall("record_decision", map[string]any{"situation": "restart decision", "choice": "choice", "reason": "reason"})), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "saved", "tests_run": []string{}})), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "review interrupted"}), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	})
	f.e.deps.Limits.MaxTotalTokens = 1
	a.entry = "capture"
	err := f.e.roundStages(ctx, a)
	if err == nil {
		t.Fatal("review did not interrupt")
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	a, err = f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || a == nil {
		t.Fatalf("restart: %v", err)
	}
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		packet := requestText(req)
		if !strings.Contains(packet, "restart decision") || !strings.Contains(packet, "# Asset manifest") || !strings.Contains(packet, "review interrupted") {
			t.Errorf("restart evidence: %s", packet)
		}
		return passReview(), nil
	})
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
}

func checkAssetPriorChanged(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	_, a := seedTaskImplementRun(t, f, "t1")
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 || n == 2 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": fmt.Sprintf("prior-version-%d", n)})), nil
		}
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	f.provider.set("t1/reviewer", func(ctx context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(codex.Item{Kind: "message", Role: "assistant", Text: "old review context"}), nil
		}
		cancel()
		return codex.Response{}, ctx.Err()
	})
	a.entry = "capture"
	err := f.e.roundStages(ctx, a)
	if err == nil {
		t.Fatal("review did not interrupt")
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.e = New(f.e.deps)
	a, err = f.e.restartAttempt(f.ctx, f.task("t1"))
	if err != nil || a == nil || a.reviewPrior == nil {
		t.Fatalf("review continuation missing: %v", err)
	}
	prior, candidate, old := a.reviewPrior, a.candidate, a.assetDigest
	a.gitExpected = &taskGitState{Path: a.worktree, Branch: a.branch, Head: candidate}
	if err := f.e.stage(f.ctx, a, "implement", func() error { return f.e.implement(f.ctx, a) }); err != nil {
		t.Fatal(err)
	}
	err = f.e.stage(f.ctx, a, "capture", func() error { return f.e.captureForRound(f.ctx, a) })
	if err != nil || a.assetDigest == old || a.candidate != candidate {
		t.Fatalf("changed manifest fixture: %v", err)
	}
	a.reviewPrior, a.entry = prior, "review"
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		for _, item := range req.Items {
			if strings.Contains(item.Text, "old review context") {
				t.Error("changed manifest reused interrupted review")
			}
		}
		if !strings.Contains(requestText(req), a.assetManifest) {
			t.Error("new manifest missing from review request")
		}
		return passReview(), nil
	})
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
}

func checkAssetMergedPass(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	g := &mergedCheck{f: f, failures: map[int]gate.CommandResult{1: {Argv: []string{"fixture", "fail"}, ExitCode: 1}}}
	f.e.deps.Gate = g
	f.e.deps.Limits.MaxFixRounds = 2
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		switch n {
		case 0, 2:
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": fmt.Sprintf("merged-version-%d", n)})), nil
		case 1:
			return writeSubmit("t1.txt", "candidate\n"), nil
		default:
			return submitMergedFix(), nil
		}
	})
	var firstAsset string
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if n == 2 {
			if !strings.Contains(req.Items[len(req.Items)-1].Output, "merged-version-2") {
				return codex.Response{}, fmt.Errorf("new candidate was not read")
			}
			return passReview(), nil
		}
		_, section, ok := strings.Cut(requestText(req), "# Asset manifest\n\n")
		var assets []reviewAsset
		if !ok || json.NewDecoder(strings.NewReader(section)).Decode(&assets) != nil || len(assets) != 1 {
			return codex.Response{}, fmt.Errorf("unexpected manifest: %s", requestText(req))
		}
		if n == 0 {
			firstAsset = assets[0].Digest
			return passReview(), nil
		}
		for _, asset := range assets {
			if asset.Digest != firstAsset {
				return response(toolCall("read_file", map[string]any{"path": asset.Files[0].Path})), nil
			}
		}
		return codex.Response{}, fmt.Errorf("new candidate missing")
	})
	_, a := seedTaskImplementRun(t, f, "t1")
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	a.entry = "capture"
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	original, manifest := a.candidate, a.assetDigest
	a.mergedGateDue = true
	err := f.e.stage(f.ctx, a, "merge", func() error { return f.e.merge(f.ctx, a) })
	if failure(err) != graph.MergedGateFailed || a.mergedTree == nil {
		t.Fatalf("expected merged gate failure: %v %+v", err, a.mergedTree)
	}
	if err := f.e.closeStage(f.ctx, a, err, ""); err != nil {
		t.Fatal(err)
	}
	f.e.continueMergedRound(a)
	if a.base != a.mergedTree.PreviousBase || a.mergedTree.PreviousCandidate != original {
		t.Fatal("fixture did not retain candidate gate inputs")
	}
	if err := f.e.roundStages(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	if a.assetDigest == manifest || f.provider.count("t1/reviewer") != 3 {
		t.Fatalf("changed asset reused PASS: digest=%s reviewers=%d", a.assetDigest, f.provider.count("t1/reviewer"))
	}
}

func checkAssetLineRestart(t *testing.T, stage string) {
	f, _ := newLineFixture(t, oneTask())
	measure := f.e.deps.MeasureLines
	if stage == "merged" {
		f.e.deps.MeasureLines = func(root string) (LineBudget, error) {
			value, err := measure(root)
			value.SQLiteTables = 5
			if filepath.Base(root) == "integration" {
				value.SQLiteTables = 6
			}
			return value, err
		}
	}
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "draft", "description": "test", "body": "line grant bytes"})), nil
		}
		return writeSubmit("t1.txt", "candidate\n"), nil
	})
	f.provider.set("t1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if stage == "merged" && n == 0 {
			f.moveMain(f.commit(map[string]string{"external.txt": "moved\n"}))
		}
		if n%2 == 0 {
			_, section, ok := strings.Cut(requestText(req), "# Asset manifest\n\n")
			var assets []reviewAsset
			if !ok || json.NewDecoder(strings.NewReader(section)).Decode(&assets) != nil || len(assets) != 1 {
				return codex.Response{}, fmt.Errorf("manifest missing from review: %s", requestText(req))
			}
			return response(toolCall("read_file", map[string]any{"path": assets[0].Files[0].Path})), nil
		}
		if !strings.Contains(req.Items[len(req.Items)-1].Output, "line grant bytes") {
			return codex.Response{}, fmt.Errorf("snapshot unavailable: %+v", req.Items)
		}
		return passReview(), nil
	})
	waitLineBlocked(t, f)
	f.waitJobs()
	captures := runsAt(f.runs("t1"), "capture")
	var before attemptState
	if err := loadAssetCapture(&before, captures); err != nil || before.assetDigest == "" {
		t.Fatalf("capture asset missing: %+v %v", captures, err)
	}
	approveLines(t, f, "t1", "human")
	a, err := f.e.grantedLinesEntry(f.ctx, f.task("t1"))
	if err != nil || a == nil || a.assetDigest != before.assetDigest || a.assetManifest != before.assetManifest || a.assetRoot != before.assetRoot {
		t.Fatalf("%s grant lost snapshot: before=%+v after=%+v err=%v", stage, before, a, err)
	}
	f.done()
	if stage == "candidate" && f.provider.count("t1/reviewer") != 2 {
		t.Fatal("resumed candidate was not independently read")
	}
}

func checkReviewAssetFiles(t *testing.T, root string, assets []reviewAsset) {
	for i, asset := range assets {
		if (asset.Kind == "tool" && (asset.Name != "check" || len(asset.Files) != 2)) || (asset.Kind == "skill" && (asset.Name != "draft" || len(asset.Files) != 1)) {
			t.Fatal(asset)
		}
		for _, file := range asset.Files {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(file.Path, "{assets}/"))))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(file.Path, "/tool.json") && (!strings.Contains(string(data), "source-") || !strings.Contains(string(data), "version-1")) {
				t.Fatalf("asset %d: %s", i, data)
			}
		}
	}
}

func checkReviewAssetUpdate(t *testing.T, f *fixture, a *attemptState, previous string) {
	step := 0
	f.provider.set("t1/implementer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		step++
		if step == 1 {
			return response(toolCall("save_tool", map[string]any{"name": "check", "description": "check", "files": []map[string]string{{"path": "source.txt", "content": "changed"}}})), nil
		}
		return response(toolCall("submit", map[string]any{"summary": "changed", "tests_run": []string{}})), nil
	})
	if err := f.e.implement(f.ctx, a); err != nil {
		t.Fatal(err)
	}
	manifest, _, digest, err := f.e.freezeAssets(f.ctx, a)
	if err != nil || digest == previous || !strings.Contains(manifest, "source.txt") {
		t.Fatal(manifest, digest, err)
	}
}

func checkReviewAssetTamper(t *testing.T, f *fixture, a *attemptState, root string, first reviewAsset) {
	file := filepath.Join(f.dir, ".theora", "agent-assets", "g1", "t1", "a1", first.Owner, "skills", first.Role, first.Name, first.Digest, first.Name+".md")
	if err := os.WriteFile(file, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.e.freezeAssets(f.ctx, a); err == nil {
		t.Fatal("tampered candidate was accepted")
	}
	for _, entry := range first.Files {
		if strings.HasSuffix(entry.Path, "/"+first.Name+".md") {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(entry.Path, "{assets}/"))))
			if err != nil || string(data) == "tampered" {
				t.Fatal(string(data), err)
			}
		}
	}
}
