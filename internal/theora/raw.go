package theora

import (
	"bytes"
	"cmp"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"time"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
)

// rawFile serves a file of the computer as it is, or the part of it that was asked for.
// A page or an SVG opened from this address could call the console with the person's
// cookie, so what is not known to run nothing is only downloaded.
func (a *consoleAPI) rawFile(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("range") {
		a.rawSide(w, r)
		return
	}
	var f *os.File
	var info fs.FileInfo
	// A player that waits keeps its connection for as long as it likes, so the conversation is not held meanwhile.
	_, err := a.look(func(r *http.Request) (any, error) {
		path, err := a.conversations.FilePath(r.PathValue("id"), r.URL.Query().Get("path"))
		if err != nil {
			return nil, clientError(err)
		}
		f, info, err = fileio.OpenRegular(path)
		return nil, clientError(err)
	})(r)
	if err != nil {
		a.respond(w, nil, err)
		return
	}
	defer f.Close()
	serveRaw(w, r, info.Name(), info.ModTime(), f)
}

// rawSide serves a file as it was before or after a change, to compare two pictures.
func (a *consoleAPI) rawSide(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data, err := a.look(func(r *http.Request) (any, error) {
		return a.conversations.Side(r.Context(), r.PathValue("id"), q.Get("range"), q.Get("path"), q.Get("side") == "after")
	})(r)
	if err != nil {
		a.respond(w, nil, clientError(err))
		return
	}
	serveRaw(w, r, path.Base(q.Get("path")), time.Time{}, bytes.NewReader(data.([]byte)))
}

func serveRaw(w http.ResponseWriter, r *http.Request, name string, at time.Time, data io.ReadSeeker) {
	kind := conversation.ShownType(name)
	if kind == "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	w.Header().Set("Content-Type", cmp.Or(kind, "application/octet-stream"))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", at, data)
}
