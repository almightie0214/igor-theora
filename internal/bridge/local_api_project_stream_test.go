package bridge

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/internal/studio"
)

func TestLocalAPIProjectStreamAdmissionFences(t *testing.T) {
	api, token, _ := localAPIFixture(t)
	for _, test := range []struct {
		name, method, path, body, header, value string
		status                                  int
	}{
		{name: "bearer", header: "Authorization", value: "Bearer invalid", status: 401},
		{name: "origin", header: "Origin", value: "https://attacker.invalid", status: 403},
		{name: "host", header: "Host", value: "attacker.invalid", status: 403},
		{name: "cross-site", header: "Sec-Fetch-Site", value: "cross-site", status: 403},
		{name: "method", method: "GET", status: 405},
		{name: "query", path: "/api/project/changes/stream?token=bad", status: 404},
		{name: "project", body: `{"Project":"foreign"}`, status: 403},
		{name: "empty", body: `{}`, status: 403},
		{name: "field", body: `{"Project":"project","Cursor":"0"}`, status: 400},
		{name: "trailing", body: `{"Project":"project"} {}`, status: 400},
		{name: "media", header: "Content-Type", value: "text/plain", status: 415},
		{name: "size", body: `{"Project":"` + strings.Repeat("a", 5000) + `"}`, status: 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.method == "" {
				test.method = "POST"
			}
			if test.path == "" {
				test.path = "/api/project/changes/stream"
			}
			if test.body == "" {
				test.body = `{"Project":"project"}`
			}
			request := httptest.NewRequest(test.method, "http://127.0.0.1:1456"+test.path, strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("Origin", "http://127.0.0.1:1456")
			request.Header.Set("Content-Type", "application/json")
			if test.header == "Host" {
				request.Host = test.value
			} else if test.header != "" {
				request.Header.Set(test.header, test.value)
			}
			response := httptest.NewRecorder()
			api.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body)
			}
		})
	}
	streams := make([]*localRunLogStream, localAPIMaxStreams)
	for i := range streams {
		var status int
		streams[i], status = api.admitRunLogStream(t.Context())
		if status != 0 {
			t.Fatal(status)
		}
	}
	query := localProjectStreamQuery{Project: "project"}
	if w := localRequest(t, api, token, "/api/project/changes/stream", query); w.Code != 429 {
		t.Fatal(w.Code)
	}
	for _, stream := range streams {
		api.finishRunLogStream(stream)
	}
	api.BeginClose()
	if w := localRequest(t, api, token, "/api/project/changes/stream", query); w.Code != 410 {
		t.Fatal(w.Code)
	}
}

// Mutating inside ready's Write deliberately races the initial query handoff.
// The owner registration must already exist before any ready bytes are written.
func TestLocalAPIProjectStreamRegistersBeforeReady(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	request := httptest.NewRequest("POST", "http://127.0.0.1:1456/api/project/changes/stream", strings.NewReader(`{"Project":"project"}`)).WithContext(ctx)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Origin", "http://127.0.0.1:1456")
	request.Header.Set("Content-Type", "application/json")
	response := &projectStreamRaceWriter{ResponseRecorder: httptest.NewRecorder()}
	response.onWrite = func(raw []byte) {
		if bytes.Contains(raw, []byte("event: ready")) {
			if _, err := rt.agents.store.CreateOAuthAccount(t.Context(), studio.OperatorAccountCommand{Command: "ready-race", Name: "account"}); err != nil {
				t.Fatal(err)
			}
		}
		if bytes.Contains(raw, []byte("event: changed")) {
			cancel()
		}
	}
	api.ServeHTTP(response, request)
	if response.Body.String() != "event: ready\ndata: {}\n\nevent: changed\ndata: {\"Scopes\":[\"accounts\"]}\n\n" {
		t.Fatalf("wire=%q", response.Body.String())
	}
	waitRunLogStreamReleased(t, api)
}

type projectStreamRaceWriter struct {
	*httptest.ResponseRecorder
	onWrite func([]byte)
}

func (w *projectStreamRaceWriter) Write(raw []byte) (int, error) {
	if w.onWrite != nil {
		w.onWrite(raw)
	}
	return w.ResponseRecorder.Write(raw)
}

func TestLocalAPIProjectStreamReconnectAndServerClose(t *testing.T) {
	api, token, rt := localAPIFixture(t)
	server := httptest.NewUnstartedServer(api)
	origin := "http://" + server.Listener.Addr().String()
	api.session.origin, api.session.host = origin, server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	response := requestProjectStream(t, ctx, origin, token)
	reader := bufio.NewReader(response.Body)
	var wire strings.Builder
	readStreamEvent(t, reader, &wire, "ready")
	// Commands from another window/owner caller invalidate without LocalAPI.changed.
	if _, err := rt.agents.store.CreateOAuthAccount(t.Context(), studio.OperatorAccountCommand{Command: "external", Name: "external"}); err != nil {
		t.Fatal(err)
	}
	readStreamEvent(t, reader, &wire, "changed")
	if wire.String() != "event: ready\ndata: {}\n\nevent: changed\ndata: {\"Scopes\":[\"accounts\"]}\n\n" {
		t.Fatalf("wire=%q", wire.String())
	}
	response.Body.Close()
	waitRunLogStreamReleased(t, api)
	// No cursor or server snapshot: a new connection always starts with ready.
	response = requestProjectStream(t, ctx, origin, token)
	defer response.Body.Close()
	assertRunLogStreamServerClose(t, api, response.Body)
}

func requestProjectStream(t *testing.T, ctx context.Context, origin, token string) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, "POST", origin+"/api/project/changes/stream", strings.NewReader(`{"Project":"project"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Origin", origin)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 || response.Header.Get("Content-Type") != "text/event-stream" {
		response.Body.Close()
		t.Fatalf("status=%d headers=%v", response.StatusCode, response.Header)
	}
	return response
}

func TestSessionMetadataChangesOnlyOnChangedObservation(t *testing.T) {
	session := &developmentSession{}
	changed := session.metadata.observe()
	session.record("waiting", nil, nil, 0)
	select {
	case <-changed:
	default:
		t.Fatal("session change not signaled")
	}
	changed = session.metadata.observe()
	session.record("waiting", nil, nil, 0)
	select {
	case <-changed:
		t.Fatal("unchanged observation invalidated")
	default:
	}
}
