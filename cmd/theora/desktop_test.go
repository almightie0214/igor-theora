package main_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (c *testConsole) desktopRequest(method, path string) *http.Response {
	c.t.Helper()
	return c.desktopClient(c.t.Context(), method, path)
}
func (c *testConsole) desktopClient(ctx context.Context, method, path string) *http.Response {
	c.t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/desktop/"+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	token, err := os.ReadFile(filepath.Join(c.home, "config", "console-token"))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("Authorization", "Bearer "+string(token))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 {
		c.t.Fatal(responseDetail(resp))
	}
	return resp
}

func TestSRTDesktopShutdown(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	repo := projectRepo(t)
	first := registerTask(t, home, profile, repo, "First", "First complete")
	second := registerTask(t, home, profile, projectRepo(t), "Second", "Second complete")
	started := make(chan struct{}, 2)
	model, pushed := shutdownModel(t, first, started)
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	c.call("POST", "/api/push/subscribe", map[string]string{"endpoint": "https://push.example.test/phone"}, 200)
	var chat struct{ ID string }
	if err := json.Unmarshal(c.call("POST", "/api/conversations", map[string]string{"repo": repo, "task": first, "text": "Follow"}, 200), &chat); err != nil {
		t.Fatal(err)
	}
	chatPath := "/api/conversations/" + chat.ID
	c.waitReply(c.events(t.Context(), ""), chatPath, "Ready.")
	c.call("POST", "/api/desktop/shutdown", nil, 403)
	c.call("GET", "/api/desktop/events", nil, 403)
	events := c.events(t.Context(), "")
	c.call("POST", "/api/tasks/"+first+"/run", nil, 200)
	receive(t, started, events, "console Task")
	terminal := childCLI(t, home, profile, model, "run", second)
	if err := terminal.Start(); err != nil {
		t.Fatal(err)
	}
	terminalIO, waitTree := trackConsole(t, terminal.Process)
	exited := make(chan error, 1)
	go func() { exited <- terminal.Wait() }()
	receive(t, started, consoleEvents{stream: events.stream, activity: terminalIO}, "terminal Task")
	resp := c.desktopRequest("POST", "shutdown")
	var progress strings.Builder
	if _, err := io.Copy(&progress, resp.Body); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{first, second, "샌드박스 정리 중"} {
		if !strings.Contains(progress.String(), text) {
			t.Fatal(progress.String())
		}
	}
	waitEvent(t, exited, events.stream, terminalIO, "terminal run to exit")
	waitTree()
	c.terminate = nil
	c.stop()
	select {
	case <-pushed:
	default:
		t.Fatal("no phone notification on stop")
	}
	restarted := startConsole(t, home, profile, model)
	restarted.waitCleanup()
	restarted.waitReply(restarted.events(t.Context(), ""), chatPath, "Stopped.")
	for _, id := range []string{first, second} {
		var detail store.ConsoleDetail
		restarted.get("/api/tasks/"+id, &detail)
		if detail.Summary.Display != "stopped" || detail.Summary.Reason != "canceled" {
			t.Fatalf("%s: %+v", id, detail.Summary)
		}
		checkStop(t, detail)
	}
}

func shutdownModel(t *testing.T, first string, started chan<- struct{}) (string, <-chan struct{}) {
	t.Helper()
	pushed := make(chan struct{}, 2)
	model := testdir.ModelHandler(t, testdir.ByModel(map[string]testdir.Answer{
		"chat": func(_ *http.Request, q codex.Request) (codex.Response, error) {
			for _, item := range q.Items {
				if item.Role == "user" && strings.Contains(item.Text, first+" 멈춤") {
					if item.Text != first+" 멈춤" {
						t.Errorf("unexpected stop information: %q", item.Text)
					}
					return testdir.Text("Stopped."), nil
				}
			}
			return testdir.Text("Ready."), nil
		},
		"planner": func(r *http.Request, _ codex.Request) (codex.Response, error) {
			select {
			case started <- struct{}{}:
			case <-r.Context().Done():
			}
			<-r.Context().Done()
			return codex.Response{}, r.Context().Err()
		},
	}))
	endpoint := testdir.Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/phone" {
			pushed <- struct{}{}
			w.WriteHeader(http.StatusCreated)
			return
		}
		model(w, r)
	})
	return endpoint, pushed
}

