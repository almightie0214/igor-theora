package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
)

func consoleLifecycleWriteRoutes() []consoleRoute {
	body := consoleRouteBody{media: "application/json", limit: 64 * 1024}
	routes := []consoleRoute{
		consolePostRoute("/engine/start", false, false, body, (*consoleControl).processAction),
		consolePostRoute("/engine/stop", false, false, body, (*consoleControl).processAction),
		consolePostRoute("/engine/wake", false, false, body, (*consoleControl).processAction),
		consolePostRoute("/quota/refresh", false, false, body, (*consoleControl).processAction),
		consolePostRoute("/ui/restart", false, false, body, (*consoleControl).processAction),
		consolePostRoute("/ui/stop", false, false, body, (*consoleControl).processAction),
	}
	routes[0].noProject, routes[1].noProject = true, true
	for i := 4; i < len(routes); i++ {
		routes[i].serve = func(w http.ResponseWriter, r *http.Request, target consoleTarget, c *consoleControl) {
			value := c.jsonWrite(w, r, target, body, (*consoleControl).processAction)
			if value == nil {
				return
			}
			_ = http.NewResponseController(w).Flush()
			next, _ := value["next"].(string)
			select {
			case c.exit <- next:
			default:
			}
		}
	}
	return routes
}

func (c *consoleControl) lifecycle(ctx context.Context, path string, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	if path == "/engine/start" {
		return c.startExecutionEngine(ctx, target)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if path == "/ui/stop" {
		return consoleRow{}, 200, nil
	}
	if path == "/ui/restart" {
		return consoleRow{"next": c.binary}, statusForError(c.binaryError), c.binaryError
	}
	state, err := c.engineState(ctx, target.Path)
	if err != nil {
		return nil, 500, err
	}
	running := state["state"] == "running"
	switch path {
	case "/engine/stop", "/quota/refresh":
		if !running {
			return nil, 409, errors.New(lang.Text(language, "엔진이 꺼져 있다"))
		}
		name := "stop"
		if path == "/quota/refresh" {
			name = "quota"
		}
		root, err := engineRoot()
		if err != nil {
			return nil, 500, err
		}
		if err := writeRuntimeSignal(root, name); err != nil {
			return nil, 500, err
		}
		c.wakeEngine(root, "")
		return consoleRow{}, 200, nil
	case "/ui/update":
		if !c.uiUpdate.ready(state, c.now()) {
			return nil, 409, errors.New(lang.Text(language, "새 UI 버전이 없다"))
		}
		return consoleRow{"next": c.binary}, statusForError(c.binaryError), c.binaryError
	}
	return nil, 404, errors.New("not found")
}

// Do not hold the project lock while waiting: the cold-start child needs it for reset.
func (c *consoleControl) startExecutionEngine(ctx context.Context, target consoleTarget) (consoleRow, int, error) {
	language := lang.Current()
	c.mu.Lock()
	defer c.mu.Unlock()
	parent, err := readParentState()
	if err != nil {
		return nil, 500, err
	}
	if parent.PID > 0 && processAlive(parent.PID) || c.executionProcess() != nil {
		return nil, 409, errors.New(lang.Text(language, "엔진이 이미 실행 중이다"))
	}
	if _, err := c.executionEngine(ctx, "", nil, 0); err != nil {
		return nil, 500, err
	}
	return consoleRow{}, 200, nil
}

func startConsoleProcess(binary, command, project, logName string) (int, func() error, error) {
	return startConsoleCommand(binary, []string{command}, project, logName)
}

// Ordinary os/exec keeps the console process group; UI exit does not cancel the run.
func startConsoleCommand(binary string, args []string, project, logName string, hidden ...bool) (int, func() error, error) {
	cmd, file, err := prepareConsoleCommand(binary, args, project, logName, hidden...)
	if err != nil {
		return 0, nil, err
	}
	if err := cmd.Start(); err != nil {
		return 0, nil, errors.Join(err, file.Close())
	}
	return cmd.Process.Pid, func() error {
		err := cmd.Wait()
		code := -1
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		slog.New(slog.NewJSONHandler(file, nil)).Info("console process exited", "command", args[0], "exit", code, "error", err)
		return errors.Join(err, file.Close())
	}, nil
}

func prepareConsoleCommand(binary string, args []string, project, logName string, hidden ...bool) (*exec.Cmd, *os.File, error) {
	path := runtimePath(project, logName)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, nil, err
	}
	argv := append([]string{}, args...)
	if args[0] != "run" {
		argv = append(argv, "--project", project)
	}
	cmd := exec.Command(binary, argv...)
	cmd.Stdout, cmd.Stderr = file, file
	if len(hidden) > 0 && hidden[0] {
		cmd.Dir = project
		cmd.Env = os.Environ()
		for _, item := range []struct{ key, dir string }{{"TMP", "tmp"}, {"TEMP", "tmp"}, {"GOCACHE", "gocache"}} {
			dir := filepath.Join(project, ".theora", item.dir)
			if err := os.MkdirAll(dir, 0700); err != nil {
				return nil, nil, errors.Join(err, file.Close())
			}
			cmd.Env = append(cmd.Env, item.key+"="+dir)
		}
		gate.HiddenConsole(cmd)
	}
	return cmd, file, nil
}

func (c *consoleControl) processAction(ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
	if err := decodeConsole(data, &struct{}{}); err != nil {
		return nil, 400, err
	}
	if path == "/engine/wake" {
		registry, err := projectRegistryRead()
		if err != nil {
			return nil, 500, err
		}
		for _, project := range registry.Projects {
			connectProjectWake(project.Path, "")
		}
		return consoleRow{}, 200, nil
	}
	return c.lifecycle(ctx, path, target)
}
