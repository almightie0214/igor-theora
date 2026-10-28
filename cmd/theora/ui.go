package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

func uiCommand(ctx context.Context, command, project, wakeAt string) error {
	if command == "ui stop" {
		return stopUI(ctx, project)
	}
	return ui(ctx, project, wakeAt)
}

func ui(ctx context.Context, project, wakeAt string) error {
	return uiAtAddress(ctx, project, "127.0.0.1:7470", wakeAt)
}

func uiAtAddress(ctx context.Context, project, address, wakeAt string) (err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	return serveConsole(ctx, s, project, address, wakeAt)
}

func uiHandler(s *store.Store, project, address, wakeAt string) http.Handler {
	return uiHandlerSignals(s, project, address, wakeAt, newConsoleSignals(context.Background()))
}

func uiHandlerSignals(s *store.Store, project, address, wakeAt string, signals *consoleSignals) http.Handler {
	return uiHandlerControl(s, project, address, wakeAt, signals, newConsoleControl(context.Background(), project, wakeAt, signals))
}

func uiHandlerControl(s *store.Store, project, address, wakeAt string, signals *consoleSignals, control *consoleControl) http.Handler {
	_, port, _ := net.SplitHostPort(address)
	local, named := "127.0.0.1:"+port, "localhost:"+port
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		tailnet := strings.HasSuffix(strings.ToLower(r.Host), ".ts.net")
		if r.Header.Get("Tailscale-Funnel-Request") != "" || r.Host != local && r.Host != named && !tailnet {
			uiRequestError(w, r, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && !uiOriginAllowed(r, local, named, tailnet) {
			uiRequestError(w, r, "forbidden origin", http.StatusForbidden)
			return
		}
		method := uiMethod(r.URL.Path)
		if !uiAllows(method, r.Method) {
			w.Header().Set("Allow", method)
			uiRequestError(w, r, method+" only", http.StatusMethodNotAllowed)
			return
		}
		if !uiKnownPath(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/run" {
			w.Header().Set("Theora-Binary", control.binary)
		}
		if control.ownedRequest(w, r, s) {
			return
		}
		if r.Method == http.MethodPost {
			consoleProjectWrite(w, r, s, project, wakeAt, control)
			return
		}
		if r.URL.Path == "/events" {
			signals.projectStream(w, r, project)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/design/stream/") {
			r = r.WithContext(context.WithValue(r.Context(), designStreamSource{}, designStreamSource{signals: signals}))
		}
		uiRead(w, r, s, project)
	})
}

func uiOriginAllowed(r *http.Request, local, named string, tailnet bool) bool {
	origins, present := r.Header["Origin"]
	if !present {
		return true
	}
	return len(origins) == 1 && (origins[0] == "http://"+local || origins[0] == "http://"+named || tailnet && origins[0] == "https://"+strings.ToLower(r.Host))
}

func uiRequestError(w http.ResponseWriter, r *http.Request, message string, status int) {
	if pushPath(r.URL.Path) {
		consolePushJSON(w, nil, errors.New(message), status)
		return
	}
	if consoleWritePath(r.URL.Path) {
		consoleJSON(w, nil, errors.New(message), status)
		return
	}
	http.Error(w, message, status)
}

func uiAllows(allowed, method string) bool {
	for _, candidate := range strings.Split(allowed, ", ") {
		if method == candidate {
			return true
		}
	}
	return false
}

func uiMethod(path string) string {
	if path == "/settings/roles" {
		return "GET, POST"
	}
	if consoleWritePath(path) {
		return http.MethodPost
	}
	switch path {
	case "/task/answer", "/task/tell", "/task/retry", "/task/grant", "/goal/close", "/goal/revert":
		return http.MethodPost
	default:
		return http.MethodGet
	}
}

