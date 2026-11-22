// Package console embeds the built web console assets served by theora ui.
package console

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// ErrNoWebBuild reports that cmd/theora/console/dist has no built index.html.
var ErrNoWebBuild = errors.New("웹 빌드 없음")

// Files is the embedded dist directory produced by npm run build in web/.
//
//go:embed all:dist
var Files embed.FS

var pageHash, styleHash, hashError = Hashes(Files)

// PageHashes returns the embedded tree's process-wide page and style revisions.
func PageHashes() (string, string, error) {
	return pageHash, styleHash, hashError
}

// CheckBuild verifies that a built web console index.html is present in fsys.
func CheckBuild(fsys fs.FS) error {
	if _, err := fs.Stat(fsys, "dist/index.html"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNoWebBuild
		}
		return err
	}
	return nil
}

// IndexBytes reads the built index.html from fsys.
func IndexBytes(fsys fs.FS) ([]byte, error) {
	data, err := fs.ReadFile(fsys, "dist/index.html")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoWebBuild
	}
	return data, err
}

// DistFile reads a clean relative file inside dist/.
func DistFile(fsys fs.FS, name string) ([]byte, error) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || path.Clean(name) != name || strings.HasPrefix(name, "..") || name == ".keep" {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(fsys, "dist/"+name)
}

// AssetType is the media type of a servable /assets/<name> file, or empty when it is not servable.
func AssetType(name string) string {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return ""
	}
	switch path.Ext(name) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	default:
		return ""
	}
}

func assetRel(requestPath string) (string, bool) {
	name, ok := strings.CutPrefix(requestPath, "/assets/")
	if !ok || name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", false
	}
	return "assets/" + name, true
}

// AssetKnown reports whether a request path is a known static or built console asset.
func AssetKnown(fsys fs.FS, requestPath string) bool {
	if requestPath == "/static/lang.js" {
		return true
	}
	rel, ok := assetRel(requestPath)
	if !ok || AssetType(path.Base(rel)) == "" {
		return false
	}
	info, err := fs.Stat(fsys, "dist/"+rel)
	return err == nil && !info.IsDir()
}

// ServeAsset writes /assets/<name> from fsys and reports whether the path belonged to it.
func ServeAsset(w http.ResponseWriter, r *http.Request, fsys fs.FS) bool {
	rel, ok := assetRel(r.URL.Path)
	if !ok {
		return false
	}
	media := AssetType(path.Base(rel))
	data, err := DistFile(fsys, rel)
	if media == "" || err != nil {
		http.NotFound(w, r)
		return true
	}
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", media)
	if staticETagMatches(r.Header.Values("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	_, _ = w.Write(data)
	return true
}

func staticETagMatches(values []string, etag string) bool {
	for _, value := range values {
		for _, candidate := range strings.Split(value, ",") {
			candidate = strings.TrimSpace(candidate)
			if candidate == "*" || strings.TrimPrefix(candidate, "W/") == etag {
				return true
			}
		}
	}
	return false
}

// Hashes identifies the served page and style so an open screen reloads on a changed asset.
// Missing dist/index.html returns empty revisions without error so non-UI commands still start.
func Hashes(fsys fs.FS) (string, string, error) {
	if err := CheckBuild(fsys); errors.Is(err, ErrNoWebBuild) {
		return "", "", nil
	} else if err != nil {
		return "", "", err
	}
	var page, style []byte
	err := fs.WalkDir(fsys, "dist", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || name == "dist/.keep" {
			return err
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		asset := "console/" + name
		if path.Ext(name) == ".css" {
			style = append(append(style, asset...), data...)
			return nil
		}
		page = append(append(page, asset...), data...)
		return nil
	})
	if err != nil {
		return "", "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(page)), fmt.Sprintf("%x", sha256.Sum256(style)), nil
}
