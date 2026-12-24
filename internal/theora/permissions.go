package theora

import (
	"net/http"
	"strconv"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

func (a *consoleAPI) permissionRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"GET /api/permissions":        func(*http.Request) (any, error) { return a.conversations.Permissions() },
		"GET /api/permissions/check":  a.checkRules,
		"POST /api/permissions":       a.addRule,
		"DELETE /api/permissions/{n}": a.deleteRule,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

func (a *consoleAPI) checkRules(r *http.Request) (any, error) {
	q := r.URL.Query()
	c, err := a.conversations.CheckRules(q.Get("repo"), q.Get("mode"), q.Get("plans") == "1", q.Get("action"), q.Get("target"))
	return c, clientError(err)
}

func (a *consoleAPI) addRule(r *http.Request) (any, error) {
	var b permission.Rule
	if err := decode(r, &b, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.AddRule(b))
}

func (a *consoleAPI) deleteRule(r *http.Request) (any, error) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return nil, &apiError{400, lang.Errorf("잘못된 규칙 번호")}
	}
	var expected permission.Rule
	if err := decode(r, &expected, 1<<20); err != nil {
		return nil, err
	}
	return okResult(a.conversations.DeleteRule(n, expected))
}
