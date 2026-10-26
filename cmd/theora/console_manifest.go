package main

import "net/http"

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
    {"src": "/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
    {"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"}
  ]
}`

func consoleAppIconSize(path string) int {
	switch path {
	case "/icon-180.png":
		return 180
	case "/icon-192.png":
		return 192
	case "/icon-512.png":
		return 512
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
	data, err := appIcon(size)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
	return true
}
