package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func servedConsoleText(t *testing.T, h http.Handler, path string) string {
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "http://localhost:1234"+path, nil))
	if r.Code != http.StatusOK {
		t.Fatal(path, r.Code, r.Body)
	}
	return r.Body.String()
}
