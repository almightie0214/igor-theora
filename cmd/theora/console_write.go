package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
	"github.com/almightie0214/igor-theora/core/lang"
)

// home is the console's startup project; settings and credentials belong to the user's Theora home.
type consoleControl struct {
	mu                sync.Mutex
	push              *pushStore
	noticeMu          sync.Locker
	ctx               context.Context
	home              string
	signals           *consoleSignals
	login             bool
	loginError        *consoleLoginError
	portalLogins      map[string]portalLoginState
	workWG            sync.WaitGroup
	closing           bool
	shutdownWait      time.Duration
	logger            *slog.Logger
	tray              func(func() trayMenu, func(int, string)) (func() error, <-chan error, error)
	openApp           func() error
	openLogin         func(context.Context, string, string) error
	readCookies       func(context.Context, string) ([]cdpCookie, error)
	portalBase        string
	portalClient      *http.Client
	now               func() time.Time
	uiUpdate          consoleUIUpdate
	engineState       func(context.Context, string) (consoleRow, error)
	exit              chan string
	binary            string
	binaryError       error
	start             func(string, []string, string, string) (int, func() error, error)
	loginRun          func(context.Context, string, string, io.Writer) error
	projectAdd        func(context.Context, arguments, string, io.Writer) (int, error)
	projectRemove     func(context.Context, string, io.Writer) (int, error)
	projectRename     func(string, string, io.Writer) (int, error)
	projectPath       func(context.Context, string, string, string, string, io.Writer, projectInspect, projectCloneBoundary) (int, error)
	models            func(context.Context, string, string) (consoleModelList, error)
	modelMu           sync.Mutex
	measureMu         sync.Mutex
	measureGate       chan struct{}
	measureQueued     func()
	catalogByProvider map[string]map[string]int
	listed            map[string]consoleModelList
	judgeModels       string
	providerPreset    func(string, *codex.Auth) codex.Options
	labelLow          func(string) error
	unlabelLow        func(string) error
	issues            *goalIssues
	execution         *consoleExecutionProcess
	wakeEngine        func(string, string)
}

func newConsoleControl(ctx context.Context, home, wake string, signals *consoleSignals) *consoleControl {
	binary, binaryError := binaryEntry()
	return newConsoleControlAt(ctx, home, wake, signals, binary, engine.BinaryRevision(), binaryError)
}

func newConsoleControlAt(ctx context.Context, home, wake string, signals *consoleSignals, binary, current string, binaryError error) *consoleControl {
	return &consoleControl{noticeMu: &sync.Mutex{}, tray: desktopTray, openApp: func() error {
		entry, err := binaryEntry()
		if err != nil {
			return err
		}
		return startAppWindow(entry, []string{"window"})
	}, logger: slog.Default(), shutdownWait: 5 * time.Second, openLogin: openLogin, readCookies: readCookies, projectAdd: projectAdd, projectRemove: projectRemove, projectRename: projectRename, projectPath: projectPathMove, labelLow: gate.LabelLow, unlabelLow: gate.UnlabelLow, engineState: func(ctx context.Context, project string) (consoleRow, error) {
		return consoleEngineAt(ctx, project, current, binary, consoleGitMetadata)
	}, wakeEngine: connectConsoleWake, models: consoleModels, now: time.Now, judgeModels: judgeModelsURL, providerPreset: providerOptions, ctx: ctx, home: home, signals: signals, exit: make(chan string, 1), binary: binary, binaryError: binaryError, start: func(binary string, args []string, project, logName string) (int, func() error, error) {
		return startConsoleCommand(binary, args, project, logName)
	}, loginRun: func(ctx context.Context, provider, project string, out io.Writer) error {
		return authenticate(ctx, "login", provider, "", project, out)
	}}
}

func consoleWritePath(path string) bool {
	switch path {
	case "/settings/push/subscribe", "/settings/push/unsubscribe", "/settings/push/test", "/settings/language", "/settings/assistant/avatar", "/settings/assistant/avatar/delete", "/settings/assistant", "/settings/assistant/rule", "/design/decide", "/design/undo", "/mcp/add", "/mcp/delete", "/execution", "/execution/priority", "/compare/add", "/settings/retro", "/settings/cache", "/retro/run", "/design/delete", "/design/scope", "/design/compact", "/design/reset", "/design/model", "/design/send", "/design/forward", "/design/register", "/design/stop", "/design/read", "/design/queue/edit", "/design/queue/cancel", "/design/queue/hold", "/design/queue/now", "/design/choice/answer", "/design/choice/close", "/run/goal", "/settings/roles", "/settings/models", "/settings/models/measure", "/settings/limits", "/provider/connect", "/provider/portal", "/provider/disconnect", "/provider/order", "/provider/key", "/provider/credits", "/judge/key", "/judge/delete", "/judge/enabled", "/judge/settings", "/project/add", "/project/remove", "/project/rename", "/project/prefix", "/project/path", "/project/folder", "/goal/add", "/quota/refresh", "/engine/start", "/engine/wake", "/engine/stop", "/ui/restart", "/ui/stop", "/inbox/dismiss":
		return true
	}
	return false
}

func consoleBody(r *http.Request, limit int64) ([]byte, error) {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	avatar := r.URL.Path == "/settings/assistant/avatar"
	if !avatar && (err != nil || media != "application/json") {
		return nil, errors.New("expected application/json")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("JSON body exceeds %d KiB", limit/1024)
	}
	if avatar {
		return data, nil
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("expected JSON object")
	}
	return data, nil
}

