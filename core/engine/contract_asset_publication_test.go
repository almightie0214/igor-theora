package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
)

func TestAssetPublication(t *testing.T) {
	t.Run("published", checkAssetPublished)
	t.Run("before_done", checkAssetBeforeDone)
	t.Run("pending_reset_and_tamper", checkAssetPendingReset)
	t.Run("project_collision", checkAssetProjectCollision)
	t.Run("compare", checkAssetComparePublication)
	t.Run("partial", checkAssetPartial)
	t.Run("rejected", checkAssetRejected)
	t.Run("revised", checkAssetRevised)
	t.Run("stopped", checkAssetStopped)
}

func checkAssetPublished(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetPublished)
}

func bubbleCheckAssetPublished(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newFixture(t, oneTask(), nil)
	target := filepath.Join(home, ".theora", "skills", "implementer", "publish-test.md")
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "publish-test", "description": "publication", "body": "reviewed bytes"})), nil
		}
		return writeSubmit("t1.txt", "candidate"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("candidate exposed before review: %v", err)
		}
		return passReview(), nil
	})
	f.done()
	assertAssetResults(t, f, []string{"published"})
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "---\ndescription: publication\n---\nreviewed bytes" {
		t.Fatalf("published bytes: %q %v", data, err)
	}
	if err := f.e.publishAssets(f.ctx); err != nil {
		t.Fatal(err)
	}
	assertAssetResults(t, f, []string{"published"})
	again, err := os.ReadFile(target)
	if err != nil || string(again) != string(data) {
		t.Fatalf("repeated publication: %q %v", again, err)
	}
}

func assertAssetResults(t *testing.T, f *fixture, want []string) {
	var statuses []string
	var request *assetRequest
	for _, run := range f.runs("T-1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var note struct {
				Request *assetRequest `json:"asset_request"`
				Result  *assetResult  `json:"asset_result"`
			}
			if event.Kind != "note" || json.Unmarshal([]byte(event.Payload), &note) != nil {
				continue
			}
			if note.Request != nil {
				request = note.Request
			}
			if note.Result != nil {
				if request == nil || note.Result.Index != len(statuses) {
					t.Fatalf("unexpected result: %+v request=%+v", note.Result, request)
				}
				statuses = append(statuses, note.Result.Status)
			}
		}
	}
	if !reflect.DeepEqual(statuses, want) {
		t.Fatalf("asset results: %v, want %v", statuses, want)
	}
	if len(statuses) != 0 {
		assertAssetReviewTarget(t, f, request)
	}
}

func assertAssetReviewTarget(t *testing.T, f *fixture, request *assetRequest) {
	a := &attemptState{task: f.task("T-1")}
	if err := loadAssetCapture(a, f.runs("T-1")); err != nil {
		t.Fatal(err)
	}
	if request == nil || request.Manifest != a.assetManifest || request.Digest != a.assetDigest || request.Root != a.assetRoot {
		t.Fatalf("result request differs from capture: %+v", request)
	}
	passed, err := f.e.assetReviewPassed(f.ctx, a, request.Candidate)
	if err != nil || !passed || request.Commit != a.task.MergedCommit {
		t.Fatalf("result request lacks reviewed done target: %+v %v", request, err)
	}
}

func assertPendingAssets(t *testing.T, f *fixture, want int) {
	items, err := f.db.PendingAssetRequests(f.ctx)
	if err != nil || len(items) != want {
		t.Fatalf("pending assets: %+v, want %d: %v", items, want, err)
	}
}

func publicationScript(body string) script {
	return func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "shared", "description": "publication", "body": body})), nil
		}
		return writeSubmit("t1.txt", "candidate"), nil
	}
}

func checkAssetBeforeDone(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetBeforeDone)
}

