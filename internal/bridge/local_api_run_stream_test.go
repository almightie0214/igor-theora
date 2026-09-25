package bridge

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIRunLogStreamAdmissionFences(t *testing.T) {
	api, token, _ := localAPIFixture(t, false)
	valid := localRunLogStreamQuery{Project: "project", Goal: "goal", Task: "task", Scope: strings.Repeat("a", 64), After: "0"}
	for _, test := range []struct {
		name, method, route, media, bearer, origin, host string
		body                                             any
		status                                           int
	}{
		{name: "auth", method: http.MethodPost, route: "/api/run/logs/stream", media: "application/json", bearer: "wrong", body: valid, status: http.StatusUnauthorized},
		{name: "origin", method: http.MethodPost, route: "/api/run/logs/stream", media: "application/json", bearer: token, origin: "https://attacker.invalid", body: valid, status: http.StatusForbidden},
		{name: "host", method: http.MethodPost, route: "/api/run/logs/stream", media: "application/json", bearer: token, host: "attacker.invalid", body: valid, status: http.StatusForbidden},
		{name: "method", method: http.MethodGet, route: "/api/run/logs/stream", media: "application/json", bearer: token, body: valid, status: http.StatusMethodNotAllowed},
		{name: "query", method: http.MethodPost, route: "/api/run/logs/stream?token=x", media: "application/json", bearer: token, body: valid, status: http.StatusNotFound},
		{name: "media", method: http.MethodPost, route: "/api/run/logs/stream", media: "text/plain", bearer: token, body: valid, status: http.StatusUnsupportedMediaType},
		{name: "unknown", method: http.MethodPost, route: "/api/run/logs/stream", media: "application/json", bearer: token, body: map[string]any{"Project": "project", "Goal": "goal", "Task": "task", "Scope": strings.Repeat("a", 64), "After": "0", "Extra": true}, status: http.StatusBadRequest},
		{name: "large", method: http.MethodPost, route: "/api/run/logs/stream", media: "application/json", bearer: token, body: localRunLogStreamQuery{Project: "project", Goal: "goal", Task: "task", Scope: strings.Repeat("a", localRunLogStreamBytes), After: "0"}, status: http.StatusRequestEntityTooLarge},
		{name: "project", method: http.MethodPost, route: "/api/run/logs/stream", media: "application/json", bearer: token, body: localRunLogStreamQuery{Project: "foreign", Goal: "goal", Task: "task", Scope: strings.Repeat("a", 64), After: "0"}, status: http.StatusForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, _ := json.Marshal(test.body)
			r := httptest.NewRequest(test.method, "http://127.0.0.1:1456"+test.route, bytes.NewReader(raw))
			r.Header.Set("Authorization", "Bearer "+test.bearer)
			if test.origin == "" {
				test.origin = "http://127.0.0.1:1456"
			}
			r.Header.Set("Origin", test.origin)
			if test.host != "" {
				r.Host = test.host
			}
			r.Header.Set("Content-Type", test.media)
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("status=%d body=%q", w.Code, w.Body.String())
			}
		})
	}

	api.mu.Lock()
	var capped []*localRunLogStream
	for range localAPIMaxStreams {
		stream := testRunLogStream()
		api.streams[stream] = struct{}{}
		capped = append(capped, stream)
	}
	api.mu.Unlock()
	w := localRequest(t, api, token, "/api/run/logs/stream", valid)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("session stream cap status=%d", w.Code)
	}
	for _, stream := range capped {
		api.finishRunLogStream(stream)
	}
	api.BeginClose()
	if w := localRequest(t, api, token, "/api/run/logs/stream", valid); w.Code != http.StatusGone {
		t.Fatalf("closed stream admission status=%d", w.Code)
	}
}

