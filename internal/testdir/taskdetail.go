package testdir

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ConsoleAddress validates the printed loopback address without logging a login code.
func ConsoleAddress(t *testing.T, line string) (string, string) {
	t.Helper()
	login, ok := strings.CutPrefix(line, "console: ")
	base, _, valid := strings.Cut(login, "/login?code=")
	if !ok || !valid || !strings.HasPrefix(base, "http://127.0.0.1:") {
		if strings.Contains(line, "/login?") {
			t.Fatal("unexpected console login address")
		}
		t.Fatalf("console startup: %s", line)
	}
	return base, login
}

// TaskPieces opens the installed CLI for a single read. Startup, response
// bytes, shutdown messages and exit share the same idle monitor.
func TaskPieces(t *testing.T, exe, home, profile, id string) []json.RawMessage {
	t.Helper()
	progress := make(OutputActivity, 1)
	ctx, cancel := IdleContext(t.Context(), progress, 30*time.Second, nil)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "console", "--port", "0")
	cmd.Env = append(os.Environ(), "THEORA_HOME="+home, "HOME="+profile, "USERPROFILE="+profile)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	first := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		reader := bufio.NewReader(io.TeeReader(pipe, progress))
		line, err := reader.ReadString('\n')
		first <- strings.TrimSpace(line)
		_, drainErr := io.Copy(io.Discard, reader)
		done <- errors.Join(err, drainErr, cmd.Wait())
	}()
	defer func() {
		if t.Failed() {
			cancel()
		}
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("report console PID %d: %v", cmd.Process.Pid, err)
			}
		case <-ctx.Done():
			pipe.Close()
			t.Errorf("report console PID %d: %v", cmd.Process.Pid, errors.Join(context.Cause(ctx), waitKilled(done)))
		}
	}()
	var base string
	select {
	case line := <-first:
		base, _ = ConsoleAddress(t, line)
	case <-ctx.Done():
		t.Fatal(context.Cause(ctx))
	}
	token, err := os.ReadFile(filepath.Join(home, "config", "console-token"))
	if err != nil {
		t.Fatal(err)
	}
	var detail struct{ Pieces []json.RawMessage }
	if err := reportRequest(ctx, base, string(token), "/api/tasks/"+id, progress, &detail); err != nil {
		t.Errorf("console PID %d GET /api/tasks/%s: %v", cmd.Process.Pid, id, err)
	}
	if err := reportRequest(ctx, base, string(token), "/api/desktop/shutdown", progress, nil); err != nil {
		t.Fatalf("console PID %d POST /api/desktop/shutdown: %v", cmd.Process.Pid, err)
	}
	return detail.Pieces
}

func reportRequest(ctx context.Context, base, token, path string, progress OutputActivity, dst any) error {
	method := "GET"
	if dst == nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil {
		return err
	}
	if dst == nil {
		req.Header.Set("Origin", base)
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		req.AddCookie(&http.Cookie{Name: "theora_console", Value: token})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s %s: %s", method, path, resp.Status)
	}
	reader := io.TeeReader(resp.Body, progress)
	if dst != nil {
		return json.NewDecoder(reader).Decode(dst)
	}
	decoder := json.NewDecoder(reader)
	for {
		var step struct {
			Done    bool
			Failure string
		}
		if err := decoder.Decode(&step); err != nil {
			return err
		}
		if step.Failure != "" {
			return errors.New(step.Failure)
		}
		if step.Done {
			return nil
		}
	}
}
