package main

import (
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleAssetRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/visual", method: http.MethodGet, serve: consoleAssetRead},
		{match: func(path string) bool { return console.StaticKnown(console.Files, path) }, method: http.MethodGet, serve: consoleAssetRead},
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
	console.ServeStatic(w, r, console.Files)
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
	data, err := console.AssetBytes(console.Files, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if name == "index.html" {
		w.Header().Set("Content-Security-Policy", console.IndexCSP())
		data, err = console.LanguagePage(data, lang.Current())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(data)
}