func TestLocalAPIRunLogStreamEmitsSealedJSONAndCancelsOnlySubscription(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "stream-claim")
	manifest := admitDetailFixture(t, rt, run)
	snapshot := localResult[localLogsResult](t, api, token, "/api/run/logs/query", localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task})
	snapshot, _ = drainRunLogSnapshot(t, api, token, localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task}, snapshot)
	insertStreamNarration(t, rt, manifest.ID, "line\nevent: scope_reset")

	server := httptest.NewUnstartedServer(api)
	origin := "http://" + server.Listener.Addr().String()
	api.session.origin, api.session.host = origin, server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	query := localRunLogStreamQuery{Project: run.Project, Goal: run.Goal, Task: run.Task, Scope: snapshot.Scope, After: "0"}
	response := requestRunLogStream(t, ctx, origin, token, query)
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	var wire strings.Builder
	readStreamEvent(t, reader, &wire, "ready")
	assertSafeRunLogWire(t, wire.String())
	cursor := streamEventCursor(t, wire.String(), "ready")
	query.After, query.Cursor = "", cursor
	if _, ok := api.openRunLogCursor(query); !ok {
		t.Fatal("server cursor was not sealed to the session and scope")
	}
	cancel()
	_, _ = io.Copy(io.Discard, response.Body)
	waitRunLogStreamReleased(t, api)
	response = requestRunLogStream(t, t.Context(), origin, token, query)
	defer response.Body.Close()
	assertRunLogStreamServerClose(t, api, response.Body)
}

func TestLocalAPIRunLogLoopbackReplayLatency(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "stream-latency")
	manifest := admitDetailFixture(t, rt, run)
	insertStreamNarration(t, rt, manifest.ID, "latency")
	snapshot := localResult[localLogsResult](t, api, token, "/api/run/logs/query", localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task})
	snapshot, _ = drainRunLogSnapshot(t, api, token, localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task}, snapshot)
	server := httptest.NewUnstartedServer(api)
	origin := "http://" + server.Listener.Addr().String()
	api.session.origin, api.session.host = origin, server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	latencies := make([]time.Duration, 0, 50)
	for range 50 {
		ctx, cancel := context.WithCancel(t.Context())
		started := time.Now()
		response := requestRunLogStream(t, ctx, origin, token, localRunLogStreamQuery{Project: run.Project, Goal: run.Goal, Task: run.Task, Scope: snapshot.Scope, After: "0"})
		reader := bufio.NewReader(response.Body)
		var wire strings.Builder
		readStreamEvent(t, reader, &wire, "batch")
		latencies = append(latencies, time.Since(started))
		cancel()
		response.Body.Close()
		waitRunLogStreamReleased(t, api)
	}
	p50, p95 := bridgeDurationPercentile(latencies, 50), bridgeDurationPercentile(latencies, 95)
	t.Logf("samples=%d localapi_replay_to_loopback_receive_p50=%s p95=%s", len(latencies), p50, p95)
}

func bridgeDurationPercentile(values []time.Duration, percentile int) time.Duration {
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	index := (percentile*len(ordered) + 99) / 100
	return ordered[index-1]
}

func requestRunLogStream(t *testing.T, ctx context.Context, origin, token string, query localRunLogStreamQuery) *http.Response {
	t.Helper()
	body, _ := json.Marshal(query)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/run/logs/stream", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Referrer-Policy") != "no-referrer" || response.Header.Get("X-Content-Type-Options") != "nosniff" {
		response.Body.Close()
		t.Fatalf("status=%d headers=%v", response.StatusCode, response.Header)
	}
	return response
}

func assertSafeRunLogWire(t *testing.T, wire string) {
	t.Helper()
	if strings.Count(wire, "event: batch\n") != 1 || strings.Contains(wire, "\nevent: scope_reset\n") || !strings.Contains(wire, `line\nevent: scope_reset`) {
		t.Fatalf("unsafe or missing frame: %q", wire)
	}
}

func waitRunLogStreamReleased(t *testing.T, api *LocalAPI) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		api.mu.RLock()
		active := len(api.streams)
		api.mu.RUnlock()
		if active == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("tab disconnect did not release the stream")
}

