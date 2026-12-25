package theora

import (
	"encoding/json"
	"net/http"
	"os"
)

// layoutRoutes serves the tabs a window was last left with, one set for wide windows and one for phones. The other
// windows are not told of a change: each keeps its own tabs as long as it is open.
func (a *consoleAPI) layoutRoutes(mux *http.ServeMux) {
	for method, fn := range map[string]func(r *http.Request, screen string) (any, error){
		"GET": func(_ *http.Request, screen string) (any, error) { return a.db.Layout(screen) },
		"PUT": func(r *http.Request, screen string) (any, error) {
			var body json.RawMessage
			if err := decode(r, &body, 256<<10); err != nil {
				return nil, err
			}
			return okResult(a.db.SaveLayout(screen, body))
		},
	} {
		mux.HandleFunc(method+" /api/layouts/{screen}", a.jsonHandler(func(r *http.Request) (any, error) {
			screen := r.PathValue("screen")
			if screen != "wide" && screen != "phone" {
				return nil, os.ErrNotExist
			}
			return fn(r, screen)
		}))
	}
}
