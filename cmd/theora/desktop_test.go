package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func (c *testConsole) desktopRequest(method, path string) *http.Response {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), method, c.base+"/api/desktop/"+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	_, token, _ := strings.Cut(c.login, "?token=")
	req.Header.Set("Origin", c.base)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.client.Do(req)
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
	first := registerTask(t, home, profile, projectRepo(t), "First", "First complete")
	second := registerTask(t, home, profile, projectRepo(t), "Second", "Second complete")
	started := make(chan struct{}, 2)
	model := testdir.ModelServer(t, func(r *http.Request, _ codex.Request) (codex.Response, error) {
		select {
		case started <- struct{}{}:
		case <-r.Context().Done():
		}
		<-r.Context().Done()
		return codex.Response{}, r.Context().Err()
	})
	c := startConsole(t, home, profile, model)
	c.waitCleanup()
	c.call("POST", "/api/desktop/shutdown", nil, 403)
	c.call("GET", "/api/desktop/events", nil, 403)
	events := c.events(t.Context(), "")
	c.call("POST", "/api/tasks/"+first+"/run", nil, 200)
	receive(t, started, events, "console Task")
	terminal := childCLI(t, home, profile, model, "run", second)
	if err := terminal.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- terminal.Wait() }()
	receive(t, started, events, "terminal Task")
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
	waitEvent(t, exited, events, "terminal run to exit")
	c.terminate = nil
	c.stop()
	restarted := startConsole(t, home, profile, model)
	restarted.waitCleanup()
	for _, id := range []string{first, second} {
		var detail store.ConsoleDetail
		restarted.get("/api/tasks/"+id, &detail)
		if detail.Summary.Display != "stopped" || detail.Summary.Reason != "canceled" {
			t.Fatalf("%s: %+v", id, detail.Summary)
		}
		checkStop(t, detail, store.StopRequest{By: "person", Where: "앱 끝내기", Why: "사람이 멈춤"})
	}
}

func TestDesktopQuestion(t *testing.T) {
	t.Parallel()
	home, profile := configuredHome(t)
	model := testdir.ModelServer(t, testdir.Turns(testdir.CallReply("ask_human", "questions", cardQuestions())))
	c := startConsole(t, home, profile, model)
	resp := c.desktopRequest("GET", "events")
	path := c.createConversation(projectRepo(t), "Ask first")
	input := json.NewDecoder(resp.Body)
	messages := make(chan string, 1)
	go func() {
		defer close(messages)
		for {
			var event struct{ Kind, Conversation string }
			if input.Decode(&event) != nil {
				return
			}
			if event.Kind != "" {
				messages <- event.Kind + " " + event.Conversation
				return
			}
		}
	}()
	if got := receive(t, messages, nil, "desktop question"); got != "question "+strings.TrimPrefix(path, "/api/conversations/") {
		t.Fatal(got)
	}
}
