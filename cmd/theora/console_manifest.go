package main

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// The manifest lists every embedded size but the apple-touch one, so browsers that build
// taskbar and shortcut icons from it pick a drawn size instead of shrinking a large one.
const consoleAppManifest = `{
  "name": "Theora",
  "short_name": "Theora",
  "id": "/",
  "start_url": "/",
  "scope": "/",
  "display": "standalone",
  "display_override": ["window-controls-overlay"],
  "background_color": "#ffffff",
  "theme_color": "#ffffff",
  "icons": [
    {"src": "/icon-16.png", "sizes": "16x16", "type": "image/png", "purpose": "any"},
    {"src": "/icon-20.png", "sizes": "20x20", "type": "image/png", "purpose": "any"},
    {"src": "/icon-24.png", "sizes": "24x24", "type": "image/png", "purpose": "any"},
    {"src": "/icon-30.png", "sizes": "30x30", "type": "image/png", "purpose": "any"},
    {"src": "/icon-32.png", "sizes": "32x32", "type": "image/png", "purpose": "any"},
    {"src": "/icon-36.png", "sizes": "36x36", "type": "image/png", "purpose": "any"},
    {"src": "/icon-40.png", "sizes": "40x40", "type": "image/png", "purpose": "any"},
    {"src": "/icon-48.png", "sizes": "48x48", "type": "image/png", "purpose": "any"},
    {"src": "/icon-64.png", "sizes": "64x64", "type": "image/png", "purpose": "any"},
    {"src": "/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
    {"src": "/icon-256.png", "sizes": "256x256", "type": "image/png", "purpose": "any"},
    {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"}
  ]
}`

func consoleAppIconSize(path string) int {
	name, ok := strings.CutPrefix(path, "/icon-")
	if !ok {
		return 0
	}
	digits, ok := strings.CutSuffix(name, ".png")
	if !ok {
		return 0
	}
	size, err := strconv.Atoi(digits)
	if err != nil || strconv.Itoa(size) != digits || !slices.Contains(appIconSizes, size) {
		return 0
	}
	return size
}

func consoleAppAsset(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/manifest.webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(consoleAppManifest))
		return true
	case "/favicon.ico":
		return consoleAppImage(w, "image/x-icon", appICO)
	}
	size := consoleAppIconSize(r.URL.Path)
	if size == 0 {
		return false
	}
	return consoleAppImage(w, "image/png", func() ([]byte, error) { return appIcon(size) })
}

func consoleAppImage(w http.ResponseWriter, kind string, load func() ([]byte, error)) bool {
	data, err := load()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Content-Type", kind)
	_, _ = w.Write(data)
	return true
}
