package theora

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// draftRoutes serves the words not sent yet: a conversation's, and without an id the next new conversation's.
func (a *consoleAPI) draftRoutes(mux *http.ServeMux) {
	plain := func(fn endpoint) endpoint { return fn }
	for path, held := range map[string]func(endpoint) endpoint{"/api/drafts": plain, "/api/conversations/{id}/drafts": a.look} {
		mux.HandleFunc("GET "+path, a.jsonHandler(held(func(r *http.Request) (any, error) { return a.db.Drafts(r.PathValue("id")) })))
		mux.HandleFunc("PUT "+path, a.jsonHandler(held(a.changeDrafts)))
		mux.HandleFunc("POST "+path+"/files", a.jsonHandler(held(a.attachFile)))
		mux.HandleFunc("GET "+path+"/files/{name}", func(w http.ResponseWriter, r *http.Request) {
			mime, data, err := a.conversations.DraftFile(r.PathValue("id"), r.PathValue("name"))
			if err != nil {
				a.respond(w, nil, err)
				return
			}
			attached(w, mime, data)
		})
	}
}

func (a *consoleAPI) changeDrafts(r *http.Request) (any, error) {
	var c store.DraftChange
	if err := decode(r, &c, 4<<20); err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	left, turned, err := a.conversations.ChangeDrafts(id, c)
	if err == nil && turned && id != "" {
		a.publishList()
	}
	return left, clientError(err)
}

// attachFile keeps the body as a file for words not sent yet, or for the answer to the open question the path names.
func (a *consoleAPI) attachFile(r *http.Request) (any, error) {
	name := r.URL.Query().Get("name")
	data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, conversation.MaxAttachment))
	if large := new(http.MaxBytesError); errors.As(err, &large) {
		return nil, &apiError{400, lang.Errorf("%s: 파일은 10MiB까지 붙일 수 있음", name)}
	}
	if err != nil {
		return nil, err
	}
	var f store.WordFile
	if ask := r.PathValue("pid"); ask != "" {
		f, err = a.conversations.AttachToAsk(r.Context(), r.PathValue("id"), ask, name, data)
	} else {
		f, err = a.conversations.AttachFile(r.Context(), r.PathValue("id"), name, data)
	}
	return f, clientError(err)
}

func (a *consoleAPI) renameConversation(r *http.Request) (any, error) {
	var b struct{ Title string }
	if err := decode(r, &b, 4096); err != nil {
		return nil, err
	}
	title := strings.Join(strings.Fields(b.Title), " ")
	if title == "" {
		return nil, &apiError{400, lang.Errorf("대화 이름이 비어 있습니다")}
	}
	err := a.db.RenameConversation(r.PathValue("id"), title)
	if err == nil {
		a.publishList()
	}
	return okResult(err)
}

func (a *consoleAPI) pinConversation(r *http.Request) (any, error) {
	var b struct{ Pinned bool }
	if err := decode(r, &b, 1024); err != nil {
		return nil, err
	}
	err := a.db.PinConversation(r.PathValue("id"), b.Pinned)
	if err == nil {
		a.publishList()
	}
	return okResult(err)
}
