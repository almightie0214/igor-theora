package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/lang"
)

// The manifest lists every embedded size but the apple-touch one, so browsers that build
// taskbar and shortcut icons from it pick a drawn size instead of shrinking a large one.
var consoleAppManifest = fmt.Sprintf(`{
  "name": "Theora",
  "short_name": "Theora",
  "id": "/",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "background_color": "#ffffff",
  "theme_color": "#ffffff",
  "icons": [%s]
}`, consoleAppManifestIcons())

func consoleManifestRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/manifest.webmanifest", method: http.MethodGet, serve: consoleManifestRead},
		{path: "/push-worker.js", method: http.MethodGet, serve: consoleManifestRead},
		{match: func(path string) bool { return consoleAppIconSize(path) != 0 }, method: http.MethodGet, serve: consoleManifestRead},
	}
}

func consoleManifestRead(w http.ResponseWriter, r *http.Request, _ consoleTarget, _ *consoleControl) {
	consoleAppAsset(w, r)
}

func consoleAppManifestIcons() string {
	var icons []string
	for _, size := range appIconSizes {
		if size != 180 {
			icons = append(icons, fmt.Sprintf(`{"src": "/icon-%d.png", "sizes": "%dx%d", "type": "image/png", "purpose": "any"}`, size, size, size))
		}
	}
	return strings.Join(icons, ", ")
}

func consoleAppIconSize(path string) int {
	for _, size := range appIconSizes {
		if path == "/icon-"+strconv.Itoa(size)+".png" {
			return size
		}
	}
	return 0
}

func consoleAppAsset(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/push-worker.js" {
		data, err := console.AssetBytes(console.Files, "push-worker.js")
		if err != nil {
			http.NotFound(w, r)
			return true
		}
		text, _ := json.Marshal(lang.Text(lang.Current(), "Theora에 새 알림이 있습니다"))
		data = bytes.Replace(data, []byte(`"Theora에 새 알림이 있습니다"`), text, 1)
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(data)
		return true
	}
	if r.URL.Path == "/manifest.webmanifest" {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(consoleAppManifest))
		return true
	}
	size := consoleAppIconSize(r.URL.Path)
	if size == 0 {
		return false
	}
	data, err := appIcon(size)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
	return true
}
