package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/store"
)

type streamFixture struct {
	writer          *store.Store
	reader          *store.Store
	server          *httptest.Server
	chat, turn, run int64
	ends            chan struct{}
	file            string
	signals         *consoleSignals
}

func streamNotices(t *testing.T) *consoleSignals {
	signals := newConsoleSignals()
	store.SetCommitNotifier(func(path string, tables []string) {
		signals.change(filepath.Dir(filepath.Dir(filepath.Dir(path))), tables)
	})
	// Registered before opening fixture stores: close/drain them before reset.
	t.Cleanup(func() { store.SetCommitNotifier(nil) })
	return signals
}

func newStreamFixture(t *testing.T) *streamFixture {
	project := t.TempDir()
	signals := streamNotices(t)
	canonical, err := consoleProjectPath(project)
	if err != nil {
		t.Fatal(err)
	}
	signals.hub = &changeHub{project: project, signals: signals, sources: consoleProjects{Sources: []consoleProjectSource{{ID: "stream", Path: canonical}}}}
	path := filepath.Join(project, ".theora", "data", "core.sqlite3")
	writer, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
	})
	reader, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, at := context.Background(), time.Now()
	chat, turn, err := writer.AddDesignTurn(ctx, 0, store.DesignTurnInput{Text: "stream test"}, at)
	if err != nil {
		t.Fatal(err)
	}
	run, err := writer.StartRun(ctx, store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = writer.ClaimDesignQueue(ctx, chat, turn, 0, run, at); err != nil {
		t.Fatal(err)
	}
	// Drain setup commit notices before opening streams that count idle reads.
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	nextWriter, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	writer = nextWriter
	server := httptest.NewUnstartedServer(nil)
	ends := make(chan struct{}, 32)
	h := uiHandlerControl(reader, project, server.Listener.Addr().String(), "", signals, &consoleControl{})
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		ends <- struct{}{}
	})
	server.Start()
	t.Cleanup(server.Close)
	return &streamFixture{writer: writer, reader: reader, server: server, chat: chat, turn: turn, run: run, ends: ends, file: path, signals: signals}
}

func (f *streamFixture) path() string {
	return fmt.Sprintf("/api/design/stream/%d?turn=%d&run=%d", f.chat, f.turn, f.run)
}
func (f *streamFixture) note(t *testing.T, attempt int, op, text string) {
	payload, _ := json.Marshal(map[string]any{"design_stream": map[string]any{"request": 1, "attempt": attempt, "item": 0, "kind": "reply", "op": op, "text": text}})
	if err := f.writer.AppendEvent(context.Background(), f.run, "note", string(payload), time.Now()); err != nil {
		t.Fatal(err)
	}
}
func (f *streamFixture) open(t *testing.T, last string) (*http.Response, *bufio.Reader) {
	path := f.path()
	if last != "" {
		path += "&after=0"
	}
	req, err := http.NewRequest("GET", f.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Last-Event-ID", last)
	response, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != 200 || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(response.Status)
	}
	return response, bufio.NewReader(response.Body)
}

type streamFrame struct {
	id          int64
	event, data string
}

func readStreamFrame(t *testing.T, r *bufio.Reader) streamFrame {
	var frame streamFrame
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal("read SSE:", err)
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, "id: "):
			frame.id, err = strconv.ParseInt(line[4:], 10, 64)
			if err != nil {
				t.Fatal(err)
			}
		case strings.HasPrefix(line, "event: "):
			frame.event = line[7:]
		case strings.HasPrefix(line, "data: "):
			frame.data = line[6:]
		case line == "" && frame.event != "":
			return frame
		}
	}
}

func readStreamText(t *testing.T, r *bufio.Reader, text string) streamFrame {
	for {
		frame := readStreamFrame(t, r)
		if frame.event != "update" || strings.Contains(frame.data, text) {
			return frame
		}
	}
}

func TestConsoleDesignStream(t *testing.T) {
	f := newStreamFixture(t)
	cursor := testConsoleStreamFragments(t, f)
	testConsoleStreamReconnect(t, f, cursor)
	testConsoleStreamFinal(t, f)
}