func bubbleCheckAssetBeforeDone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", publicationScript("not yet done"))
	task, a := seedTaskImplementRun(t, f, "T-1")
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
	review := runsAt(f.runs("T-1"), "review")
	if err := f.e.requestAssets(f.ctx, task, review[len(review)-1].ID, a.candidate); err != nil {
		t.Fatal(err)
	}
	pendingAssetRequest(t, f)
	clearSelection(t, f)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.task("T-1").Status == graph.Done {
		t.Fatal("reset completed fixture before check")
	}
	f.tick()
	if f.task("T-1").Status == graph.Done {
		t.Fatal("fixture unexpectedly completed")
	}
	assertPendingAssets(t, f, 0)
	assertAssetResults(t, f, nil)
	target := filepath.Join(os.Getenv("HOME"), ".theora", "skills", "implementer", "shared.md")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("published before durable done: %v", err)
	}
}

func checkAssetPendingReset(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetPendingReset)
}

func bubbleCheckAssetPendingReset(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	home := filepath.Join(os.Getenv("HOME"), ".theora")
	parent := filepath.Join(home, "skills", "implementer")
	if err := os.MkdirAll(filepath.Dir(parent), 0700); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", publicationScript("pending bytes"))
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if err := os.WriteFile(parent, []byte("block"), 0600); err != nil {
			return codex.Response{}, err
		}
		return passReview(), nil
	})
	f.done()
	task := f.task("T-1")
	if task.Status != graph.Done {
		t.Fatal(task)
	}
	req := pendingAssetRequest(t, f)
	assertPendingAssets(t, f, 1)
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	checkPendingSnapshot(t, f, req, parent)
}

func pendingAssetRequest(t *testing.T, f *fixture) assetRequest {
	var req assetRequest
	var results int
	for _, run := range f.runs("T-1") {
		events, err := f.db.Events(f.ctx, run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var note struct {
				Request *assetRequest `json:"asset_request"`
				Result  *assetResult  `json:"asset_result"`
			}
			if json.Unmarshal([]byte(event.Payload), &note) == nil {
				if note.Request != nil {
					req = *note.Request
				}
				if note.Result != nil {
					results++
				}
			}
		}
	}
	if req.Digest == "" || results != 0 {
		t.Fatalf("pending request: %+v results=%d", req, results)
	}
	return req
}

func checkPendingSnapshot(t *testing.T, f *fixture, req assetRequest, parent string) {
	var assets []reviewAsset
	if err := json.Unmarshal([]byte(req.Manifest), &assets); err != nil || len(assets) != 1 {
		t.Fatal(err, assets)
	}
	name := strings.TrimPrefix(assets[0].Files[0].Path, "{assets}/")
	file := filepath.Join(req.Root, filepath.FromSlash(name))
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	f.e.reset = false
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(parent, "shared.md")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("tampered snapshot published: %v", err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	checkAssetRenameReset(t, f, req, parent, target, data)
}

func checkAssetRenameReset(t *testing.T, f *fixture, req assetRequest, parent, target string, data []byte) {
	// Simulate rename succeeding before its result note was recorded.
	if err := os.MkdirAll(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
	f.e.reset = false
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != string(data) {
		t.Fatalf("reset: %q %v", got, err)
	}
	assertAssetResults(t, f, []string{"published"})
	assertPendingAssets(t, f, 0)
	if err := os.RemoveAll(req.Root); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(filepath.Dir(filepath.Dir(parent)), "assets.lock")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal(err)
	}
	warnings := strings.Count(f.log.String(), "asset publication pending")
	f.tick()
	assertAssetResults(t, f, []string{"published"})
	if strings.Count(f.log.String(), "asset publication pending") != warnings {
		t.Fatal("consumed snapshot was read again", f.log.String())
	}
}

func checkAssetProjectCollision(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetProjectCollision)
}