func TestDesktopQuestion(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, testdir.Turns(testdir.CallReply("ask_human", "questions", cardQuestions())))
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	first := c.desktopRequest("GET", "events")
	decoder := json.NewDecoder(first.Body)
	var after uint64
	for {
		var e struct {
			Line     *struct{ Text string }
			Sequence uint64
		}
		if err := decoder.Decode(&e); err != nil {
			t.Fatal(err)
		}
		if e.Line != nil {
			after = e.Sequence
			if e.Line.Text == "지난 세션의 샌드박스 정리 끝" {
				break
			}
		}
	}
	first.Body.Close()
	resp := c.desktopRequest("GET", "events?after="+strconv.FormatUint(after, 10))
	path := c.createConversation(projectRepo(t), "Ask first")
	input := json.NewDecoder(resp.Body)
	messages := make(chan string, 1)
	go func() {
		defer close(messages)
		for {
			var event struct {
				Kind, Conversation string
				Line               *struct{ Text string }
			}
			if input.Decode(&event) != nil {
				return
			}
			if event.Line != nil {
				messages <- "replayed " + event.Line.Text
				return
			}
			if event.Kind != "" {
				messages <- event.Kind + " " + event.Conversation
				return
			}
		}
	}()
	if got := receive(t, messages, consoleEvents{activity: c.activity}, "desktop question"); got != "question "+strings.TrimPrefix(path, "/api/conversations/") {
		t.Fatal(got)
	}
}

// A shared run lock models the interval after Start and before the stop
// event is available. The real launch paths must reject further admissions.
func TestSRTDesktopStopAdmission(t *testing.T) {
	t.Parallel()
	testdir.SRT(t)
	home, profile := configuredHome(t)
	id := registerTask(t, home, profile, projectRepo(t), "Finish", "Done")
	c := startConsole(t, home, profile, testdir.ModelServer(t, testdir.Turns()))
	c.waitCleanup()
	release, ok, err := fileio.TrySharedLockFile(filepath.Join(home, "data", "runs.lock"))
	if err != nil || !ok {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := c.desktopClient(ctx, "POST", "shutdown")
	var state struct{ Waiting string }
	if json.NewDecoder(first.Body).Decode(&state) != nil || !strings.Contains(state.Waiting, "Task") {
		t.Fatalf("not waiting for a launcher: %+v", state)
	}
	if body := c.call("POST", "/api/tasks/"+id+"/run", nil, 409); !strings.Contains(string(body), "끝내는 중") {
		t.Fatal(string(body))
	}
	out, err := childCLI(t, home, profile, "", "run", id).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "끝내는 중") {
		t.Fatalf("terminal run: %s, %v", out, err)
	}
	cancel()
	first.Body.Close()
	// No watcher left on the disconnected request. The gate reopens.
	wait, cancelWait := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancelWait()
	unlock, err := fileio.LockFile(wait, filepath.Join(home, "data", "stopping.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	if err = unlock(); err != nil {
		t.Fatal(err)
	}
	c.get("/api/tasks", new([]any))
	checkShutdownWaiters(t, c, func() error { err := release(); release = nil; return err })
}

func checkShutdownWaiters(t *testing.T, c *testConsole, release func() error) {
	t.Helper()
	var state struct{ Waiting string }
	again := c.desktopRequest("POST", "shutdown")
	if json.NewDecoder(again.Body).Decode(&state) != nil {
		t.Fatal("no shutdown progress on retry")
	}
	follower := c.desktopRequest("POST", "shutdown")
	firstLine := json.NewDecoder(follower.Body)
	if firstLine.Decode(&state) != nil || !strings.Contains(state.Waiting, "이미 요청한 종료") {
		t.Fatal("second caller did not join shutdown")
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(again.Body)
	if err != nil || !strings.Contains(string(data), `"Done":true`) {
		t.Fatalf("shutdown did not finish: %s %v", data, err)
	}
	var step struct {
		Done    bool
		Failure string
	}
	for !step.Done {
		if err := firstLine.Decode(&step); err != nil || step.Failure != "" {
			t.Fatalf("second shutdown result: %v %+v", err, step)
		}
	}
	c.terminate = nil
	c.stop()
}

func checkDesktopRelease(t *testing.T, c *testConsole) {
	t.Helper()
	resp := c.desktopRequest("POST", "shutdown")
	body, err := io.ReadAll(resp.Body)
	if err != nil || !strings.Contains(string(body), "저장소 쓰기 권한 회수 중") || !strings.Contains(string(body), `"Done":true`) {
		t.Fatalf("desktop cleanup: %s %v", body, err)
	}
	c.terminate = nil
	c.stop()

}
