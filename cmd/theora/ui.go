package main

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/cmd/theora/console"
	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	consoleHost    = "127.0.0.1:7470"
	consoleAddress = "http://" + consoleHost
)

func uiCommand(ctx context.Context, command, project, wakeAt string) error {
	if command == "ui stop" {
		return stopUI(ctx, project)
	}
	return ui(ctx, project, wakeAt)
}

func ui(ctx context.Context, project, wakeAt string) error {
	return uiAtAddress(ctx, project, consoleHost, wakeAt)
}

func uiAtAddress(ctx context.Context, project, address, wakeAt string) (err error) {
	if err := console.CheckBuild(consoleFiles); err != nil {
		return err
	}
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
	return uiHandlerRoutes(s, project, address, wakeAt, signals, control, consoleRoutes())
}

func uiHandlerRoutes(s *store.Store, project, address, wakeAt string, signals *consoleSignals, control *consoleControl, routes []consoleRoute) http.Handler {
	catalogError := consoleCheckRoutes(routes)
	_, port, _ := net.SplitHostPort(address)
	local, named := "127.0.0.1:"+port, "localhost:"+port
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := &uiGzipWriter{ResponseWriter: w, compress: uiAcceptsGzip(r.Header.Values("Accept-Encoding"))}
		defer response.Close()
		w = response
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		matched, routeError := consoleSelectRoutes(routes, r.URL.Path)
		if !uiRequestSource(w, r, local, named, matched) {
			return
		}
		if catalogError != nil || routeError != nil {
			consoleRouteError(w, r, matched, "invalid route catalog", http.StatusInternalServerError)
			return
		}
		method := uiMethod(matched)
		if !uiAllows(method, r.Method) {
			w.Header().Set("Allow", method)
			consoleRouteError(w, r, matched, method+" only", http.StatusMethodNotAllowed)
			return
		}
		if len(matched) == 0 {
			http.NotFound(w, r)
			return
		}
		if consoleServeRoute(w, r, matched, consoleTarget{Path: project, Store: s, Wake: wakeAt, Home: project, signals: signals}, control) {
			return
		}
		http.NotFound(w, r)
	})
}

func uiAcceptsGzip(headers []string) bool {
	for _, header := range headers {
		for _, entry := range strings.Split(header, ",") {
			coding, params, err := mime.ParseMediaType(strings.TrimSpace(entry))
			if err != nil || !strings.EqualFold(coding, "gzip") {
				continue
			}
			quality := 1.0
			if raw, ok := params["q"]; ok {
				quality, err = strconv.ParseFloat(raw, 64)
			}
			return err == nil && quality > 0 && quality <= 1
		}
	}
	return false
}

type uiGzipWriter struct {
	http.ResponseWriter
	gzip     *gzip.Writer
	started  bool
	compress bool
}

func (w *uiGzipWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *uiGzipWriter) WriteHeader(status int) {
	if w.started {
		return
	}
	if status >= 100 && status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.started = true
	uiVaryEncoding(w.Header())
	if w.compress && status != http.StatusNoContent && status != http.StatusNotModified && status != http.StatusResetContent && !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Del("Content-Length")
		w.gzip = gzip.NewWriter(w.ResponseWriter)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *uiGzipWriter) Write(data []byte) (int, error) {
	if !w.started {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(data))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.gzip != nil {
		return w.gzip.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *uiGzipWriter) Flush() { _ = w.FlushError() }

func (w *uiGzipWriter) FlushError() error {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.gzip != nil {
		if err := w.gzip.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *uiGzipWriter) Close() error {
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.gzip != nil {
		return w.gzip.Close()
	}
	return nil
}

func uiVaryEncoding(header http.Header) {
	var tokens []string
	seen := map[string]bool{}
	for _, value := range header.Values("Vary") {
		for _, token := range strings.Split(value, ",") {
			token = strings.TrimSpace(token)
			key := strings.ToLower(token)
			if token != "" && !seen[key] {
				tokens = append(tokens, token)
				seen[key] = true
			}
		}
	}
	if !seen["accept-encoding"] {
		tokens = append(tokens, "Accept-Encoding")
	}
	header.Set("Vary", strings.Join(tokens, ", "))
}

func uiRequestSource(w http.ResponseWriter, r *http.Request, local, named string, routes []consoleRoute) bool {
	tailnet := strings.HasSuffix(strings.ToLower(r.Host), ".ts.net")
	if r.Header.Get("Tailscale-Funnel-Request") != "" || r.Host != local && r.Host != named && !tailnet {
		consoleRouteError(w, r, routes, "forbidden host", http.StatusForbidden)
		return false
	}
	if r.Method == http.MethodPost && !uiOriginAllowed(r, local, named, tailnet) {
		consoleRouteError(w, r, routes, "forbidden origin", http.StatusForbidden)
		return false
	}
	return true
}

func uiOriginAllowed(r *http.Request, local, named string, tailnet bool) bool {
	origins, present := r.Header["Origin"]
	if !present {
		return true
	}
	return len(origins) == 1 && (origins[0] == "http://"+local || origins[0] == "http://"+named || tailnet && origins[0] == "https://"+strings.ToLower(r.Host))
}

func uiRequestError(w http.ResponseWriter, r *http.Request, message string, status int) {
	routes, _ := consoleSelectRoutes(consoleRoutes(), r.URL.Path)
	consoleRouteError(w, r, routes, message, status)
}

func uiAllows(allowed, method string) bool {
	for _, candidate := range strings.Split(allowed, ", ") {
		if method == candidate {
			return true
		}
	}
	return false
}

func uiMethod(routes []consoleRoute) string {
	if len(routes) == 0 {
		return http.MethodGet
	}
	methods := map[string]bool{}
	for _, route := range routes {
		methods[route.method] = true
	}
	var names []string
	for method := range methods {
		names = append(names, method)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func consoleRouteError(w http.ResponseWriter, r *http.Request, routes []consoleRoute, message string, status int) {
	for _, route := range routes {
		if route.errorReply != nil {
			route.errorReply(w, r, message, status)
			return
		}
	}
	http.Error(w, message, status)
}

func (c *consoleControl) formWrite(w http.ResponseWriter, r *http.Request, target consoleTarget, action func(context.Context, consoleTarget, arguments) (int, string, error)) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	a, err := uiWriteArguments(r)
	a.wakeAt = target.Wake
	a.project = target.Path
	code, body := 2, "ok"
	if err == nil {
		code, body, err = action(r.Context(), target, a)
	}
	if err != nil {
		status := http.StatusInternalServerError
		var exists *goalExistsError
		if errors.As(err, &exists) {
			status = http.StatusConflict
		} else if code == 2 {
			status = http.StatusBadRequest
		} else if errors.Is(err, graph.ErrTransitionNotAllowed) || errors.Is(err, store.ErrTaskNotFound) || errors.Is(err, store.ErrGoalNotFound) || errors.Is(err, store.ErrGoalHasRunningTask) || errors.Is(err, store.ErrExecutionGeneration) {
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
	route, _ := r.Context().Value(consoleRouteKey{}).(consoleRoute)
	fields := route.body.fields
	if len(fields) == 0 {
		return a, errors.New("unknown form command")
	}
	for key, values := range r.PostForm {
		if len(values) != 1 || !slices.Contains(fields, key) {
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