func uiRead(w http.ResponseWriter, r *http.Request, s *store.Store, project string) {
	if r.URL.Path == "/usage" {
		w.Header().Set("Vary", "Accept")
	}
	if consoleRead(w, r, s, project) {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var output bytes.Buffer
	var err error
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/run":
		// Advertise the server's old-control protection, not the project's DB phase.
		w.Header().Set("Theora-Execution-Control", "1")
		output.WriteString(uiRunState())
	case (len(parts) == 1 || len(parts) == 2 && parts[1] != "") && (parts[0] == "status" || parts[0] == "usage"):
		err = uiTableOutput(r.Context(), s, parts, &output, project)
	case len(parts) == 3 && parts[0] == "log":
		var text string
		text, err = consoleProjectRawLog(r, s, project)
		output.WriteString(text)
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_, _ = w.Write(output.Bytes())
}

func (c *consoleControl) uiWrite(w http.ResponseWriter, r *http.Request, target consoleTarget) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	a, err := uiWriteArguments(r)
	a.wakeAt = target.Wake
	a.project = target.Path
	code, body := 2, "ok"
	if err == nil {
		if a.command == "goal revert" {
			var output bytes.Buffer
			code, err = c.goalRevert(r.Context(), target, a.values[0], &output, openRevertRepository)
			body = output.String()
		} else if a.command == "goal close" {
			var count int
			count, err = target.Store.CloseGoal(r.Context(), a.values[0], a.values[1], "human")
			code = resultCode(err)
			if err == nil {
				c.wakeEngine(target.Path, target.Wake)
			}
			body = fmt.Sprintf(lang.Text(lang.Current(), "closed %d tasks"), count)
		} else {
			code, err = taskCommand(r.Context(), target.Store, a)
		}
	}
	if err != nil {
		status := http.StatusInternalServerError
		var exists *goalExistsError
		if errors.As(err, &exists) {
			status = http.StatusConflict
		} else if code == 2 {
			status = http.StatusBadRequest
		} else if errors.Is(err, graph.ErrTransitionNotAllowed) || errors.Is(err, store.ErrTaskNotFound) || errors.Is(err, store.ErrGoalNotFound) || errors.Is(err, store.ErrGoalHasRunningTask) || errors.Is(err, store.ErrTellNotStarted) || errors.Is(err, store.ErrExecutionGeneration) {
			status = http.StatusConflict
		}
		http.Error(w, strings.NewReplacer("\r", " ", "\n", " ").Replace(err.Error()), status)
		return
	}
	_, _ = fmt.Fprint(w, body)
}

func uiWriteArguments(r *http.Request) (arguments, error) {
	a := arguments{command: strings.ReplaceAll(strings.TrimPrefix(r.URL.Path, "/"), "/", " ")}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/x-www-form-urlencoded" {
		return a, errors.New("expected application/x-www-form-urlencoded")
	}
	if err := r.ParseForm(); err != nil {
		return a, err
	}
	fields := uiWriteFields(a.command)
	for key, values := range r.PostForm {
		if len(values) != 1 || key != fields[0] && (len(fields) != 2 || key != fields[1]) {
			return a, fmt.Errorf("invalid form parameter %q", key)
		}
	}
	for _, field := range fields {
		a.values = append(a.values, r.PostForm.Get(field))
	}
	if fields[len(fields)-1] == "reason" && (strings.TrimSpace(a.values[0]) == "" || strings.TrimSpace(a.values[1]) == "") {
		return a, fmt.Errorf("%s and %s reason must not be blank", fields[0], strings.TrimPrefix(a.command, "goal "))
	}
	return a, nil
}

func uiWriteFields(command string) []string {
	switch command {
	case "task answer", "task tell":
		return []string{"task", "text"}
	case "task grant":
		return []string{"task", "reason"}
	case "goal close":
		return []string{"goal", "reason"}
	case "goal revert":
		return []string{"goal"}
	default:
		return []string{"task"}
	}
}

func uiTableOutput(ctx context.Context, s *store.Store, parts []string, out *bytes.Buffer, project string) error {
	if parts[0] == "usage" {
		return usageOutput(ctx, s, parts[1:], out, project)
	}
	return statusOutput(ctx, s, parts[1:], out, project)
}

func uiLogArguments(r *http.Request) (arguments, error) {
	a := arguments{values: []string{strings.TrimPrefix(r.URL.Path, "/log/")}}
	if _, err := taskReference(a.values[0]); err != nil {
		return a, err
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return a, err
	}
	for key, values := range query {
		if (key != "attempt" && key != "run") || len(values) != 1 {
			return a, fmt.Errorf("invalid log parameter %q", key)
		}
		if key == "attempt" {
			a.attempt, err = strconv.Atoi(values[0])
			if err != nil || a.attempt < 1 {
				return a, errors.New("attempt must be a positive integer")
			}
		} else {
			a.run, err = strconv.ParseInt(values[0], 10, 64)
			if err != nil || a.run < 1 {
				return a, errors.New("run must be a positive integer")
			}
		}
	}
	return a, nil
}

func uiRunState() string {
	endpoint, err := readExecutionEndpoint()
	if err != nil {
		return "stopped"
	}
	return fmt.Sprintf("running %d", endpoint.PID)
}