func testConsoleStreamFragments(t *testing.T, f *streamFixture) int64 {
	response, r := f.open(t, "")
	initial := readStreamFrame(t, r)
	if initial.event != "snapshot" || initial.id != 0 || !strings.Contains(initial.data, `"items":[]`) {
		t.Fatal(initial)
	}
	// The authoritative answer is withheld while two independently flushed
	// fragments cross SQLite from the writer connection to the SSE client.
	f.note(t, 1, "begin", "")
	f.note(t, 1, "append", "first 공개 ")
	first := readStreamText(t, r, "first 공개")
	if first.event != "update" || !strings.Contains(first.data, "first 공개") {
		t.Fatal(first)
	}
	f.note(t, 1, "append", "second")
	second := readStreamFrame(t, r)
	if second.id <= first.id || !strings.Contains(second.data, "second") {
		t.Fatal(second)
	}
	_, turns, err := f.reader.DesignChat(context.Background(), f.chat)
	if err != nil || turns[0].Answer != "" {
		t.Fatal(turns, err)
	}
	_ = response.Body.Close()
	return second.id
}

func testConsoleStreamReconnect(t *testing.T, f *streamFixture, cursor int64) {
	f.note(t, 1, "append", "third")
	response, r := f.open(t, strconv.FormatInt(cursor, 10))
	rebuilt := readStreamFrame(t, r)
	if rebuilt.event != "snapshot" || rebuilt.id != cursor || !strings.Contains(rebuilt.data, "first 공개 second") || strings.Contains(rebuilt.data, "third") {
		t.Fatal(rebuilt)
	}
	third := readStreamFrame(t, r)
	if third.id <= cursor || !strings.Contains(third.data, "third") || strings.Contains(third.data, "second") {
		t.Fatal(third)
	}
	f.note(t, 1, "reset", "")
	f.note(t, 2, "begin", "")
	f.note(t, 2, "append", "new attempt")
	changed := readStreamText(t, r, "new attempt")
	if changed.id <= third.id || !strings.Contains(changed.data, "new attempt") {
		t.Fatal(changed)
	}
	_ = response.Body.Close()
}

func testConsoleStreamFinal(t *testing.T, f *streamFixture) {
	f.note(t, 2, "end", "")
	response, r := f.open(t, "")
	fresh := readStreamFrame(t, r)
	if !strings.Contains(fresh.data, "new attempt") || strings.Contains(fresh.data, "first 공개") {
		t.Fatal(fresh)
	}
	meta := store.DesignTurnMeta{AnsweredModel: "codex/selected", ContextUsed: 123, ContextWindow: 200000}
	if err := f.writer.AnswerDesignTurn(context.Background(), f.turn, f.run, "authoritative final", meta, time.Now()); err != nil {
		t.Fatal(err)
	}
	terminal := readStreamFrame(t, r)
	if terminal.event != "terminal" || !strings.Contains(terminal.data, "authoritative final") || !strings.Contains(terminal.data, `"context_used":123`) {
		t.Fatal(terminal)
	}
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatal("terminal did not close", err)
	}
	_ = response.Body.Close()
	response, r = f.open(t, "")
	stored := readStreamFrame(t, r)
	if stored.event != "terminal" || !strings.Contains(stored.data, "authoritative final") {
		t.Fatal(stored)
	}
	if _, err := r.ReadByte(); err != io.EOF {
		t.Fatal("closed turn stayed open", err)
	}
	_ = response.Body.Close()
}

func consoleLinkedProject(t *testing.T, project string) string {
	// Make directory junction fixtures follow the same resolution as symlinks.
	t.Setenv("GODEBUG", os.Getenv("GODEBUG")+",winsymlink=0")
	link := filepath.Join(t.TempDir(), "linked")
	parentDirectoryLink(t, project, link)
	canonical, err := consoleProjectPath(link)
	if err != nil || canonical == link {
		t.Fatalf("linked project did not resolve: %q %v", canonical, err)
	}
	return link
}

