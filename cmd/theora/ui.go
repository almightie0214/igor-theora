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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/graph"
	"github.com/almightie0214/igor-theora/core/store"
)

func ui(ctx context.Context, project, wakeAt string) error {
	return uiAtAddress(ctx, project, "127.0.0.1:7470", wakeAt)
}

func uiAtAddress(ctx context.Context, project, address, wakeAt string) (err error) {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		_, port, _ := net.SplitHostPort(address)
		return fmt.Errorf("%s 포트를 쓰는 프로세스를 종료하라: %w", port, err)
	}
	ctx, cancelWatch := context.WithCancel(ctx)
	defer cancelWatch()
	signals := newConsoleSignals()
	go signals.watch(ctx, wakeAt)
	server := &http.Server{Handler: uiHandlerSignals(s, project, listener.Addr().String(), wakeAt, signals), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = server.Shutdown(shutdown)
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		serveErr := <-done
		if !errors.Is(serveErr, http.ErrServerClosed) {
			err = errors.Join(err, serveErr)
		}
		return err
	}
}

func uiHandler(s *store.Store, project, address, wakeAt string) http.Handler {
	return uiHandlerSignals(s, project, address, wakeAt, newConsoleSignals())
}

func uiHandlerSignals(s *store.Store, project, address, wakeAt string, signals *consoleSignals) http.Handler {
	_, port, _ := net.SplitHostPort(address)
	local, named := "127.0.0.1:"+port, "localhost:"+port
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		if r.Host != local && r.Host != named {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			if origins, present := r.Header["Origin"]; present && (len(origins) != 1 || origins[0] != "http://"+local && origins[0] != "http://"+named) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		method := uiMethod(r.URL.Path)
		if r.Method != method {
			w.Header().Set("Allow", method)
			http.Error(w, method+" only", http.StatusMethodNotAllowed)
			return
		}
		if !uiKnownPath(r.URL.Path) {
			http.NotFound(w, r)
			return
		}
		if method == http.MethodPost {
			uiWrite(w, r, s, wakeAt)
			return
		}
		if r.URL.Path == "/events" {
			signals.stream(w, r)
			return
		}
		uiRead(w, r, s, project)
	})
}

func uiMethod(path string) string {
	switch path {
	case "/task/answer", "/task/tell", "/task/retry", "/goal/close":
		return http.MethodPost
	default:
		return http.MethodGet
	}
}

func uiRead(w http.ResponseWriter, r *http.Request, s *store.Store, project string) {
	if consoleRead(w, r, s, project) {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	var output bytes.Buffer
	var err error
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/run":
		output.WriteString(uiRunState(project))
	case (len(parts) == 1 || len(parts) == 2 && parts[1] != "") && (parts[0] == "status" || parts[0] == "usage"):
		err = uiTableOutput(r.Context(), s, parts, &output, project)
	case len(parts) == 3 && parts[0] == "log":
		var a arguments
		a, err = uiLogArguments(r)
		if err == nil {
			_, err = logOutput(r.Context(), s, a, &output)
		}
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

func uiWrite(w http.ResponseWriter, r *http.Request, s *store.Store, address string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	a, err := uiWriteArguments(r)
	a.wakeAt = address
	code, body := 2, "ok"
	if err == nil {
		if a.command == "goal close" {
			var count int
			count, err = s.CloseGoal(r.Context(), a.values[0], a.values[1], "human")
			code = resultCode(err)
			if err == nil {
				connectWake(address)
			}
			body = fmt.Sprintf("closed %d tasks", count)
		} else {
			code, err = taskCommand(r.Context(), s, a)
		}
	}
	if err != nil {
		status := http.StatusInternalServerError
		if code == 2 {
			status = http.StatusBadRequest
		} else if errors.Is(err, graph.ErrTransitionNotAllowed) || errors.Is(err, store.ErrTaskNotFound) || errors.Is(err, store.ErrGoalNotFound) || errors.Is(err, store.ErrGoalHasRunningTask) || errors.Is(err, store.ErrTellNotStarted) {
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
	fields := []string{"task"}
	switch a.command {
	case "task answer", "task tell":
		fields = append(fields, "text")
	case "goal close":
		fields = []string{"goal", "reason"}
	}
	for key, values := range r.PostForm {
		if len(values) != 1 || key != fields[0] && (len(fields) != 2 || key != fields[1]) {
			return a, fmt.Errorf("invalid form parameter %q", key)
		}
	}
	for _, field := range fields {
		a.values = append(a.values, r.PostForm.Get(field))
	}
	if a.command == "goal close" && (strings.TrimSpace(a.values[0]) == "" || strings.TrimSpace(a.values[1]) == "") {
		return a, errors.New("goal and close reason must not be blank")
	}
	return a, nil
}

func uiTableOutput(ctx context.Context, s *store.Store, parts []string, out *bytes.Buffer, project string) error {
	if parts[0] == "usage" {
		return usageOutput(ctx, s, parts[1:], out)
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

func uiRunState(project string) string {
	data, err := os.ReadFile(filepath.Join(project, ".theora", "data", "run.lock"))
	pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || parseErr != nil || pid < 1 || !processAlive(pid) {
		return "stopped"
	}
	return fmt.Sprintf("running %d", pid)
}
