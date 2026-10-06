package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/store"
)

//go:embed ui.html
var uiPage string

func ui(ctx context.Context, project string) error {
	return uiAtAddress(ctx, project, "127.0.0.1:7470")
}

func uiAtAddress(ctx context.Context, project, address string) (err error) {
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
	server := &http.Server{Handler: uiHandler(s, project), ReadHeaderTimeout: 5 * time.Second}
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

func uiHandler(s *store.Store, project string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Host != "127.0.0.1:7470" && r.Host != "localhost:7470" {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "GET only", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		var output bytes.Buffer
		var err error
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			output.WriteString(uiPage)
		case r.URL.Path == "/run":
			output.WriteString(uiRunState(project))
		case (len(parts) == 1 || len(parts) == 2 && parts[1] != "") && (parts[0] == "status" || parts[0] == "usage"):
			err = uiTableOutput(r.Context(), s, parts, &output)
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
	})
}

func uiTableOutput(ctx context.Context, s *store.Store, parts []string, out *bytes.Buffer) error {
	if parts[0] == "usage" {
		return usageOutput(ctx, s, parts[1:], out)
	}
	return statusOutput(ctx, s, parts[1:], out)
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
