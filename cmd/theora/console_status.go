package main

import (
	"bytes"
	"net/http"
	"strings"
)

func consoleStatusRoutes() []consoleRoute {
	return []consoleRoute{{match: func(path string) bool {
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		return parts[0] == "status" && (len(parts) == 1 || len(parts) == 2 && parts[1] != "")
	}, method: http.MethodGet, serve: func(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		var output bytes.Buffer
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if err := statusOutput(r.Context(), target.Store, parts[1:], &output, target.Path); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write(output.Bytes())
	}}}
}
