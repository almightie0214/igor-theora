package main

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/lang"
)

var consoleFiles fs.FS = console.Files

func consoleAssetRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/inbox", method: http.MethodGet, shell: true},
		{match: consoleGoalPageAddress, method: http.MethodGet, shell: true},
		{path: "/visual", method: http.MethodGet, serve: consoleAssetRead},
		{match: func(path string) bool { return console.AssetKnown(consoleFiles, path) }, method: http.MethodGet, serve: consoleAssetRead},
	}
}

func consoleGoalPageAddress(path string) bool {
	id, ok := strings.CutPrefix(path, "/goal/")
	if !ok || id == "" || strings.Contains(id, "/") {
		return false
	}
	switch id {
	case "add", "close", "revert", "stop":
		return false
	default:
		return true
	}
}

func consoleAssetRead(w http.ResponseWriter, r *http.Request, target consoleTarget, _ *consoleControl) {
	if r.URL.Path == "/visual" {
		w.Header().Set("Content-Security-Policy", "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:")
		consoleAsset(w, r, target.Path, "visual.html", "text/html; charset=utf-8")
		return
	}
	if r.URL.Path == "/static/lang.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(console.LanguageModule(lang.Current()))
		return
	}
	console.ServeAsset(w, r, consoleFiles)
}

func consoleAcceptsHTML(header string) bool {
	for _, part := range strings.Split(header, ",") {
		media := strings.TrimSpace(part)
		if cut := strings.IndexByte(media, ';'); cut >= 0 {
			media = strings.TrimSpace(media[:cut])
		}
		if strings.EqualFold(media, "text/html") {
			return true
		}
	}
	return false
}

func consoleAsset(w http.ResponseWriter, r *http.Request, project, name, media string) {
	var (
		data []byte
		err  error
	)
	if name == "index.html" {
		data, err = console.IndexBytes(consoleFiles)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Security-Policy", console.IndexCSP())
		w.Header().Set("Cache-Control", "no-store")
	} else {
		data, err = console.DistFile(consoleFiles, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(data)
}
