package taskloop_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// Leave the harness inside WriteFile, after the first tool's snapshot.
type interruptedWriter struct{ worker }

func (w interruptedWriter) WriteFile(name string, data []byte) error {
	if err := w.worker.WriteFile(name, data); err != nil {
		return err
	}
	if name == "partial" {
		fmt.Println("inside write")
		// The parent keeps stdin open until it kills this harness.
		var b [1]byte
		_, err := os.Stdin.Read(b[:])
		return err
	}
	return nil
}

// A background command still running when the harness dies.
func (w interruptedWriter) Background(sandbox.Command) (uint64, error) { return 7, nil }
func (w interruptedWriter) Status(uint64) (sandbox.Result, bool, error) {
	return sandbox.Result{}, false, nil
}

func thinking(input int) codex.Response {
	r := reply(codex.Item{Kind: "message", Role: "assistant", Text: "still thinking"})
	r.Usage = codex.Usage{Input: input, Output: 1}
	return r
}

func crashChild(t *testing.T, id string) {
	home := os.Getenv("THEORA_HOME")
	profile, err := config.Profile()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	first, second := spawn("continue this piece"), spawn("idle piece")
	first.CallID, second.CallID = "first", "second"
	c := &script{turns: []codex.Response{reply(first, second, call("wait"))}}
	kept, partial, img := write("kept", "snapshot"), write("partial", "half"), tool("read", map[string]string{"path": "pic.png"})
	kept.CallID, partial.CallID, img.CallID = "kept", "partial", "img"
	var idle, memos int
	i := &script{window: 100}
	i.answer = func(ctx context.Context, r codex.Request) (codex.Response, error) {
		switch {
		case isMemo(r):
			// The first memo compacts the idle piece; the next is still
			// pending when the harness dies.
			if memos++; memos == 1 {
				return reply(memoItem("before crash", nil)), nil
			}
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		case strings.Contains(messages(r), "idle piece"):
			switch idle++; idle {
			case 1:
				r := reply(write("idle-note", "remember-this"))
				r.Usage.Input = 10
				return r, nil
			case 2:
				r := reply(tool("read", map[string]string{"path": "base"}))
				r.Usage.Input = 81
				return r, nil
			case 3, 4:
				// Two replies without tools near the limit start a memo.
				return thinking(65), nil
			}
			data, err := json.Marshal(r.Items)
			if err == nil {
				err = os.WriteFile(filepath.Join(home, "crash-request.json"), data, 0600)
			}
			if err != nil {
				return codex.Response{}, err
			}
			fmt.Println("inside request")
			<-ctx.Done()
			return codex.Response{}, ctx.Err()
		case output(r, "shell") == "":
			return reply(codex.Item{Kind: "function_call", CallID: "shell", Name: "shell", Arguments: `{"command":"echo background","background":true}`}), nil
		}
		return reply(img, kept, partial), nil
	}
	o := options{t: t, Orchestrator: c, Implementer: i, Reviewer: i}
	o.Options = taskloop.Options{Home: home, Profile: profile, Store: db,
		StartWorker: func(_ context.Context, _ string, dir string, _ sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
			return interruptedWriter{worker{dir: dir, cache: env.Cache}}, nil
		}}
	res, err := run(t.Context(), id, o)
	t.Fatalf("child returned %+v %v", res, err)
}

func startCrashChild(t *testing.T, id string, o options) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestResumeCrashedHarness$")
	cmd.Env = append(os.Environ(), "THEORA_CRASH_TEST_TASK="+id, "THEORA_HOME="+o.Home, "USERPROFILE="+o.Profile, "HOME="+o.Profile)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.Close() })
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	scanner := bufio.NewScanner(out)
	seen := map[string]bool{}
	for scanner.Scan() {
		if line := scanner.Text(); line == "inside write" || line == "inside request" {
			if seen[line] = true; len(seen) == 2 {
				return cmd
			}
		}
	}
	t.Fatalf("child exited before both pieces stopped: %v", cmd.Wait())
	return nil
}

