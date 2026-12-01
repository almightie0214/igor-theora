package engine

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/almightie0214/igor-theora/core/agent"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func TestBrowserRoles(t *testing.T) {
	t.Parallel()
	for _, external := range []bool{false, true} {
		for _, tc := range []struct {
			role, stage                   string
			access, command, done, noTask bool
		}{
			{role: "implementer", stage: "implement", access: true, command: true},
			{role: "reviewer", stage: "review", access: true, command: true},
			{role: "reviewer", stage: "goal_review", access: true, command: true},
			{role: "advisor", stage: "advisor", access: true},
			{role: "cause", stage: "cause", access: true},
			{role: "reviewer", stage: "design_review"},
			{role: "reviewer", stage: "grade", done: true},
			{role: "implementer", stage: "implement", noTask: true},
			{role: "retro", stage: "retro"},
			{role: "librarian", stage: "wiki"},
			{role: "retro", stage: "curate"},
		} {
			name := fmt.Sprintf("external=%t/%s/%s/done=%t/noTask=%t", external, tc.role, tc.stage, tc.done, tc.noTask)
			t.Run(name, parallelFixtureBubble(func(t *testing.T) {
				f := newFixture(t, oneTask(), nil)
				project := f.dir
				if external {
					project = t.TempDir() // No Theora documents, module or project settings.
				}
				f.e.deps.ProjectPath, f.e.deps.TheoraRules = project, !external
				a := f.e.newAttempt(f.task("T-1"), nil)
				a.stage = tc.stage
				if tc.done {
					a.task.Status = graph.Done
				}
				if tc.noTask {
					a.task.ID = ""
				}
				spec := f.e.roleSpec(f.ctx, a, tc.role, f.e.settings())
				if (spec.Browser != nil) != tc.access || (spec.Look != nil) != tc.access {
					t.Fatalf("role binding: browser=%+v look=%t", spec.Browser, spec.Look != nil)
				}
				if tc.access {
					requireBrowserAccess(t, spec, project, tc.command)
				}
				requireWebCacheAbsent(t, filepath.Join(project, ".theora", "browser"))
			}))
		}
	}
	for _, tc := range []struct {
		name  string
		check func(*testing.T)
	}{
		{"look sharing and lane identity", checkBrowserLookSharing},
		{"look rejected inputs", checkBrowserLookRejected},
		{"look delivered to reviewer", checkBrowserLookRequest},
		{"cache preparation failure", checkBrowserCacheFailure},
		{"reset profiles", checkBrowserProfilesReset},
		{"reset absent", checkBrowserProfilesAbsent},
		{"done removes look", checkBrowserLookDone},
	} {
		t.Run(tc.name, parallelFixtureBubble(tc.check))
	}
}

func requireBrowserAccess(t *testing.T, spec agent.Spec, project string, command bool) {
	t.Helper()
	if spec.Browser == nil || spec.Look == nil {
		t.Fatal("missing Task browser or look")
	}
	if spec.Browser.Root != filepath.Join(project, ".theora", "browser") || spec.Browser.CommandServe != command {
		t.Fatalf("browser binding: %+v", spec.Browser)
	}
	if spec.Browser.Launch != nil || spec.Browser.Start != nil {
		t.Fatal("production browser must use default launch and serve")
	}
}

