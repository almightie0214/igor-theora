package theora

import (
	"net/http"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
)

// sideRoutes are how a person asks something on the side of a conversation. The question then is a conversation too, which
// takes words, stops and changes its model as any other does.
func (a *consoleAPI) sideRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"POST /api/conversations/{id}/side": a.look(a.askOnSide),
		"PUT /api/conversations/{id}/side": a.look(func(r *http.Request) (any, error) {
			var b struct {
				Closed bool `json:"closed"`
			}
			if err := decode(r, &b, 1<<10); err != nil {
				return nil, err
			}
			origin, err := a.conversations.CloseSide(r.PathValue("id"), b.Closed)
			if err != nil {
				return nil, clientError(err)
			}
			a.publishList(origin)
			return okResult(nil)
		}),
		"POST /api/conversations/{id}/grow": a.open(func(r *http.Request) (any, error) {
			origin, err := a.conversations.GrowSide(r.PathValue("id"))
			if err != nil {
				return nil, clientError(err)
			}
			a.publishList(origin)
			return okResult(nil)
		}),
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) askOnSide(r *http.Request) (any, error) {
	var b struct {
		Text     string                 `json:"text"`
		Comments []conversation.Comment `json:"comments"`
		Model    config.ChatTarget      `json:"model"`
	}
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	if err := a.chosenModel(r.Context(), &b.Model); err != nil {
		return nil, err
	}
	words, err := conversation.WithComments(b.Comments, b.Text)
	if err != nil {
		return nil, &apiError{400, err}
	}
	id := r.PathValue("id")
	side, err := a.conversations.AskOnSide(r.Context(), id, words, b.Text, b.Model)
	if err != nil {
		return nil, movedError(err)
	}
	a.publishList(id)
	return map[string]string{"id": side}, nil
}
