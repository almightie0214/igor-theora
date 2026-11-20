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
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/gate"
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
	loginSeq          uint64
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
	readCodexSession  func(context.Context, string) (codex.Portal, error)
	portalBase        string
	portalClient      *http.Client
	now               func() time.Time
	uiUpdate          consoleUIUpdate
	engineState       func(context.Context, string) (consoleRow, error)
	exit              chan string
	binary            string
	binaryError       error
	start             func(string, []string, string, string) (int, func() error, error)
	loginRun          func(context.Context, string, string, string, io.Writer) error
	projectAdd        func(context.Context, arguments, string, io.Writer) (int, error)
	projectRemove     func(context.Context, string, io.Writer) (int, error)
	projectRename     func(string, string, io.Writer) (int, error)
	projectPath       func(context.Context, string, string, string, string, io.Writer, projectInspect, projectCloneBoundary) (int, error)
	models            func(context.Context, string, string) (consoleModelList, error)
	modelAgent        codex.StartAgent
	agy               *agySlot
	modelMu           sync.Mutex
	measureMu         sync.Mutex
	measureGate       chan struct{}
	measureQueued     func()
	catalogByProvider map[string]map[string]int
	listed            map[string]consoleModelList
	judgeModels       string
	googleModels      string
	providerPreset    func(string, *codex.Auth) codex.Options
	labelLow          func(string) error
	unlabelLow        func(string) error
	execution         *consoleExecutionProcess
	wakeEngine        func(string, string)
}

func newConsoleControl(ctx context.Context, home, wake string, signals *consoleSignals) *consoleControl {
	binary, binaryError := binaryEntry()
	return newConsoleControlAt(ctx, home, wake, signals, binary, engine.BinaryRevision(), binaryError)
}

func newConsoleControlAt(ctx context.Context, home, wake string, signals *consoleSignals, binary, current string, binaryError error) *consoleControl {
	c := &consoleControl{noticeMu: &sync.Mutex{}, tray: desktopTray, openApp: func() error {
		entry, err := binaryEntry()
		if err != nil {
			return err
		}
		return startAppWindow(entry, []string{"window"})
	}, logger: slog.Default(), shutdownWait: 5 * time.Second, openLogin: openLogin, readCookies: readCookies, readCodexSession: readCodexSession, projectAdd: projectAdd, projectRemove: projectRemove, projectRename: projectRename, projectPath: projectPathMove, labelLow: gate.LabelLow, unlabelLow: gate.UnlabelLow, engineState: func(ctx context.Context, project string) (consoleRow, error) {
		return consoleEngineAt(ctx, project, current, binary, consoleGitMetadata)
	}, wakeEngine: connectConsoleWake, models: consoleModels, modelAgent: startCLIAgent, now: time.Now, judgeModels: judgeModelsURL, googleModels: googleModelsURL, providerPreset: providerOptions, ctx: ctx, home: home, signals: signals, exit: make(chan string, 1), binary: binary, binaryError: binaryError, start: func(binary string, args []string, project, logName string) (int, func() error, error) {
		return startConsoleCommand(binary, args, project, logName)
	}, loginRun: func(ctx context.Context, provider, account, project string, out io.Writer) error {
		return authenticate(ctx, "login", provider, account, project, out)
	}}
	if codex.CLISlotSupported {
		c.agy = newAgySlot(secretsDir())
	}
	return c
}

func consoleBody(r *http.Request) ([]byte, error) {
	route, ok := r.Context().Value(consoleRouteKey{}).(consoleRoute)
	if !ok {
		return nil, errors.New("missing route body contract")
	}
	return route.body.read(r)
}

func (body consoleRouteBody) read(r *http.Request) ([]byte, error) {
	limit := body.limit
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	avatar := body.media == "raw"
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

func (c *consoleControl) jsonWrite(w http.ResponseWriter, r *http.Request, target consoleTarget, body consoleRouteBody, action consoleRouteAction) consoleRow {
	data, err := body.read(r)
	if err != nil {
		consoleJSON(w, nil, err, 400)
		return nil
	}
	value, code, err := action(c, r.Context(), r.URL.Path, data, target)
	consoleJSON(w, value, err, code)
	if err != nil {
		return nil
	}
	return value
}