func decodeConsole(data []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON object")
	}
	return nil
}

func consoleWriteFetch(path string) bool {
	switch path {
	case "/mcp/add", "/mcp/delete", "/compare/add", "/run/goal", "/retro/run", "/project/prefix", "/project/folder":
		return true
	}
	return strings.HasPrefix(path, "/settings/") || strings.HasPrefix(path, "/design/")
}

func (c *consoleControl) write(w http.ResponseWriter, r *http.Request, target consoleTarget) {
	if r.URL.Path == "/execution" {
		c.executionWrite(w, r)
		return
	}
	if r.URL.Path == "/execution/priority" {
		c.priorityWrite(w, r)
		return
	}
	if consoleWriteFetch(r.URL.Path) {
		site := r.Header.Get("Sec-Fetch-Site")
		if site != "" && site != "same-origin" && site != "none" {
			uiRequestError(w, r, "forbidden fetch site", http.StatusForbidden)
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, "/settings/push/") {
		c.pushWrite(w, r)
		return
	}
	limit := int64(64 * 1024)
	switch r.URL.Path {
	case "/design/send", "/design/queue/edit", "/design/choice/answer", "/inbox/dismiss":
		limit = 16 * 1024 * 1024
	case "/settings/assistant/avatar":
		limit = 1024 * 1024
	}
	data, err := consoleBody(r, limit)
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return
	}
	value, code, err := c.action(r.Context(), r.URL.Path, data, target)
	consoleJSON(w, value, err, code)
	if err != nil {
		return
	}
	if r.URL.Path == "/ui/stop" || r.URL.Path == "/ui/restart" {
		_ = http.NewResponseController(w).Flush()
		next, _ := value["next"].(string)
		select {
		case c.exit <- next:
		default:
		}
	}
}

func (c *consoleControl) action(ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
	switch path {
	case "/settings/language":
		return c.language(data, target)
	case "/inbox/dismiss":
		return c.inboxDismiss(data, target)
	case "/retro/run":
		return c.retroRun(ctx, data, target)
	case "/run/goal":
		return c.goalStop(ctx, data, target)
	case "/project/add", "/project/remove", "/project/rename", "/project/prefix", "/project/path", "/project/folder", "/settings/assistant/avatar", "/settings/assistant/avatar/delete", "/settings/assistant", "/settings/assistant/rule", "/mcp/add", "/mcp/delete", "/settings/roles", "/settings/models", "/settings/models/measure", "/settings/limits", "/settings/cache", "/settings/retro", "/judge/settings":
		return c.configuration(ctx, path, data, target)
	case "/design/decide", "/design/undo", "/design/delete", "/design/scope", "/design/compact", "/design/reset", "/design/model", "/design/send", "/design/forward", "/design/register", "/design/stop", "/design/read", "/design/queue/edit", "/design/queue/cancel", "/design/queue/hold", "/design/queue/now", "/design/choice/answer", "/design/choice/close":
		return c.designAction(ctx, path, data, target)
	case "/goal/add", "/compare/add":
		return c.addConsoleGoal(ctx, path, data, target)
	case "/provider/connect", "/provider/portal", "/provider/disconnect", "/provider/order", "/provider/key":
		return c.provider(ctx, path, data, target)
	case "/provider/credits":
		return c.credits(data, target)
	case "/judge/key":
		return c.judgeKey(ctx, data)
	case "/judge/delete", "/judge/enabled":
		return c.judgeSet(path, data)
	}
	return c.processAction(ctx, path, data, target)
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

func (c *consoleControl) language(data []byte, target consoleTarget) (consoleRow, int, error) {
	var input struct {
		Language string `json:"language"`
	}
	if err := decodeConsole(data, &input); err != nil {
		return nil, 400, err
	}
	valid := false
	for _, language := range lang.Languages() {
		valid = valid || input.Language == language.Code
	}
	if !valid {
		return nil, 400, errors.New("invalid language")
	}
	home, err := config.HomeDir()
	if err != nil {
		return nil, 500, err
	}
	if err := lang.Save(filepath.Dir(home), input.Language); err != nil {
		return nil, 500, err
	}
	root, err := engineRoot()
	if err != nil {
		return nil, 500, err
	}
	c.wakeEngine(root, "")
	return consoleRow{"language": input.Language}, 200, nil
}

func (c *consoleControl) configuration(ctx context.Context, path string, data []byte, target consoleTarget) (consoleRow, int, error) {
	switch path {
	case "/project/add":
		return c.addProject(ctx, data)
	case "/project/remove":
		return c.removeProject(ctx, data)
	case "/project/rename":
		return c.renameProject(data)
	case "/project/prefix":
		return c.prefixProject(data)
	case "/project/path":
		return c.moveProject(ctx, data)
	case "/project/folder":
		return projectFolderCreate(data)
	case "/settings/assistant/avatar", "/settings/assistant/avatar/delete", "/settings/assistant", "/settings/assistant/rule":
		return c.assistantSettings(ctx, path, data, target)
	case "/mcp/add", "/mcp/delete":
		return c.mcpSet(path, data)
	case "/settings/roles":
		return c.roles(ctx, data, target)
	case "/settings/models":
		return c.shownModels(data)
	case "/settings/models/measure":
		return c.measureModel(ctx, data)
	case "/settings/cache":
		return c.cacheMinutes(data, target)
	case "/settings/retro":
		return c.retroSettings(data, target)
	case "/judge/settings":
		return c.judgeSave(data, target)
	default:
		return c.limits(data, target)
	}
}
