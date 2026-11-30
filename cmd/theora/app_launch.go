package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

const (
	appHost    = "127.0.0.1:7470"
	appAddress = "http://" + appHost
)

type appLaunchOptions struct {
	console  func() (uint32, error)
	hide     func() error
	notice   func(string) error
	git      func(context.Context) error
	gitGuide func(string, chan<- func() error) (bool, error)
	gitTicks func() (<-chan time.Time, func())
	registry func() (projectRegistry, error)
	add      func(context.Context, arguments, string, io.Writer) (int, error)
	home     func() (string, error)
	binary   func() (string, error)
	install  func(context.Context, string) (string, error)
	vacant   func() (bool, error)
	do       func(*http.Request) (*http.Response, error)
	launch   func(string, []string, string, string, ...bool) (int, func() error, error)
	wait     func(context.Context, time.Duration) error
	window   func(string, []string) error
}

func appLaunchSettings() appLaunchOptions {
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return appLaunchOptions{
		console: desktopConsole, hide: desktopHide, notice: desktopNotice,
		git: func(ctx context.Context) error {
			path, err := gitops.Executable()
			if err != nil {
				return err
			}
			return exec.CommandContext(ctx, path, "version").Run()
		},
		gitGuide: desktopGitGuide,
		gitTicks: func() (<-chan time.Time, func()) {
			ticker := time.NewTicker(2 * time.Second)
			return ticker.C, ticker.Stop
		},
		registry: projectRegistryRead, add: projectAdd, home: os.UserHomeDir, binary: binaryEntry,
		vacant: func() (bool, error) {
			listener, err := net.Listen("tcp", appHost)
			if err != nil {
				return false, nil
			}
			return true, listener.Close()
		},
		install: installApp,
		do:      client.Do, launch: startConsoleCommand, wait: sleepContext,
		window: startAppWindow,
	}
}

func appLaunch(ctx context.Context, cwd string, stderr io.Writer, opts appLaunchOptions) int {
	count, err := opts.console()
	if errors.Is(err, errBrowserPlatform) {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err == nil && count == 1 {
		err = opts.hide()
	}
	if err == nil {
		err = runAppLaunch(ctx, cwd, opts)
	}
	if err == nil {
		return 0
	}
	message := fmt.Sprintf(lang.Text(lang.Current(), "앱 시작 실패: %v"), err)
	fmt.Fprintln(stderr, message)
	if noticeErr := opts.notice(message); noticeErr != nil {
		fmt.Fprintln(stderr, noticeErr)
	}
	return 1
}

func runAppLaunch(ctx context.Context, cwd string, opts appLaunchOptions) error {
	if err := awaitAppGit(ctx, opts); err != nil {
		return err
	}
	binary, err := opts.binary()
	if err != nil {
		return err
	}
	binary, err = opts.install(ctx, binary)
	if err != nil || binary == "" {
		return err
	}
	project, err := appProject(ctx, cwd, opts)
	if err != nil {
		return err
	}
	vacant, err := opts.vacant()
	if err != nil {
		return err
	}
	var uiBinary string
	if vacant {
		// No Wait worker belongs to this short-lived launcher; the UI must outlive it.
		if _, _, err := opts.launch(binary, []string{"ui"}, project, "ui.log", true); err != nil {
			return err
		}
		uiBinary, err = awaitAppUI(ctx, project, opts)
	} else {
		uiBinary, err = appUI(ctx, opts)
		if err != nil {
			return fmt.Errorf(lang.Text(lang.Current(), "7470 포트의 서비스를 확인할 수 없습니다: %v"), err)
		}
	}
	if err != nil {
		return err
	}
	if uiBinary != "" && !strings.EqualFold(binary, uiBinary) {
		return fmt.Errorf(lang.Text(lang.Current(), "다른 실행 파일(%s)로 띄운 Theora가 실행 중입니다. 그것을 종료한 뒤 다시 실행하세요"), uiBinary)
	}
	running, err := readAppEngine(ctx, opts)
	if err != nil {
		return err
	}
	// The window opens before the cold start so the user sees "준비 중" instead of nothing for its whole length.
	if err := opts.window(binary, []string{"window"}); err != nil || running {
		return err
	}
	return startAppEngine(ctx, opts)
}

type appGitReply struct {
	again bool
	err   error
}

func awaitAppGit(ctx context.Context, opts appLaunchOptions) error {
	err := opts.git(ctx)
	for err != nil {
		if ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		again, next := appGitDialog(ctx, opts, err)
		if !again {
			return next
		}
		err = next
	}
	return nil
}

func appGitDialog(ctx context.Context, opts appLaunchOptions, missing error) (bool, error) {
	ready := make(chan func() error)
	done := make(chan appGitReply, 1)
	go func() {
		defer close(ready)
		again, err := opts.gitGuide(missing.Error(), ready)
		done <- appGitReply{again: again, err: err}
	}()
	stop, ok := <-ready
	if !ok {
		return false, errors.Join(missing, (<-done).err)
	}
	ticks, endTicks := opts.gitTicks()
	defer endTicks()
	for {
		select {
		case reply := <-done:
			err := opts.git(ctx)
			return reply.again && err != nil && reply.err == nil, errors.Join(err, reply.err)
		case <-ticks:
			if err := opts.git(ctx); err == nil {
				stopErr := stop()
				return false, errors.Join(stopErr, (<-done).err)
			}
		case <-ctx.Done():
			stopErr := stop()
			return false, errors.Join(missing, ctx.Err(), stopErr, (<-done).err)
		}
	}
}

func appProject(ctx context.Context, cwd string, opts appLaunchOptions) (string, error) {
	registry, err := opts.registry()
	if err != nil {
		return "", err
	}
	if len(registry.Projects) > 0 {
		return registry.Projects[0].Path, nil
	}
	home, err := opts.home()
	if err != nil {
		return "", err
	}
	project := filepath.Join(home, "Theora")
	var output projectWriteOutput
	code, err := opts.add(ctx, arguments{project: project, name: "Theora"}, cwd, &output)
	if err != nil || code != 0 || output.warn {
		return "", fmt.Errorf("%s\nproject add (exit %d): %v", output.String(), code, err)
	}
	return projectPathValue(project)
}

func appRequest(ctx context.Context, opts appLaunchOptions, method, path string) (*http.Response, error) {
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader("{}")
	}
	req, err := http.NewRequestWithContext(ctx, method, appAddress+path, body)
	if err != nil {
		return nil, err
	}
	if method == http.MethodPost {
		req.Header.Set("Origin", appAddress)
		req.Header.Set("Content-Type", "application/json")
	}
	return opts.do(req)
}