func bubbleCheckAssetProjectCollision(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	first := newFixture(t, oneTask(), nil)
	first.provider.set("T-1/implementer", publicationScript("first project"))
	first.done()
	target := filepath.Join(os.Getenv("HOME"), ".theora", "skills", "implementer", "shared.md")
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	second := newFixture(t, oneTask(), nil)
	second.provider.set("T-1/implementer", publicationScript("second project"))
	second.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if err := os.WriteFile(target, before, 0600); err != nil {
			return codex.Response{}, err
		}
		return passReview(), nil
	})
	second.done()
	after, err := os.ReadFile(target)
	if err != nil || string(after) != string(before) {
		t.Fatalf("collision overwrote: %q %v", after, err)
	}
	assertAssetResults(t, first, []string{"published"})
	assertAssetResults(t, second, []string{"conflict"})
	assertPendingAssets(t, second, 0)
	second.tick()
	assertAssetResults(t, second, []string{"conflict"})
	if !strings.Contains(second.log.String(), "asset publication conflict") {
		t.Fatal(second.log.String())
	}
}

func checkAssetPartial(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetPartial)
}

func bubbleCheckAssetPartial(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	home := filepath.Join(os.Getenv("HOME"), ".theora")
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 {
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "first", "description": "first", "body": "skill bytes"}), toolCall("save_tool", map[string]any{"name": "second", "description": "second", "files": []map[string]string{{"path": "source.txt", "content": "tool bytes"}}})), nil
		}
		return writeSubmit("t1.txt", "candidate"), nil
	})
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) {
		if err := os.MkdirAll(home, 0700); err != nil {
			return codex.Response{}, err
		}
		return passReview(), os.WriteFile(filepath.Join(home, "tools"), []byte("block"), 0600)
	})
	f.done()
	skill := filepath.Join(home, "skills", "implementer", "first.md")
	if data, err := os.ReadFile(skill); err != nil || !strings.Contains(string(data), "skill bytes") {
		t.Fatalf("first publication: %q %v", data, err)
	}
	assertAssetResults(t, f, []string{"published"})
	assertPendingAssets(t, f, 1)
	if err := os.Remove(filepath.Join(home, "tools")); err != nil {
		t.Fatal(err)
	}
	f.tick()
	data, err := os.ReadFile(filepath.Join(home, "tools", "second", "source.txt"))
	if err != nil || string(data) != "tool bytes" {
		t.Fatalf("pending tool: %q %v", data, err)
	}
	assertAssetResults(t, f, []string{"published", "published"})
	assertPendingAssets(t, f, 0)
	f.tick()
	assertAssetResults(t, f, []string{"published", "published"})
}

func checkAssetRejected(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetRejected)
}

func bubbleCheckAssetRejected(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	f := newFixture(t, oneTask(), nil)
	prepareAttemptChoices(t, f)

	f.provider.set("T-1/implementer", publicationScript("rejected bytes"))
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, _ int) (codex.Response, error) { return rejectReview(), nil })
	f.until(func() bool {
		reviews := runsAt(f.runs("T-1"), "review")
		return len(reviews) != 0 && reviews[0].Failure == graph.ReviewRejected && !reviews[0].FinishedAt.IsZero()
	})
	target := filepath.Join(os.Getenv("HOME"), ".theora", "skills", "implementer", "shared.md")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("rejected asset exposed: %v", err)
	}
}

func checkAssetRevised(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetRevised)
}

