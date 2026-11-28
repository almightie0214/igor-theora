package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func caseTellCLIAndUI(t *testing.T) {
	testHome(t)
	for _, tc := range []uiPostCase{
		{"tell", "running", "G-1/T-1", "hello", 200},
		{"tell", "blocked", "G-1/T-1", "hello", 200},
		{"tell", "ready", "G-1/T-99", "hello", 409},
		{"tell", "running", "G-1/T-1", " \t", 400},
		{"tell", "running", "bad", "hello", 400},
	} {
		t.Run(tc.state+tc.target+tc.text, func(t *testing.T) { checkUIPostMatchesCLI(t, tc) })
	}
	dir, s := projectStore(t)
	seedTask(t, s)
	for _, tc := range []struct {
		method, origin, media, body string
		code                        int
	}{
		{"POST", "http://evil.example", "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=hi", 403},
		{"GET", "", "", "", 405},
		{"POST", "", "application/json", `{}`, 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=hi&text=again", 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=G-1%2FT-1&text=hi&extra=x", 400},
		{"POST", "", "application/x-www-form-urlencoded", "task=G-1%2FT-1", 400},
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
