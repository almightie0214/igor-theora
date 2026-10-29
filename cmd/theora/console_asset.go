package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

//go:embed console
var consoleFiles embed.FS

func consoleAssetRoutes() []consoleRoute {
	return []consoleRoute{
		{path: "/visual", method: http.MethodGet, serve: consoleAssetRead},
		{match: func(path string) bool { return consoleStaticKnown(consoleFiles, path) }, method: http.MethodGet, serve: consoleAssetRead},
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
		_, _ = w.Write(consoleLanguageModule(lang.Current()))
		return
	}
	consoleServeStatic(w, r, consoleFiles)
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
	data, err := consoleAssetBytes(consoleFiles, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if name == "index.html" {
		data, err = consoleLanguagePage(data, lang.Current())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(data)
}

func consoleLanguagePage(data []byte, code string) ([]byte, error) {
	page, err := template.New("index").Funcs(template.FuncMap{"t": func(id string) string { return lang.Text(code, id) }}).Parse(string(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = page.Execute(&out, struct{ Language string }{code})
	return out.Bytes(), err
}

func consoleLanguageModule(code string) []byte {
	table, _ := json.Marshal(lang.Table(code))
	value, _ := json.Marshal(code)
	languages, _ := json.Marshal(lang.Languages())
	return []byte("export const dictionary=" + string(table) + ";\nexport const langCode=" + string(value) + ";\nexport const languages=" + string(languages) + ";\nexport function t(id,...args){return (Object.hasOwn(dictionary,id)?dictionary[id]:id).replace(/\\{(\\d+)\\}/g,(match,n)=>args[n]===undefined?match:String(args[n]));}\n")
}

func consoleAssetBytes(fsys fs.FS, name string) ([]byte, error) {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return nil, fs.ErrNotExist
	}
	dir := "console/" + name + ".d"
	entries, err := fs.ReadDir(fsys, dir)
	if err == nil {
		return consoleJoinFiles(fsys, dir, entries)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return fs.ReadFile(fsys, "console/"+name)
}

func consoleJoinFiles(fsys fs.FS, dir string, entries []fs.DirEntry) ([]byte, error) {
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

func consoleAssetType(name string) string {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") {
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

func consoleStaticKnown(fsys fs.FS, requestPath string) bool {
	if requestPath == "/static/lang.js" {
		return true
	}
	name, ok := strings.CutPrefix(requestPath, "/static/")
	if !ok || consoleAssetType(name) == "" {
		return false
	}
	return consoleAssetPresent(fsys, name)
}

func consoleAssetPresent(fsys fs.FS, name string) bool {
	if _, err := fs.Stat(fsys, "console/"+name+".d"); err == nil {
		return true
	}
	_, err := fs.Stat(fsys, "console/"+name)
	return err == nil
}

func consoleServeStatic(w http.ResponseWriter, r *http.Request, fsys fs.FS) bool {
	name, ok := strings.CutPrefix(r.URL.Path, "/static/")
	if !ok {
		return false
	}
	data, err := consoleAssetBytes(fsys, name)
	media := consoleAssetType(name)
	if media == "" || err != nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", media)
	_, _ = w.Write(data)
	return true
}