func assertRunLogStreamServerClose(t *testing.T, api *LocalAPI, body io.Reader) {
	t.Helper()
	reader := bufio.NewReader(body)
	var wire strings.Builder
	readStreamEvent(t, reader, &wire, "ready")
	closed := make(chan struct{})
	go func() { api.BeginClose(); close(closed) }()
	readStreamEvent(t, reader, &wire, "server_closing")
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("BeginClose did not join the stream")
	}
}

func readStreamEvent(t *testing.T, reader *bufio.Reader, wire *strings.Builder, event string) {
	t.Helper()
	for {
		current := wire.String()
		start := strings.Index(current, "event: "+event+"\n")
		if start >= 0 && strings.Contains(current[start:], "\n\n") {
			return
		}
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		wire.WriteString(line)
	}
}

func insertStreamNarration(t *testing.T, rt *bridgeRuntime, run studio.AgentRunID, text string) {
	t.Helper()
	observation := studio.RunLogPublicObservation{Constituent: "stream-part", Invocation: "stream-invocation", Sequence: 1, Target: "item", TargetID: "stream-item", Kind: "text_append", Text: text}
	payload, _ := json.Marshal([]studio.RunLogPublicObservation{observation})
	constituents, _ := json.Marshal([]string{observation.Constituent})
	digest := sha256.Sum256(payload)
	tx, err := rt.database.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT INTO studio_run_evidence(run_id,command,kind,invocation,reference,digest) VALUES(?,?,?,?,?,?)`, run, "stream-observation", "public_observation", observation.Invocation, "stream-observation", digest[:])
	if err != nil {
		t.Fatal(err)
	}
	sequence, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(`INSERT INTO studio_run_log_observations(sequence,dispatch,target,target_id,constituents,payload,payload_bytes) VALUES(?,?,?,?,?,?,?)`, sequence, "stream-dispatch", observation.Target, observation.TargetID, constituents, payload, len(payload)); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func streamEventCursor(t *testing.T, wire, event string) string {
	t.Helper()
	for _, frame := range strings.Split(wire, "\n\n") {
		if !strings.HasPrefix(frame, "event: "+event+"\n") {
			continue
		}
		var payload struct{ Cursor string }
		if err := json.Unmarshal([]byte(strings.TrimPrefix(strings.SplitN(frame, "\n", 2)[1], "data: ")), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.Cursor
	}
	t.Fatalf("missing %s cursor in %q", event, wire)
	return ""
}

func TestLocalAPIBeginCloseJoinsStreamsBeforeSessionClose(t *testing.T) {
	api, _, _ := localAPIFixture(t, false)
	stream := testRunLogStream()
	api.mu.Lock()
	api.streams[stream] = struct{}{}
	api.mu.Unlock()
	joined := make(chan struct{})
	go func() { api.BeginClose(); close(joined) }()
	select {
	case <-stream.closing:
	case <-time.After(time.Second):
		t.Fatal("close did not signal active stream")
	}
	select {
	case <-stream.context.Done():
	case <-time.After(time.Second):
		t.Fatal("close did not cancel active stream context")
	}
	select {
	case <-joined:
		t.Fatal("close returned before stream joined")
	default:
	}
	api.finishRunLogStream(stream)
	select {
	case <-joined:
	case <-time.After(time.Second):
		t.Fatal("close did not join released stream")
	}
}

func testRunLogStream() *localRunLogStream {
	ctx, cancel := context.WithCancel(context.Background())
	return &localRunLogStream{context: ctx, cancel: cancel, closing: make(chan struct{}), done: make(chan struct{})}
}

type runLogDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
	flushes   int
}

func (w *runLogDeadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func (w *runLogDeadlineRecorder) Flush() { w.flushes++ }

func TestLocalAPIRunLogStreamClearsEveryWriteDeadline(t *testing.T) {
	w := &runLogDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	if err := writeRunLogEvent(w, "ready", struct{}{}); err != nil {
		t.Fatal(err)
	}
	if err := writeRunLogBytes(w, []byte(": heartbeat\n\n")); err != nil {
		t.Fatal(err)
	}
	if len(w.deadlines) != 4 || w.deadlines[0].IsZero() || !w.deadlines[1].IsZero() || w.deadlines[2].IsZero() || !w.deadlines[3].IsZero() || w.flushes != 2 {
		t.Fatalf("deadlines=%v flushes=%d", w.deadlines, w.flushes)
	}
}

func TestLocalAPIRunLogCursorSealsSessionAndScope(t *testing.T) {
	api, token, rt := localAPIFixture(t, false)
	other, _, err := rt.newLocalAPI(api.config, "http://127.0.0.1:1457")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	query := localRunLogStreamQuery{Project: "project", Goal: "goal", Task: "task", Scope: strings.Repeat("a", 64)}
	query.Cursor = api.sealRunLogCursor(query, 42)
	if position, ok := api.openRunLogCursor(query); !ok || position != 42 {
		t.Fatal("same session cursor rejected")
	}
	for _, changed := range []localRunLogStreamQuery{
		{Project: "project", Goal: "goal", Task: "other", Scope: query.Scope, Cursor: query.Cursor},
		{Project: "project", Goal: "goal", Task: "task", Scope: strings.Repeat("b", 64), Cursor: query.Cursor},
	} {
		if _, ok := api.openRunLogCursor(changed); ok {
			t.Fatal("foreign scope cursor accepted", changed)
		}
	}
	if _, ok := other.openRunLogCursor(query); ok {
		t.Fatal("foreign LocalAPI session cursor accepted")
	}
	foreign := query
	foreign.Cursor = other.sealRunLogCursor(foreign, 42)
	if w := localRequest(t, api, token, "/api/run/logs/stream", foreign); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "event: scope_reset\n") {
		t.Fatalf("foreign session cursor was not reset safely: status=%d body=%q", w.Code, w.Body.String())
	}
	replacement := "a"
	if strings.HasSuffix(query.Cursor, replacement) {
		replacement = "b"
	}
	query.Cursor = query.Cursor[:len(query.Cursor)-1] + replacement
	if _, ok := api.openRunLogCursor(query); ok {
		t.Fatal("tampered cursor accepted")
	}
}

func TestLocalAPIRunLogStreamPreservesSequenceAboveJSSafeInteger(t *testing.T) {
	const sequence = int64(1<<53 + 1)
	const decimal = "9007199254740993"
	api, token, rt := localAPIFixture(t, false)
	harnessPublish(t, rt.root.flow)
	run := harnessClaim(t, rt.root.flow, "stream-decimal-sequence")
	manifest := admitDetailFixture(t, rt, run)
	snapshot := localResult[localLogsResult](t, api, token, "/api/run/logs/query", localLogsQuery{Project: run.Project, Goal: run.Goal, Task: run.Task})
	insertBridgeRunLogObservationAt(t, rt, manifest.ID, sequence, "decimal-stream-dispatch")
	server := httptest.NewUnstartedServer(api)
	origin := "http://" + server.Listener.Addr().String()
	api.session.origin, api.session.host = origin, server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	query := localRunLogStreamQuery{Project: run.Project, Goal: run.Goal, Task: run.Task, Scope: snapshot.Scope, After: "0"}
	response := requestRunLogStream(t, t.Context(), origin, token, query)
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	var wire strings.Builder
	readStreamEvent(t, reader, &wire, "ready")
	if !strings.Contains(wire.String(), `"Sequence":"`+decimal+`"`) {
		t.Fatalf("stream rounded sequence: %q", wire.String())
	}
	batchCursor := streamEventCursor(t, wire.String(), "batch")
	readyCursor := streamEventCursor(t, wire.String(), "ready")
	if batchCursor != readyCursor || !strings.HasPrefix(batchCursor, decimal+".") {
		t.Fatalf("cursor did not match exact sequence: batch=%q ready=%q", batchCursor, readyCursor)
	}
}