func TestConsoleDesignStreamLinkedProject(t *testing.T) {
	f := newStreamFixture(t)
	project := filepath.Dir(filepath.Dir(filepath.Dir(f.file)))
	link := consoleLinkedProject(t, project)
	f.server.Close()
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandlerControl(f.reader, link, server.Listener.Addr().String(), "", f.signals, &consoleControl{})
	server.Start()
	t.Cleanup(server.Close)
	f.server = server
	cursor := testConsoleStreamFragments(t, f)
	testConsoleStreamReconnect(t, f, cursor)
	testConsoleStreamFinal(t, f)
	t.Log("linked project: committed fragments and terminal reached the HTTP design stream")
}

func TestConsoleDesignStreamEndPaths(t *testing.T) {
	for _, end := range []string{"stop", "new run", "closed run", "cancel"} {
		t.Run(end, func(t *testing.T) {
			f := newStreamFixture(t)
			response, r := f.open(t, "")
			readStreamFrame(t, r)
			var err error
			switch end {
			case "stop":
				err = f.writer.StopDesignTurn(context.Background(), f.chat, f.turn, time.Now())
			case "new run":
				var run int64
				run, err = f.writer.StartRun(context.Background(), store.Run{GoalID: store.DesignGoal, TaskID: store.DesignTask, Stage: "design", StartedAt: time.Now()})
				if err == nil {
					err = f.writer.SetDesignTurnRun(context.Background(), f.turn, run)
				}
			case "closed run":
				err = f.writer.FinishRun(context.Background(), f.run, "succeeded", "", "", store.Usage{}, time.Now())
			case "cancel":
				_ = response.Body.Close()
				select {
				case <-f.ends:
				case <-time.After(9 * time.Second):
					t.Fatal("canceled SSE handler did not exit")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			frame := readStreamFrame(t, r)
			if frame.event != "terminal" {
				t.Fatal(frame)
			}
			if _, err = r.ReadByte(); err != io.EOF {
				t.Fatal("connection still open", err)
			}
			_ = response.Body.Close()
		})
	}
}

func TestConsoleDesignStreamRejects(t *testing.T) {
	f := newStreamFixture(t)
	other, otherTurn, err := f.writer.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "other chat"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path, last, site, method string
		code                     int
	}{
		{f.path() + "&after=-1", "", "", "GET", 400},
		{f.path() + "&after=xyz", "", "", "GET", 400},
		{f.path() + "&after=1&after=2", "", "", "GET", 400},
		{f.path() + "&after=%zz", "", "", "GET", 400},
		{f.path(), "bad", "", "GET", 400},
		{f.path(), "999999", "", "GET", 400},
		{fmt.Sprintf("/api/design/stream/%d?turn=%d&run=%d", other, f.turn, f.run), "", "", "GET", 409},
		{fmt.Sprintf("/api/design/stream/%d?turn=%d&run=%d", f.chat, otherTurn, f.run), "", "", "GET", 409},
		{fmt.Sprintf("/api/design/stream/%d?turn=%d&run=%d", f.chat, f.turn, f.run+1), "", "", "GET", 409},
		{fmt.Sprintf("/api/design/stream/%d?turn=99999&run=%d", f.chat, f.run), "", "", "GET", 404},
		{f.path(), "", "cross-site", "GET", 403},
		{f.path(), "", "", "POST", 405},
	}
	for _, tc := range cases {
		req, err := http.NewRequest(tc.method, f.server.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Last-Event-ID", tc.last)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		response, err := f.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != tc.code {
			t.Fatalf("%s: %d %s", tc.path, response.StatusCode, body)
		}
	}
}

func TestConsoleDesignStreamFold(t *testing.T) {
	items := []store.DesignStreamEvent{}
	for _, e := range []store.DesignStreamEvent{
		{Kind: "tool", Op: "tool_call", CallID: "a", Name: "read_file"},
		{Kind: "tool", Op: "tool_call", CallID: "b", Name: "run"},
		{Kind: "tool", Op: "tool_result", CallID: "a"},
		{Request: 1, Attempt: 1, Item: 0, Kind: "reply", Op: "begin"},
		{Request: 1, Attempt: 1, Item: 0, Kind: "reply", Op: "append", Text: "text"},
		{Request: 1, Attempt: 1, Item: 0, Kind: "reply", Op: "truncated"},
		{Request: 1, Attempt: 1, Item: 0, Kind: "reply", Op: "end"},
	} {
		items = designStreamFold(items, e)
	}
	if len(items) != 3 || items[0].Op != "tool_result" || items[0].Name != "read_file" || items[1].CallID != "b" || items[2].Text != "text" || !items[2].Truncated {
		t.Fatal(items)
	}
}

func TestConsoleDesignStreamInitialProjection(t *testing.T) {
	f := newStreamFixture(t)
	f.note(t, 1, "begin", "")
	f.note(t, 1, "append", "before batch ")
	secret := "raw request response credential reasoning"
	for i := 0; i < 401; i++ {
		if err := f.writer.AppendEvent(context.Background(), f.run, "model_request", `{"private":"`+secret+`"}`, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f.note(t, 1, "append", "after batch")
	f.note(t, 1, "truncated", "")
	f.note(t, 1, "end", "")
	response, r := f.open(t, "")
	frame := readStreamFrame(t, r)
	var data struct {
		Items []store.DesignStreamEvent `json:"items"`
	}
	if err := json.Unmarshal([]byte(frame.data), &data); err != nil {
		t.Fatal(err)
	}
	if frame.id != 406 || len(data.Items) != 1 || data.Items[0].Text != "before batch after batch" || !data.Items[0].Truncated {
		t.Fatal(frame)
	}
	if strings.Contains(frame.data, secret) {
		t.Fatal(frame.data)
	}
	_ = response.Body.Close()
}

type streamTestWriter struct {
	*httptest.ResponseRecorder
	deadline           time.Time
	writeErr, flushErr error
}

func (w *streamTestWriter) SetWriteDeadline(at time.Time) error { w.deadline = at; return nil }
func (w *streamTestWriter) Write(data []byte) (int, error) {
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return w.ResponseRecorder.Write(data)
}
func (w *streamTestWriter) FlushError() error { w.ResponseRecorder.Flush(); return w.flushErr }

func writeDesignTools(t *testing.T, roles string) {
	writeTestFile(t, filepath.Join(roles, "tools.md"), "Shared tool instructions.")
	writeTestFile(t, filepath.Join(roles, "designer", "tools.md"), "Designer tool instructions.")
}

// This representative end-to-end boundary uses only local Git and temporary
// stores; the designer observer and final engine publication are not replaced.
func newStreamEngine(t *testing.T, provider tellScript) (*engine.Engine, *streamFixture) {
	signals := streamNotices(t)
	dir, s := projectStore(t)
	gitTest(t, dir, "init", "-b", "main")
	writeTestFile(t, filepath.Join(dir, ".gitignore"), ".theora/\n")
	gitTest(t, dir, "add", ".gitignore")
	gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@local", "commit", "-m", "fixture")
	remote := t.TempDir()
	gitTest(t, remote, "init", "--bare")
	gitTest(t, dir, "remote", "add", "fixture", remote)
	gitTest(t, dir, "push", "-u", "fixture", "main")
	repo, err := gitops.Open(context.Background(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir, ".theora", "config", "theora.json"))
	if err != nil {
		t.Fatal(err)
	}
	roles := filepath.Join(dir, ".theora", "roles")
	writeTestFile(t, filepath.Join(roles, "designer", "agent.md"), strings.Repeat("Discuss and reply. ", 300))
	writeDesignTools(t, roles)
	chat, turn, err := s.AddDesignTurn(context.Background(), 0, store.DesignTurnInput{Text: "private raw request"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, ".theora", "data", "core.sqlite3")
	reader, err := store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = uiHandlerControl(reader, dir, server.Listener.Addr().String(), "", signals, &consoleControl{})
	server.Start()
	t.Cleanup(server.Close)
	role := engine.Role{Provider: "codex", Model: "fixture", ContextTokens: 166667}
	e := engine.New(engine.Deps{Store: s, Git: engine.RepoGit{Repo: repo}, Provider: provider, Clock: wakeClock{}, Limits: engineLimits(cfg), Roles: engine.Roles{Implementer: role, Reviewer: role, Maestro: role, Designer: role}, ProjectPath: dir, Branch: "main", RoleContractsDir: roles, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Revision: func() string { return "" }})
	return e, &streamFixture{writer: s, reader: reader, server: server, chat: chat, turn: turn, file: file, signals: signals}
}

// Keep the provider terminal blocked, not merely the durable answer, until two
// fragments have crossed the real designer observer and the SQLite/SSE boundary.
func TestConsoleDesignStreamObserver(t *testing.T) {
	next, terminal, started := make(chan struct{}), make(chan struct{}), make(chan struct{})
	e, f := newStreamEngine(t, streamProvider(next, terminal, started))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(30 * time.Second):
			t.Error("engine did not exit")
		}
	}()
	awaitSignal(t, started)
	_, turns, err := f.reader.DesignChat(ctx, f.chat)
	if err != nil || turns[0].RunID == 0 {
		t.Fatal(turns, err)
	}
	f.run = turns[0].RunID
	response, r := f.open(t, "0")
	readStreamFrame(t, r)
	testConsoleStreamLive(t, f, r, next)
	close(terminal)
	frame := readStreamTerminal(t, r)
	if !strings.Contains(frame.data, "verified final") || strings.Contains(frame.data, "observer first") {
		t.Fatal(frame)
	}
	_ = response.Body.Close()
}

func testConsoleStreamLive(t *testing.T, f *streamFixture, r *bufio.Reader, next chan<- struct{}) {
	first := readStreamText(t, r, "observer first")
	if first.event != "update" || !strings.Contains(first.data, "observer first") || strings.Contains(first.data, "private") {
		t.Fatal(first)
	}
	close(next)
	second := readStreamText(t, r, "observer second")
	if second.id <= first.id || !strings.Contains(second.data, "observer second") || strings.Contains(second.data, "private") {
		t.Fatal(second)
	}
	_, turns, err := f.reader.DesignChat(context.Background(), f.chat)
	if err != nil || turns[0].Answer != "" {
		t.Fatal(turns, err)
	}
}

func readStreamTerminal(t *testing.T, r *bufio.Reader) streamFrame {
	for {
		frame := readStreamFrame(t, r)
		if frame.event == "terminal" {
			return frame
		}
	}
}

func streamProvider(next, terminal <-chan struct{}, started chan<- struct{}) tellScript {
	return tellScript(func(ctx context.Context, req codex.Request) (codex.Response, error) {
		if req.Observer == nil {
			return codex.Response{}, errors.New("missing designer observer")
		}
		for _, event := range []codex.StreamEvent{
			{Op: "begin", Target: codex.TargetAccount{Provider: "codex", Model: "fixture"}},
			{Op: "append", Kind: "reasoning", Text: "private credential reasoning"},
			{Op: "append", Kind: "arguments", Name: "reply", Item: 1, Text: `{"text":"observer first `},
		} {
			if err := req.Observer(event); err != nil {
				return codex.Response{}, err
			}
		}
		close(started)
		select {
		case <-next:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		if err := req.Observer(codex.StreamEvent{Op: "append", Kind: "arguments", Name: "reply", Item: 1, Text: `observer second ` + strings.Repeat("x", 4096) + `"}`}); err != nil {
			return codex.Response{}, err
		}
		select {
		case <-terminal:
		case <-ctx.Done():
			return codex.Response{}, ctx.Err()
		}
		return codex.Response{Status: "completed", Items: []codex.Item{{Kind: "function_call", Name: "reply", CallID: "reply", Arguments: `{"text":"verified final"}`}}}, nil
	})
}

func TestConsoleDesignStreamReadOnly(t *testing.T) {
	f := newStreamFixture(t)
	if err := f.writer.AnswerDesignTurn(context.Background(), f.turn, f.run, "stored", store.DesignTurnMeta{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", f.file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("ROLLBACK")
	// A read-only terminal snapshot must complete while another connection
	// owns the SQLite writer lock. Source-initializing detail reads cannot.
	response, r := f.open(t, "")
	frame := readStreamFrame(t, r)
	if frame.event != "terminal" || !strings.Contains(frame.data, "stored") {
		t.Fatal(frame)
	}
	_ = response.Body.Close()
}

func TestConsoleDesignStreamWrite(t *testing.T) {
	failed := errors.New("socket closed")
	for _, tc := range []struct {
		writeErr, flushErr error
		want               bool
	}{{nil, nil, true}, {failed, nil, false}, {nil, failed, false}} {
		w := &streamTestWriter{ResponseRecorder: httptest.NewRecorder(), writeErr: tc.writeErr, flushErr: tc.flushErr}
		before := time.Now()
		ok := designStreamWrite(w, "update", 12, consoleRow{"text": "safe\ntext"})
		if ok != tc.want || w.deadline.Before(before) || w.deadline.After(before.Add(6*time.Second)) {
			t.Fatal(ok, w.deadline)
		}
		if ok && !strings.Contains(w.Body.String(), "id: 12\nevent: update\ndata:") {
			t.Fatal(w.Body)
		}
	}
}

type streamNoticeWriter struct {
	*httptest.ResponseRecorder
	frames chan string
}

func (w *streamNoticeWriter) Flush() {
	w.frames <- w.Body.String()
	w.Body.Reset()
}

func TestDesignStreamWaitsForChange(t *testing.T) {
	f := newStreamFixture(t)
	project := filepath.Dir(filepath.Dir(filepath.Dir(f.file)))
	changes, remove, err := f.signals.subscribeChanges(project, []string{"design_chats", "design_turns", "runs", "events"})
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	keep, reads := make(chan time.Time), make(chan int64, 16)
	w := &streamNoticeWriter{httptest.NewRecorder(), make(chan string, 16)}
	feed := designStreamFeed{changes: changes, keep: keep,
		read: func(after int64) (store.DesignStreamBatch, error) {
			reads <- after
			return f.reader.ReadDesignStream(ctx, f.chat, f.turn, f.run, after)
		}, terminal: func(after int64) {
			designStreamTerminal(w, httptest.NewRequest("GET", "/", nil).WithContext(ctx), f.reader, designStreamAddress{chat: f.chat, turn: f.turn, run: f.run}, after)
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		designStreamUpdates(w, httptest.NewRequest("GET", "/", nil).WithContext(ctx), feed, designStreamAddress{chat: f.chat, turn: f.turn, run: f.run}, 0)
	}()
	defer func() { cancel(); awaitSignal(t, done) }()
	select {
	case <-reads:
	case <-time.After(5 * time.Second):
		t.Fatal("initial stream read missing")
	}
	for i := 1; i <= 3; i++ {
		select {
		case keep <- time.Unix(int64(i*30), 0):
		case <-time.After(5 * time.Second):
			t.Fatal("stream did not wait")
		}
		select {
		case frame := <-w.frames:
			if frame != ": keepalive\n\n" {
				t.Fatal(frame)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("keepalive missing")
		}
	}
	f.signals.change(project, []string{"tasks"})
	f.signals.change(project+"-other", []string{"events"})
	// A fourth keepalive synchronizes after unrelated notices; neither may read.
	keep <- time.Unix(120, 0)
	<-w.frames
	select {
	case after := <-reads:
		t.Fatal("DB read without a design notice", after)
	default:
	}
	f.note(t, 1, "append", "committed fragment")
	select {
	case frame := <-w.frames:
		if !strings.Contains(frame, "event: update") || !strings.Contains(frame, "committed fragment") {
			t.Fatal(frame)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("commit notice did not deliver the fragment")
	}
	t.Log("fake keepalives at 30/60/90/120s: no DB reads; unrelated source/tables ignored; Store commit delivered update")
}