func TestResumeCrashedHarness(t *testing.T) {
	t.Parallel()
	if id := os.Getenv("THEORA_CRASH_TEST_TASK"); id != "" {
		crashChild(t, id)
		return
	}
	root := testdir.New(t)
	g, o, _ := fixture(t, root)
	picture := commitPicture(t, g.Repo)
	dir, ref, start, workspace := killRunningHarness(t, g, o)
	before, err := os.ReadFile(filepath.Join(o.Home, "crash-request.json"))
	if err != nil {
		t.Fatal(err)
	}
	checkHistory := tearHistory(t, dir)
	implTranscript := tearTranscripts(t, dir)
	git(t, g.Repo, "commit", "--allow-empty", "-m", "advance base")
	latest := git(t, g.Repo, "rev-parse", g.Base)
	internal := filepath.Join(filepath.Dir(filepath.Dir(dir)), "internal.git")
	tip := git(t, internal, "rev-parse", ref)
	c := &script{turns: []codex.Response{reply(call("wait", "piece", "p1")), reply(call("wait", "piece", "p2")), reply(propose())}}
	var resumed, idle []codex.Request
	memo := make(chan struct{}, 1)
	i := &script{window: 100}
	i.answer = func(ctx context.Context, r codex.Request) (codex.Response, error) {
		switch {
		case isMemo(r):
			memo <- struct{}{}
			return reply(memoItem("idle", nil)), nil
		case strings.Contains(messages(r), "idle piece"):
			idle = append(idle, r)
			// The compacted session sends the request it was waiting on.
			if after, err := json.Marshal(r.Items); err != nil || !bytes.Equal(after, before) || !strings.Contains(messages(r), "before crash") {
				return codex.Response{}, fmt.Errorf("resumed request differs: %v\n%s\n%s", err, after, before)
			}
			// The memo pending at the crash is asked for again.
			select {
			case <-memo:
			case <-ctx.Done():
				return codex.Response{}, ctx.Err()
			case <-time.After(time.Minute):
				return codex.Response{}, errors.New("pending memo was not requested again")
			}
			return thinking(65), nil
		case output(r, "shell_output") == "":
			resumed = append(resumed, r)
			id := regexp.MustCompile(`id=(\d+)`).FindStringSubmatch(output(r, "shell"))
			if id == nil {
				return codex.Response{}, fmt.Errorf("background id %q", output(r, "shell"))
			}
			return reply(codex.Item{Kind: "function_call", CallID: "poll", Name: "shell_output", Arguments: `{"id":` + id[1] + `}`}), nil
		case output(r, "recall") == "":
			resumed = append(resumed, r)
			return reply(tool("recall", map[string]string{"word": "snapshot"})), nil
		}
		resumed = append(resumed, r)
		return reply(report("done", "resumed report")), nil
	}
	o.Orchestrator, o.Implementer, o.Reviewer = c, i, &script{turns: []codex.Response{reply(reviewPass())}}
	checkRestoredWorker(&o, workspace)
	res, err := run(t.Context(), g.ID, o)
	if err != nil || res.Dir != dir || res.Round != 1 || res.Reason != "passed" {
		t.Fatalf("resume %+v %v", res, err)
	}
	if git(t, g.Repo, "rev-parse", res.Commit+"^") != latest {
		t.Fatal("resume did not catch up to the latest base")
	}
	checkResumedOrchestrator(t, c.requests, start, tip)
	checkResumedPiece(t, resumed, picture)
	checkHistory()
	checkResumedIdlePiece(t, idle)
	checkTranscriptLines(t, implTranscript)
}

// commitPicture adds the picture the implementer reads before the crash to
// the base.
func commitPicture(t *testing.T, repo string) []byte {
	t.Helper()
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(repo, "pic.png"), picture.String())
	git(t, repo, "add", "pic.png")
	git(t, repo, "commit", "-m", "picture")
	return picture.Bytes()
}

// checkResumedOrchestrator finds the restart notice and both spawns in the
// resumed orchestrator's requests.
func checkResumedOrchestrator(t *testing.T, requests []codex.Request, start, tip string) {
	t.Helper()
	expectOutput(t, requests[0], "wait", "error:")
	expectOutput(t, requests[1], "wait", "resumed report", start)
	expectOutput(t, requests[2], "wait", `"status":"no_progress"`)
	if !strings.Contains(messages(requests[0]), tip) || !strings.Contains(messages(requests[0]), "[p1 p2]") {
		t.Fatal("missing restart notice", messages(requests[0]))
	}
	// The orchestrator transcript lost only its last newline: both spawns survive.
	for _, item := range requests[0].Items {
		if item.Kind == "function_call_output" && (item.CallID == "first" && !strings.Contains(item.Output, "p1") || item.CallID == "second" && !strings.Contains(item.Output, "p2")) {
			t.Fatalf("spawn output %+v", item)
		}
	}
}

// checkResumedPiece finds the interrupted piece's writes and background
// command reported as unknown, its image kept and its transcript repaired.
func checkResumedPiece(t *testing.T, resumed []codex.Request, picture []byte) {
	t.Helper()
	// The torn line held the first write's result, so both writes are unknown.
	if len(resumed) != 3 {
		t.Fatalf("resumed requests %d", len(resumed))
	}
	// The image read before the crash follows the tool results.
	if last := resumed[0].Items[len(resumed[0].Items)-1]; last.Text != "pic.png" || len(last.Images) != 1 || !bytes.Equal(last.Images[0].Data, picture) {
		t.Fatalf("image after resume %+v", last)
	}
	// recall reads the repaired transcript.
	expectOutput(t, resumed[2], "recall", `"kept"`, "snapshot")
	for _, item := range resumed[0].Items {
		if (item.CallID == "kept" || item.CallID == "partial") && item.Kind == "function_call_output" && !strings.HasPrefix(item.Output, "error:") {
			t.Fatalf("interrupted write %+v", item)
		}
	}
	expectOutput(t, resumed[1], "shell_output", "error:", "끊겼다")
}

