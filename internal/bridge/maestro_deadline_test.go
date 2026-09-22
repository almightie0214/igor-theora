package bridge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMaestroCommandOutlastsServerWriteTimeout(t *testing.T) {
	const route = "/internal/maestro/investigation/apply"
	handler := &LocalAPI{config: LocalAPIConfig{Project: "project"}, routes: map[string]localRoute{
		route: {execute: func(ctx context.Context, _ []byte) (any, error) {
			select {
			case <-time.After(100 * time.Millisecond):
				return struct{}{}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}},
	}}
	server := httptest.NewUnstartedServer(handler)
	origin := "http://" + server.Listener.Addr().String()
	session, token, err := NewOperatorCommands(nil, origin)
	if err != nil {
		t.Fatal(err)
	}
	handler.session = session
	server.Config.WriteTimeout = 20 * time.Millisecond
	server.Start()
	defer server.Close()
	request, err := http.NewRequest("POST", origin+route, strings.NewReader(`{"Project":"project"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", origin)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.ReadAll(response.Body); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("response status=%d error=%v", response.StatusCode, err)
	}
}

type maestroDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (w *maestroDeadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

func TestMaestroWriteDeadlineRequiresAuthenticatedScopedCommand(t *testing.T) {
	const origin = "http://127.0.0.1:12345"
	const privateRoute = "/internal/maestro/investigation/query"
	const publicRoute = "/api/flow/tasks/query"
	session, token, err := NewOperatorCommands(nil, origin)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, path, bearer, body string
		status, deadlines        int
	}{
		{"private", privateRoute, token, `{"Project":"project"}`, 200, 2},
		{"public", publicRoute, token, `{"Project":"project"}`, 200, 0},
		{"unauthorized", privateRoute, "other", `{"Project":"project"}`, 401, 0},
		{"scope", privateRoute, token, `{"Project":"other"}`, 403, 0},
		{"invalid_json", privateRoute, token, `{`, 400, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := &maestroDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			route := localRoute{execute: func(context.Context, []byte) (any, error) {
				if test.deadlines != 0 && (len(w.deadlines) != 1 || !w.deadlines[0].IsZero()) {
					t.Fatal("owner work still has the server write deadline")
				}
				return struct{}{}, nil
			}}
			handler := &LocalAPI{session: session, config: LocalAPIConfig{Project: "project"}, routes: map[string]localRoute{privateRoute: route, publicRoute: route}}
			request := httptest.NewRequest("POST", origin+test.path, strings.NewReader(test.body))
			request.Header.Set("Origin", origin)
			request.Header.Set("Authorization", "Bearer "+test.bearer)
			request.Header.Set("Content-Type", "application/json")
			before := time.Now()
			handler.ServeHTTP(w, request)
			if w.Code != test.status || len(w.deadlines) != test.deadlines {
				t.Fatalf("status=%d deadlines=%v", w.Code, w.deadlines)
			}
			if test.deadlines != 0 && w.deadlines[1].Before(before.Add(30*time.Second)) {
				t.Fatal("response write budget not restored")
			}
		})
	}
}
