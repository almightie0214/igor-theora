package main

import (
	"embed"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

//go:embed brand/icon-*.png
var brandIcons embed.FS

var consoleIconSizes = []int{16, 20, 24, 30, 32, 36, 40, 48, 64, 180, 192, 256, 512}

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
		{match: func(path string) bool { return consoleAppIconSize(path) != 0 }, method: http.MethodGet, serve: consoleManifestRead},
	}
}

func consoleManifestRead(w http.ResponseWriter, r *http.Request, _ consoleTarget, _ *consoleControl) {
	consoleAppAsset(w, r)
}

func consoleAppManifestIcons() string {
	var icons []string
	for _, size := range consoleIconSizes {
		if size != 180 {
			icons = append(icons, fmt.Sprintf(`{"src": "/icon-%d.png", "sizes": "%dx%d", "type": "image/png", "purpose": "any"}`, size, size, size))
		}
	}
	return strings.Join(icons, ", ")
}

func consoleAppIconSize(path string) int {
	for _, size := range consoleIconSizes {
		if path == "/icon-"+strconv.Itoa(size)+".png" {
			return size
		}
	}
	return 0
}

func consoleAppAsset(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/manifest.webmanifest" {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(consoleAppManifest))
		return true
	}
	size := consoleAppIconSize(r.URL.Path)
	if size == 0 {
		return false
	}
	data, err := brandIcons.ReadFile(fmt.Sprintf("brand/icon-%d.png", size))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
	return true
}
