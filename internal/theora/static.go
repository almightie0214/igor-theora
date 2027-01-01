package theora

import (
	"bytes"
	"cmp"
	"embed"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
)

//go:embed all:console/dist
var consoleFiles embed.FS

const dist = "console/dist/"
const index = "index.html"

var consoleTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".png":         "image/png",
	".webmanifest": "application/manifest+json",
}

var indexHTML, indexErr = consoleFiles.ReadFile(dist + index)

func (a *consoleAPI) serveConsoleFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	if indexErr != nil {
		http.Error(w, "no web build: npm --prefix web run build", http.StatusServiceUnavailable)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if strings.Contains("/"+name, "/.") {
		http.NotFound(w, r)
		return
	}
	file, err := consoleFiles.Open(dist + name)
	if err == nil {
		defer file.Close()
	}
	// Regular files in embed.FS implement io.ReadSeeker.
	content, ok := file.(io.ReadSeeker)
	if !ok {
		name = index
		// The first paint already has the chosen language, theme and colours. Without a class the page follows the system.
		choices, _ := config.ReadConsole(a.home) // the settings request the page makes shows why a file cannot be read
		tag := `lang="` + string(choices.Language) + `" data-accent="` + choices.Accent + `" data-diff="` + choices.Diff + `"`
		tag += ` data-console="` + w.Header().Get("Theora-Console") + `"`
		if choices.Theme != "system" {
			tag += ` class="` + choices.Theme + `"`
		}
		content = bytes.NewReader(bytes.Replace(indexHTML, []byte(`lang="ko"`), []byte(tag), 1))
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	ext := path.Ext(name)
	// Windows registry MIME entries vary by machine (.js can be text/plain), so known build outputs are fixed here.
	contentType := cmp.Or(consoleTypes[ext], mime.TypeByExtension(ext), "application/octet-stream")
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, name, time.Time{}, content)
}
