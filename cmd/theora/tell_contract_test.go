package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func caseTellCLIAndUI(t *testing.T) {
	t.Parallel()
	for _, tc := range []uiPostCase{
		{"tell", "running", "g/t", "hello", 200},
		{"tell", "blocked", "g/t", "hello", 200},
		{"tell", "ready", "g/missing", "hello", 409},
		{"tell", "running", "g/t", " \t", 400},
		{"tell", "running", "bad", "hello", 400},
	} {
		t.Run(tc.state+tc.target+tc.text, func(t *testing.T) { checkUIPostMatchesCLI(t, tc) })
	}
	dir, s := projectStore(t)
	seedTask(t, s)
	code, _, _ := invoke(t, dir, "task", "tell", "g/t", "hello")
	if code != 1 {
		t.Fatalf("unstarted tell exit = %d", code)
	}
	for _, tc := range []struct {
		method, origin, media, body string
		code                        int
	}{
		{"POST", "http://localhost:7470", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi", 409},
		{"POST", "http://evil.example", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi", 403},
		{"GET", "", "", "", 405},
		{"POST", "", "application/json", `{}`, 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi&text=again", 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=g%2Ft&text=hi&extra=x", 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=g%2Ft", 400},
	} {
		req := httptest.NewRequest(tc.method, "http://127.0.0.1:7470/task/tell", strings.NewReader(tc.body))
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		req.Header.Set("Content-Type", tc.media)
		resp := httptest.NewRecorder()
		uiHandler(s, dir, "127.0.0.1:7470", testWakeAddress(t)).ServeHTTP(resp, req)
		if resp.Code != tc.code {
			t.Fatalf("tell HTTP %+v: %d %s", tc, resp.Code, resp.Body.String())
		}
	}
}
