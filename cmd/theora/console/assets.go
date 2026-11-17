// Package console holds the browser assets of the console screen together with the
// assembly that serving them and the screen scenarios share.
package console

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"
)

// Files is the embedded screen tree, rooted at this package directory. Every asset the
// server answers is here or in the pinned Web Awesome tree; *.d bundles join fragments in name order.
//
//go:embed *.html *.js *.css.d *.js.d *.svg *.txt webawesome
var Files embed.FS

var pageHash, styleHash, hashError = Hashes(Files)

// PageHashes returns the embedded tree's process-wide page and style revisions.
func PageHashes() (string, string, error) {
	return pageHash, styleHash, hashError
}

// AssetBytes is one asset's bytes: a bundle directory if it exists, else the single file.
func AssetBytes(fsys fs.FS, name string) ([]byte, error) {
	if webAwesomeAsset(name) {
		return fs.ReadFile(fsys, name)
	}
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return nil, fs.ErrNotExist
	}
	dir := name + ".d"
	entries, err := fs.ReadDir(fsys, dir)
	if err == nil {
		return JoinFiles(fsys, dir, entries)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return fs.ReadFile(fsys, name)
}

func JoinFiles(fsys fs.FS, dir string, entries []fs.DirEntry) ([]byte, error) {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	var out []byte
	for _, name := range names {
		data, err := fs.ReadFile(fsys, dir+"/"+name)
		if err != nil {
			return nil, err
		}
		out = append(out, data...)
	}
	return out, nil
}

// AssetType is the media type of a servable asset name, or empty when it is not servable.
func AssetType(name string) string {
	if !webAwesomeAsset(name) && (name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\")) {
		return ""
	}
	switch path.Ext(name) {
	case ".css":
		return "text/css; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	default:
		return ""
	}
}

func webAwesomeAsset(name string) bool {
	return strings.HasPrefix(name, "webawesome/3.14.0/") && fs.ValidPath(name) &&
		!strings.Contains(name, "\\") && !strings.Contains(name, "..") &&
		(path.Ext(name) == ".js" || path.Ext(name) == ".css")
}

// StaticKnown reports whether a request path is an asset the server answers.
func StaticKnown(fsys fs.FS, requestPath string) bool {
	if requestPath == "/static/lang.js" {
		return true
	}
	name, ok := strings.CutPrefix(requestPath, "/static/")
	if !ok || AssetType(name) == "" {
		return false
	}
	return assetPresent(fsys, name)
}

func assetPresent(fsys fs.FS, name string) bool {
	if _, err := fs.Stat(fsys, name+".d"); err == nil {
		return true
	}
	_, err := fs.Stat(fsys, name)
	return err == nil
}

// ServeStatic writes /static/<name> from fsys and reports whether the path belonged to it.
func ServeStatic(w http.ResponseWriter, r *http.Request, fsys fs.FS) bool {
	name, ok := strings.CutPrefix(r.URL.Path, "/static/")
	if !ok {
		return false
	}
	data, err := AssetBytes(fsys, name)
	media := AssetType(name)
	if media == "" || err != nil {
		http.NotFound(w, r)
		return true
	}
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256(data))
	w.Header().Set("Cache-Control", "no-cache")
	version := pageHash
	if name == "console.css" {
		version = styleHash
	}
	if webAwesomeAsset(name) || (hashError == nil && version != "" && r.URL.Query().Get("v") == version) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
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
// Style fragments are in the console.css bundle, so they change only ui_style; other files are hashed by path and content into ui_page.
func Hashes(fsys fs.FS) (string, string, error) {
	styleBytes, err := AssetBytes(fsys, "console.css")
	if err != nil {
		return "", "", err
	}
	var page, style []byte
	err = fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		// ui_page and ui_style only say whether the served tree changed, so the hash input is
		// each asset's path under the console root, independent of where that tree lives.
		asset := "console/" + name
		if strings.HasPrefix(name, "console.css.d/") {
			style = append(style, asset...)
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		page = append(append(page, asset...), data...)
		return nil
	})
	if err != nil {
		return "", "", err
	}
	style = append(style, styleBytes...)
	return fmt.Sprintf("%x", sha256.Sum256(page)), fmt.Sprintf("%x", sha256.Sum256(style)), nil
}