// checkResumedIdlePiece finds the idle piece ending in no_progress.
func checkResumedIdlePiece(t *testing.T, idle []codex.Request) {
	t.Helper()
	// Two replies without tools before the crash and one after reach no_progress.
	if len(idle) != 1 {
		t.Fatalf("idle piece requests after resume %d", len(idle))
	}
	if last := idle[0].Items[len(idle[0].Items)-1]; last.Kind != "message" || last.Role == "assistant" || last.Text == "" {
		t.Fatalf("resumed idle request ends with %+v", last)
	}
}

// The history append can reach disk before its memory record in the transcript.
func tearHistory(t *testing.T, dir string) func() {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.history.md"))
	if err != nil || len(paths) != 1 {
		t.Fatal("history before restart", paths, err)
	}
	before, err := os.ReadFile(paths[0])
	if err != nil || !bytes.Contains(before, []byte("long-form evidence for before crash")) {
		t.Fatal("missing committed history", err, string(before))
	}
	f, err := os.OpenFile(paths[0], os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("orphaned section")
	if err = errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		after, err := os.ReadFile(paths[0])
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("replayed history differs", err, string(after))
		}
	}
}

// tearTranscripts cuts the implementer's last line in half and drops the
// orchestrator's final newline, as a crash during a write would.
func tearTranscripts(t *testing.T, dir string) string {
	t.Helper()
	db := taskDB(t)
	path := func(role, piece string) string {
		var p string
		if err := db.QueryRow("select checkpoint_path from sessions where role=? and coalesce(piece_id,'')=? order by id desc limit 1", role, piece).Scan(&p); err != nil {
			t.Fatal(role, piece, err)
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		return p
	}
	impl, orchestrator := path("implementer", "p1"), path("orchestrator", "")
	b, err := os.ReadFile(impl)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(b), "\n")
	last := lines[len(lines)-2]
	if !strings.Contains(last, `"kept"`) {
		t.Fatalf("last implementer line %s", last)
	}
	if err := os.WriteFile(impl, b[:len(b)-len(last)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if b, err = os.ReadFile(orchestrator); err != nil || !strings.HasSuffix(string(b), "}\n") {
		t.Fatal(err)
	}
	if err := os.WriteFile(orchestrator, b[:len(b)-1], 0600); err != nil {
		t.Fatal(err)
	}
	return impl
}

func checkTranscriptLines(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for n, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		var row struct{ ID int }
		// Transcript ids count from 1.
		if err := json.Unmarshal([]byte(line), &row); err != nil || row.ID != n+1 {
			t.Fatalf("transcript line %d: %v %s", n, err, line)
		}
	}
}

func killRunningHarness(t *testing.T, g taskloop.Task, o options) (dir, ref, start, workspace string) {
	t.Helper()
	cmd := startCrashChild(t, g.ID, o)
	db := taskDB(t)
	if err := db.QueryRow(`select run_dir,snapshot_ref,start_snapshot,workspace from tasks join pieces on tasks.id=pieces.task_id where tasks.status='running' and pieces.status='running' and pieces.id='p1'`).Scan(&dir, &ref, &start, &workspace); err != nil {
		t.Fatal(err)
	}
	if get(t, filepath.Join(o.Home, "theora-work", workspace, "work"), "partial") != "half" {
		t.Fatal("missing partial write")
	}
	if _, err := run(t.Context(), g.ID, o); err == nil || !strings.Contains(err.Error(), "이미 도는 중") {
		t.Fatalf("duplicate Run: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("child was not killed")
	}
	return dir, ref, start, workspace
}

func checkRestoredWorker(o *options, workspace string) {
	workerStart := o.StartWorker
	o.StartWorker = func(ctx context.Context, exe, work string, policy sandbox.Policy, env sandbox.Env) (taskloop.Worker, error) {
		if filepath.Base(env.Cache) == "cache" && filepath.Base(filepath.Dir(work)) == workspace {
			b, err := os.ReadFile(filepath.Join(work, "kept"))
			if err != nil || string(b) != "snapshot" {
				return nil, fmt.Errorf("restored file %q: %v", b, err)
			}
			if _, err = os.Stat(filepath.Join(work, "partial")); !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("partial file survived: %v", err)
			}
		}
		return workerStart(ctx, exe, work, policy, env)
	}
}
