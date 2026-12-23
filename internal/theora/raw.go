package theora

import (
	"cmp"
	"io/fs"
	"mime"
	"net/http"
	"os"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
)

// rawFile serves a file of the computer as it is, or the part of it that was asked for.
// A page or an SVG opened from this address could call the console with the person's
// cookie, so what is not known to run nothing is only downloaded.
func (a *consoleAPI) rawFile(w http.ResponseWriter, r *http.Request) {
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
	kind := conversation.ShownType(info.Name())
	if kind == "" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	}
	w.Header().Set("Content-Type", cmp.Or(kind, "application/octet-stream"))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