func bubbleCheckAssetRevised(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n == 0 || n == 2 {
			body := "rejected bytes"
			if n == 2 {
				body = "final bytes"
			}
			return response(toolCall("save_skill", map[string]any{"role": "implementer", "name": "revised", "description": "revision", "body": body}), toolCall("save_tool", map[string]any{"name": "revised", "description": "revision", "files": []map[string]string{{"path": "source.txt", "content": body}}})), nil
		}
		args := map[string]any{"summary": "revised assets", "tests_run": []string{}}
		if n > 1 {
			args["dispositions"] = []map[string]any{{"finding": 1, "action": "rejected", "reason": "revised assets for independent review"}}
		}
		return response(toolCall("submit", args)), nil
	})
	var snapshots [2]*attemptState
	f.provider.set("T-1/reviewer", func(_ context.Context, _ codex.Request, n int) (codex.Response, error) {
		if n > 1 {
			return codex.Response{}, fmt.Errorf("unexpected review %d", n)
		}
		a := &attemptState{task: f.task("T-1")}
		if err := loadAssetCapture(a, f.runs("T-1")); err != nil {
			return codex.Response{}, err
		}
		var assets []reviewAsset
		if err := json.Unmarshal([]byte(a.assetManifest), &assets); err != nil || len(assets) != 2 {
			return codex.Response{}, fmt.Errorf("current manifest: %s %v", a.assetManifest, err)
		}
		snapshots[n] = a
		if n == 0 {
			return rejectReview(), nil
		}
		if a.assetDigest == snapshots[0].assetDigest {
			return codex.Response{}, fmt.Errorf("revised assets reused old manifest")
		}
		return passReview(1), nil
	})
	f.until(func() bool { task := f.task("T-1"); return task.Status == graph.Done || task.Status == graph.Blocked })
	if f.task("T-1").Status != graph.Done || snapshots[0] == nil || snapshots[1] == nil {
		t.Fatalf("revision not completed: %+v %s", f.task("T-1"), f.log.String())
	}
	assertAssetResults(t, f, []string{"published", "published"})
	for path, want := range map[string]string{
		filepath.Join(home, ".theora", "skills", "implementer", "revised.md"): "---\ndescription: revision\n---\nfinal bytes",
		filepath.Join(home, ".theora", "tools", "revised", "source.txt"):      "final bytes",
	} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("published revision: %q want %q err=%v", data, want, err)
		}
	}
	for index, a := range snapshots {
		files, err := f.e.reviewAssetSnapshot(a)
		if err != nil {
			t.Fatal(err)
		}
		want := "rejected bytes"
		if index == 1 {
			want = "final bytes"
		}
		for name, data := range files {
			if !strings.HasSuffix(name, "/tool.json") && !strings.HasSuffix(string(data), want) {
				t.Fatalf("snapshot %d changed: %s %q", index, name, data)
			}
		}
	}
}

func checkAssetStopped(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetStopped)
}

func bubbleCheckAssetStopped(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	f := newFixture(t, oneTask(), nil)
	f.provider.set("T-1/implementer", publicationScript("stopped bytes"))
	entered := make(chan struct{})
	f.provider.set("T-1/reviewer", func(ctx context.Context, _ codex.Request, _ int) (codex.Response, error) {
		close(entered)
		<-ctx.Done()
		return codex.Response{}, ctx.Err()
	})
	clearSelection(t, f)
	selectExecution(t, f, "task", "start", "G-1/T-1")
	f.tick()
	awaitSignal(t, f.waitCtx, entered)
	selectExecution(t, f, "task", "stop", "G-1/T-1")
	f.until(func() bool { return f.task("T-1").Status == graph.Paused })
	target := filepath.Join(os.Getenv("HOME"), ".theora", "skills", "implementer", "shared.md")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("stopped asset exposed: %v", err)
	}
}

func checkAssetComparePublication(t *testing.T) {
	synctest.Test(t, bubbleCheckAssetComparePublication)
}

func bubbleCheckAssetComparePublication(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	f := newCompareFixture(t, "T-1")
	f.provider.set("T-1/arm-a", publicationScript("comparison bytes"))
	f.done()
	target := filepath.Join(os.Getenv("HOME"), ".theora", "skills", "implementer", "shared.md")
	data, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(data), "comparison bytes") {
		t.Fatal(target, string(data), err, f.log.String())
	}
	if task := f.task("T-1"); task.MergedCommit == "" || task.Status != graph.Done {
		t.Fatal(task)
	}
}