func browserRoleImage(t *testing.T, red uint8) codex.Image {
	t.Helper()
	pixels := image.NewRGBA(image.Rect(0, 0, 2, 2))
	pixels.SetRGBA(0, 0, color.RGBA{R: red, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, pixels); err != nil {
		t.Fatal(err)
	}
	return codex.Image{Mime: "image/png", Data: out.Bytes()}
}

func saveBrowserRoleImage(t *testing.T, ctx context.Context, spec agent.Spec, image codex.Image, index int) string {
	t.Helper()
	name, got, err := spec.Look(ctx, agent.LookRequest{Image: &image})
	want := fmt.Sprintf("r%s-%d.png", spec.RunID, index)
	if err != nil || name != want || got.Mime != image.Mime || !bytes.Equal(got.Data, image.Data) {
		t.Fatalf("save image: name=%q want=%q image=%+v err=%v", name, want, got, err)
	}
	return name
}

func checkBrowserLookSharing(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	parent := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	parentImage, laneImage := browserRoleImage(t, 1), browserRoleImage(t, 2)
	first := saveBrowserRoleImage(t, f.ctx, parent, parentImage, 1)
	saveBrowserRoleImage(t, f.ctx, parent, parentImage, 2)
	id, err := f.db.StartRun(f.ctx, store.Run{GoalID: store.LanesGoal, TaskID: store.LanesTask, ParentRun: a.runID, Stage: "implement", Attempt: 1, StartedAt: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	lane := f.e.laneSpec(f.ctx, a, &laneState{index: 1, runID: id, paths: []string{"t1.txt"}}, []agent.Lane{{Paths: []string{"t1.txt"}, Brief: "Implement task"}}, f.e.settings())
	requireBrowserAccess(t, lane, f.dir, true)
	if lane.Browser == parent.Browser {
		t.Fatal("lane shares parent's browser session")
	}
	second := saveBrowserRoleImage(t, f.ctx, lane, laneImage, 1)
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "review"); err != nil {
		t.Fatal(err)
	}
	reviewer := f.e.roleSpec(f.ctx, a, "reviewer", f.e.settings())
	for name, want := range map[string]codex.Image{first: parentImage, second: laneImage} {
		data, err := os.ReadFile(filepath.Join(WebCacheDir(f.dir, "G-1", "T-1"), "look", name))
		if err != nil || !bytes.Equal(data, want.Data) {
			t.Fatalf("stored evidence %s: %v", name, err)
		}
		gotName, got, err := reviewer.Look(f.ctx, agent.LookRequest{Evidence: name})
		if err != nil || gotName != name || !bytes.Equal(got.Data, want.Data) {
			t.Fatalf("shared evidence %s: %s %+v %v", name, gotName, got, err)
		}
	}
	other := *a
	other.task.ID = "other-task"
	spec := f.e.roleSpec(f.ctx, &other, "reviewer", f.e.settings())
	if _, _, err := spec.Look(f.ctx, agent.LookRequest{Evidence: first}); err == nil {
		t.Fatal("look crossed Task boundary")
	}
}

func checkBrowserLookRejected(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := f.e.newAttempt(f.task("T-1"), nil)
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	image := browserRoleImage(t, 1)
	for _, args := range []agent.LookRequest{
		{}, {Evidence: "look-1.png"}, {Evidence: "../r1-1.png"}, {Evidence: "r1-1.png/extra"},
		{Evidence: "r999-1.png"}, {Path: "capture.png"}, {URL: "http://example.org/"},
		{Image: &image, Evidence: "r1-1.png"},
		{Image: &codex.Image{Mime: "image/png", Data: []byte("invalid PNG")}},
		{Image: &codex.Image{Mime: "image/gif", Data: image.Data}},
	} {
		if _, _, err := spec.Look(f.ctx, args); err == nil {
			t.Errorf("accepted invalid look request: %+v", args)
		}
	}
	requireWebCacheAbsent(t, filepath.Join(spec.Web.Cache, "look"))
	name := saveBrowserRoleImage(t, f.ctx, spec, image, 1)
	if err := os.WriteFile(filepath.Join(spec.Web.Cache, "look", name), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := spec.Look(f.ctx, agent.LookRequest{Evidence: name}); err == nil {
		t.Fatal("opened invalid stored image")
	}
	if err := f.e.removeTaskWebCache("G-1", "T-1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := spec.Look(f.ctx, agent.LookRequest{Image: &image}); err == nil {
		t.Fatal("recreated a removed Task cache")
	}
	requireWebCacheAbsent(t, spec.Web.Cache)
}

func browserRequestTool(req codex.Request, name string) bool {
	for _, tool := range req.Tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func checkBrowserLookRequest(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	image := browserRoleImage(t, 1)
	parent := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	name := saveBrowserRoleImage(t, f.ctx, parent, image, 1)
	// Use a separately constructed run Spec, not the saving callback.
	if err := f.e.closeStage(f.ctx, a, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.e.openStage(f.ctx, a, "review"); err != nil {
		t.Fatal(err)
	}
	spec := f.e.roleSpec(f.ctx, a, "reviewer", f.e.settings())
	f.provider.set("T-1/reviewer", func(_ context.Context, req codex.Request, n int) (codex.Response, error) {
		if !browserRequestTool(req, "browser") || !browserRequestTool(req, "look") {
			t.Error("reviewer provider request lacks browser or look")
		}
		if n == 0 {
			return response(toolCall("look", map[string]any{"evidence": name})), nil
		}
		found := false
		for _, item := range req.Items {
			if len(item.Images) == 1 && bytes.Equal(item.Images[0].Data, image.Data) {
				found = true
			}
		}
		if !found {
			t.Error("look image missing from actual provider request")
		}
		return passReview(), nil
	})
	result, err := agent.Run(f.ctx, spec)
	if err != nil || result.Review == nil || f.provider.count("T-1/reviewer") != 2 {
		t.Fatalf("reviewer look run: %+v %v", result, err)
	}
}

func checkBrowserCacheFailure(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := laneAttempt(t, f)
	if err := os.RemoveAll(WebCacheDir(f.dir, "G-1", "T-1")); err != nil {
		t.Fatal(err)
	}
	f.write(filepath.Join(".theora", "web", "G-1", "T-1"), "not a directory")
	for _, spec := range []agent.Spec{
		f.e.roleSpec(f.ctx, a, "implementer", f.e.settings()),
		f.e.laneSpec(f.ctx, a, &laneState{index: 1, runID: a.runID + 1}, []agent.Lane{{Brief: "Implement task"}}, f.e.settings()),
	} {
		if spec.Browser != nil || spec.Look != nil {
			t.Fatal("cache failure exposed Task browser or look")
		}
	}
}

func checkBrowserProfilesReset(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	dir := filepath.Join(f.dir, ".theora", "browser")
	f.write(filepath.Join(".theora", "browser", "run-stale", "profile"), "stale profile")
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	requireWebCacheAbsent(t, dir)
	f.write(filepath.Join(".theora", "browser", "run-live", "profile"), "live profile")
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "run-live", "profile")); err != nil {
		t.Fatal("reset repeated profile cleanup", err)
	}
}

func checkBrowserProfilesAbsent(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	if err := f.e.Reset(f.ctx); err != nil {
		t.Fatal(err)
	}
	requireWebCacheAbsent(t, filepath.Join(f.dir, ".theora", "browser"))
}

func checkBrowserLookDone(t *testing.T) {
	f := newFixture(t, oneTask(), nil)
	a := f.e.newAttempt(f.task("T-1"), nil)
	spec := f.e.roleSpec(f.ctx, a, "implementer", f.e.settings())
	saveBrowserRoleImage(t, f.ctx, spec, browserRoleImage(t, 1), 1)
	f.provider.set("T-1/implementer", func(_ context.Context, req codex.Request, _ int) (codex.Response, error) {
		if !browserRequestTool(req, "browser") || !browserRequestTool(req, "look") {
			t.Error("implementer provider request lacks browser or look")
		}
		return writeSubmit("t1.txt", "implemented\n"), nil
	})
	f.done()
	requireWebCacheAbsent(t, spec.Web.Cache)
	requireWebCacheAbsent(t, filepath.Join(spec.Web.Cache, "look"))
	requireWebCacheAbsent(t, spec.Browser.Root)
}

type browserTestProcess struct {
	done   chan struct{}
	once   sync.Once
	server *memoryServer
}

func (s *browserTestProcess) Done() <-chan struct{} { return s.done }
func (s *browserTestProcess) Stop() error {
	s.once.Do(func() {
		if s.server != nil {
			_ = s.server.Close()
		}
		close(s.done)
	})
	return nil
}