func appUI(ctx context.Context, opts appLaunchOptions) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	resp, err := appRequest(ctx, opts, http.MethodGet, "/run")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Theora-Execution-Control") != "1" {
		return "", fmt.Errorf("shared UI requires execution control 1 (HTTP %d)", resp.StatusCode)
	}
	return resp.Header.Get("Theora-Binary"), nil
}

func awaitAppUI(ctx context.Context, project string, opts appLaunchOptions) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		binary, err := appUI(ctx, opts)
		if err == nil {
			return binary, nil
		}
		if err := opts.wait(ctx, 100*time.Millisecond); err != nil {
			return "", fmt.Errorf(lang.Text(lang.Current(), "UI 응답 시간이 초과되었습니다. 로그를 확인하세요: %s"), runtimePath(project, "ui.log"))
		}
	}
}

func readAppEngine(ctx context.Context, opts appLaunchOptions) (bool, error) {
	resp, err := appRequest(ctx, opts, http.MethodGet, "/api/projects")
	if err != nil {
		return false, err
	}
	var data consoleProjectData
	if resp.StatusCode != 200 {
		err = fmt.Errorf("read app engine state: HTTP %d", resp.StatusCode)
	} else {
		err = json.NewDecoder(resp.Body).Decode(&data)
	}
	err = errors.Join(err, resp.Body.Close())
	if err != nil {
		return false, err
	}
	return appEngineRunning(data)
}

func appEngineRunning(data consoleProjectData) (bool, error) {
	if len(data.Engines) == 0 {
		var detail strings.Builder
		detail.WriteString(data.RegistryError)
		for _, project := range data.Projects {
			if project.Error != "" {
				fmt.Fprintf(&detail, "\n%s: %s", project.Path, project.Error)
			}
		}
		return false, fmt.Errorf("read app engine state: no engine observation: %s", detail.String())
	}
	running := false
	for id, row := range data.Engines {
		if failure, _ := row["error"].(string); failure != "" {
			return false, fmt.Errorf("read app engine state (%s): %s", id, failure)
		}
		switch row["state"] {
		case "running", "restarting":
			running = true
		case "stopped":
		default:
			return false, fmt.Errorf("read app engine state (%s): invalid state %v", id, row["state"])
		}
	}
	return running, nil
}

func startAppEngine(ctx context.Context, opts appLaunchOptions) error {
	resp, err := appRequest(ctx, opts, http.MethodPost, "/engine/start")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 409 {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return errors.Join(fmt.Errorf("start app engine: HTTP %d: %s", resp.StatusCode, bytes.TrimSpace(body)), readErr)
	}
	return nil
}

// Unlike a login window, the app belongs to the user, not the launcher's job.
func startAppWindow(binary string, args []string) error {
	cmd := exec.Command(binary, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
