package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/engine"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

type hostProject struct {
	entry   projectEntry
	own     []byte
	deps    engine.Deps
	engine  *engine.Engine
	close   func() error
	runDone chan error
	left    chan error
	started bool
}

type hostProjectState struct {
	Name        string           `json:"name"`
	Path        string           `json:"path"`
	Status      string           `json:"status"`
	Reason      string           `json:"reason,omitempty"`
	Observation engine.HostState `json:"observation"`
}

type hostRestartState struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// Membership is owned by Run; callbacks only publish observations or coalesced notices.
type engineHost struct {
	home, binary     string
	coldStart        int
	startAll         bool
	signals          *childSignals
	clock            engine.Clock
	logger           *slog.Logger
	provider         *fileProvider
	quota            *store.Store
	judge            engine.Judge
	projects         map[string]*hostProject
	failed           map[string]string
	order            []string
	wake, notice     chan struct{}
	judgeReads       chan chan judgeReading
	slots            hostSlots
	replace          hostReplace
	build            func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error)
	checkUI          func(context.Context) error
	revision         func() string
	binaryRevision   func(context.Context, string) (string, error)
	candidateChecked bool
	settingsMu       sync.RWMutex
	settings         engine.Settings
	version          uint64
	shared           []byte
	reader           *settingsReader
	stateMu          sync.Mutex
	states           map[string]hostProjectState
	coldDone         int
	lastRestart      *hostRestartState
}

func newEngineHost(logger *slog.Logger) (*engineHost, error) {
	home, err := config.HomeDir()
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	state, err := readRunState(filepath.Dir(home))
	if err != nil {
		return nil, err
	}
	coldDone, err := childColdDone(state)
	if err != nil {
		return nil, err
	}
	s, err := store.Open(filepath.Join(home, "data", "core.sqlite3"))
	if err != nil {
		return nil, err
	}
	h := &engineHost{home: home, logger: logger, quota: s, clock: clock{}, revision: engine.BinaryRevision, coldDone: coldDone,
		projects: make(map[string]*hostProject), failed: make(map[string]string), states: make(map[string]hostProjectState), wake: make(chan struct{}, 1), notice: make(chan struct{}, 1)}
	h.provider = newFileProviderState(filepath.Dir(home), filepath.Join(home, "data", "accounts.state"), logger, h.clock.Now)
	h.provider.useStore(context.Background(), s)
	h.slots.wake = h.Wake
	h.replace.now, h.replace.wake, h.replace.logger = h.clock.Now, h.Wake, logger
	h.build = h.buildProject
	h.checkUI = func(ctx context.Context) error {
		return checkParentUIExecution(ctx, filepath.Dir(home), parentOptions{})
	}
	return h, nil
}

func (h *engineHost) Wake() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}
func (h *engineHost) signal() {
	select {
	case h.notice <- struct{}{}:
	default:
	}
}

func (h *engineHost) buildProject(ctx context.Context, cfg config.Config, logger *slog.Logger) (engine.Deps, func() error, error) {
	s, err := store.Open(filepath.Join(cfg.Project.Path, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return engine.Deps{}, nil, err
	}
	deps, err := assembleProjectDeps(ctx, cfg, logger, s, func() *fileProvider { return h.provider }, h.judge)
	if err == nil {
		err = attachLineBudget(ctx, &deps)
	}
	if err != nil {
		return engine.Deps{}, nil, errors.Join(err, s.Close())
	}
	return deps, s.Close, nil
}

func (h *engineHost) loadSettings(ctx context.Context) error {
	if h.reader == nil {
		h.reader = newSettingsReader(h.logger, h.provider.client)
		h.reader.accept = h.provider.applySettings
	}
	settings, version, err := h.reader.reload(ctx)
	if err != nil || version == h.version {
		return err
	}
	h.settingsMu.Lock()
	if h.version == 0 {
		h.judge = liveJudge{dir: settingsDir(), read: h.reader.judgeSettings, provider: h.provider}
	}
	h.settings, h.version = settings, version
	h.slots.setLimit(settings.Limits.MaxParallelTasks)
	h.settingsMu.Unlock()
	h.shared = h.reader.shared
	return nil
}

func (h *engineHost) readSettings(context.Context) (engine.Settings, uint64, error) {
	h.settingsMu.RLock()
	defer h.settingsMu.RUnlock()
	return h.settings, h.version, nil
}

func (h *engineHost) refresh(ctx context.Context) error { return h.update(ctx, true) }

func (h *engineHost) update(ctx context.Context, wakeExisting bool) error {
	version := h.version
	if err := h.loadSettings(ctx); err != nil {
		if h.version == 0 {
			return runSettingsError{err}
		}
		h.logger.Warn("settings reload rejected", "error", err)
	}
	registry, err := projectRegistryRead()
	if err != nil {
		return err
	}
	wanted := make(map[string]bool)
	order := []string{}
	for _, entry := range registry.Projects {
		path, err := projectPathValue(entry.Path)
		if err != nil {
			path = filepath.Clean(entry.Path)
		}
		key := strings.ToLower(path)
		if wanted[key] {
			continue
		}
		wanted[key] = true
		order = append(order, key)
		entry.Path = path
		h.include(ctx, key, entry)
	}
	for _, key := range h.order {
		if wanted[key] {
			continue
		}
		if p := h.projects[key]; p != nil {
			order = append(order, key)
			h.leave(key, p)
		} else {
			delete(h.failed, key)
			h.stateMu.Lock()
			delete(h.states, key)
			h.stateMu.Unlock()
		}
	}
	h.stateMu.Lock()
	h.order = order
	h.stateMu.Unlock()
	h.chooseSource(ctx)
	if !h.candidateChecked {
		h.checkCandidate(ctx)
		h.candidateChecked = true
	}
	// No engine writes project snapshots until all cold markers and the host completion are durable.
	h.stateMu.Lock()
	if h.coldStart != 0 {
		h.coldDone = h.coldStart
	}
	err = h.writeStateLocked()
	h.stateMu.Unlock()
	if err != nil {
		return err
	}
	h.coldStart = 0
	h.startAll = false
	h.startProjects(ctx, wakeExisting || version != h.version)
	return nil
}

func (h *engineHost) startProjects(ctx context.Context, wakeExisting bool) {
	for _, key := range h.order {
		p := h.projects[key]
		if p == nil || p.left != nil {
			continue
		}
		if !p.started {
			p.started = true
			go func() { p.runDone <- p.engine.Run(ctx); h.signal() }()
		} else if wakeExisting {
			p.engine.Wake()
		}
	}
}

func (h *engineHost) include(ctx context.Context, key string, entry projectEntry) {
	if p := h.projects[key]; p != nil {
		p.entry = entry
		h.stateMu.Lock()
		row := h.states[key]
		row.Name = entry.Name
		h.states[key] = row
		h.stateMu.Unlock()
		own, err := os.ReadFile(projectConfigPath(entry.Path))
		if err != nil || string(own) != string(p.own) {
			h.leave(key, p)
		}
		return
	}
	if reason, failed := h.failed[key]; failed {
		h.record(key, entry, "unavailable", reason)
		return
	}
	p, err := h.enter(ctx, key, entry)
	if err != nil {
		h.logProject(entry.Path, "enter_failed", err)
		h.record(key, entry, "unavailable", err.Error())
		return
	}
	h.logProject(entry.Path, "enter", nil)
	h.projects[key] = p
	h.record(key, entry, "running", "")
}

func (h *engineHost) enter(ctx context.Context, key string, entry projectEntry) (*hostProject, error) {
	path := projectConfigPath(entry.Path)
	own, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.ParseWith(path, own, h.shared)
	if err != nil {
		return nil, err
	}
	deps, close, err := h.build(ctx, cfg, h.logger.With("project", entry.Path))
	if err != nil {
		return nil, err
	}
	if err := h.activate(ctx, entry.Path, deps.Store); err != nil {
		return nil, errors.Join(err, close())
	}
	deps.ForwardChat = func(ctx context.Context, chat, turn int64, target, text string) (engine.ForwardedChat, error) {
		return h.forwardChat(ctx, entry, deps.Store, chat, turn, target, text)
	}
	deps.ProjectKey = fmt.Sprintf("project:%x", sha256.Sum256([]byte(key)))
	deps.SharedLessonsDir = filepath.Join(h.home, "lessons")
	deps.Slots, deps.Switch = h.slots.project(key), h.replace.project(key)
	deps.BinaryPath, deps.Reload, deps.ColdDone = h.binary, h.readSettings, 0
	deps.ChatKeepMinutes = h.reader.chatKeepMinutes
	afterTick := deps.AfterTick
	deps.AfterTick = func() {
		if afterTick != nil {
			afterTick()
		}
		h.signal()
	}
	deps.HostState = func(state engine.HostState) error {
		h.stateMu.Lock()
		defer h.stateMu.Unlock()
		row := h.states[key]
		row.Observation = state
		h.states[key] = row
		return h.writeStateLocked()
	}
	return &hostProject{entry: entry, own: own, deps: deps, engine: engine.New(deps), close: close, runDone: make(chan error, 1)}, nil
}

var errForwardNotRunning = errors.New("forward target is not running")

func (h *engineHost) forwardChat(ctx context.Context, entry projectEntry, s *store.Store, chat, turn int64, target, text string) (engine.ForwardedChat, error) {
	var opened engine.ForwardedChat
	registry, err := projectRegistryRead()
	if err != nil {
		return opened, err
	}
	index, err := projectFind(registry, target)
	if err != nil {
		return opened, err
	}
	path, err := projectPathValue(registry.Projects[index].Path)
	if err != nil {
		return opened, err
	}
	if sameProjectPath(entry.Path, path) {
		return opened, errors.New("cannot forward to the source project")
	}
	h.stateMu.Lock()
	status := h.states[strings.ToLower(path)].Status
	h.stateMu.Unlock()
	if status != "running" {
		return opened, errForwardNotRunning
	}
	from, err := consoleProjectSources(entry.Path).resolve("")
	if err != nil {
		return opened, err
	}
	to, err := consoleProjectSources(path).resolve("")
	if err != nil {
		return opened, err
	}
	room, _, err := s.DesignChat(ctx, chat)
	if err != nil {
		return opened, err
	}
	opened, _, err = openForwardChat(ctx, from, to, room, turn, "글", text, h.clock.Now(), true)
	if err == nil {
		h.Wake()
	}
	return opened, err
}

func (h *engineHost) activate(ctx context.Context, project string, s *store.Store) (err error) {
	release, err := lockExecutionControl(ctx, project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	control, err := s.ExecutionControl(ctx)
	if err != nil {
		return err
	}
	if control.Contract == 1 && h.coldStart == 0 {
		return nil
	}
	state, err := readRunState(project)
	if err != nil {
		return err
	}
	done, err := childColdDone(state)
	if err != nil {
		return err
	}
	if control.Contract == 1 && done == h.coldStart {
		return nil
	}
	if err := h.checkUI(ctx); err != nil {
		return err
	}
	if _, err := writeChildControl(ctx, project, arguments{start: h.startAll && h.coldStart != 0}); err != nil {
		return err
	}
	state["cold_done"], _ = json.Marshal(h.coldStart)
	return writeChildState(project, state)
}

func (h *engineHost) chooseSource(ctx context.Context) {
	// Pending candidates stay owned until the host switches; draining builders until Leave joins them.
	h.replace.mu.Lock()
	source := h.replace.source
	h.replace.mu.Unlock()
	if p := h.projects[source]; p != nil && p.left != nil {
		return
	}
	if h.replace.project(source).Pending() {
		return
	}
	for _, key := range h.order {
		p := h.projects[key]
		if p == nil || p.left != nil {
			continue
		}
		revision := h.revision()
		if revision == "" {
			break
		}
		exists, err := p.deps.Git.CommitExists(ctx, revision)
		if err != nil {
			h.logger.Warn("find build source", "project", p.entry.Path, "error", err)
			continue
		}
		if exists {
			h.assignSource(key)
			return
		}
	}
	h.assignSource("")
}

func (h *engineHost) record(key string, entry projectEntry, status, reason string) {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	row := h.states[key]
	if status == "unavailable" {
		reason = lang.Text(lang.Current(), "맡지 못함") + ": " + reason
	}
	row.Name, row.Path, row.Status, row.Reason = entry.Name, entry.Path, status, reason
	h.states[key] = row
}

func (h *engineHost) writeStateLocked() error {
	state := engine.HostState{WriterPID: os.Getpid(), BinaryRevision: h.revision(), ColdDone: h.coldDone}
	rows := make([]hostProjectState, 0, len(h.states))
	for _, key := range h.order {
		row := h.states[key]
		rows = append(rows, row)
		if row.Observation.AuthPaused != nil {
			state.AuthPaused = row.Observation.AuthPaused
		}
		if row.Observation.JudgeUnauthorized != nil {
			state.JudgeUnauthorized = row.Observation.JudgeUnauthorized
		}
		if row.Observation.Rebuild != nil {
			state.Rebuild = row.Observation.Rebuild
		}
	}
	h.settingsMu.RLock()
	roles := h.settings.Roles
	h.settingsMu.RUnlock()
	for _, entry := range []struct {
		name string
		role engine.Role
	}{{"implementer", roles.Implementer}, {"reviewer", roles.Reviewer}, {"maestro", roles.Maestro}, {"briefer", roles.Briefer}} {
		if entry.role.Model == "" {
			state.SetupNeeded = append(state.SetupNeeded, entry.name)
		}
	}
	data, err := json.Marshal(struct {
		engine.HostState
		Projects      []hostProjectState `json:"projects"`
		SourceProject string             `json:"source_project"`
		LastRestart   *hostRestartState  `json:"last_restart"`
	}{state, rows, h.sourceProjectLocked(), h.lastRestart})
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	h.replace.mu.Lock()
	if h.replace.pending {
		fields["rebuild"], err = json.Marshal(map[string]any{"stage": "ready", "head": h.replace.head, "at": h.replace.since, "deadline": h.replace.since.Add(3 * time.Minute)})
	}
	h.replace.mu.Unlock()
	if err != nil {
		return err
	}
	return writeChildState(filepath.Dir(h.home), fields)
}

func (h *engineHost) leave(key string, p *hostProject) {
	if p.left != nil {
		return
	}
	if _, failed := h.failed[key]; !failed {
		h.record(key, p.entry, "leaving", lang.Text(lang.Current(), "내보내는 중"))
	}
	project := p.entry.Path
	h.logProject(project, "leave", nil)
	p.left = make(chan error, 1)
	go func() {
		err := p.engine.Leave(context.Background())
		if p.started {
			runErr := <-p.runDone
			// Leave already returned shutdown errors; Run additionally returns its expected cancellation.
			if !errors.Is(runErr, context.Canceled) {
				err = errors.Join(err, runErr)
			}
		}
		err = errors.Join(err, p.close())
		h.logProject(project, "left", err)
		p.left <- err
		h.signal()
	}()
}

func (h *engineHost) collect() {
	for key, p := range h.projects {
		if p.left != nil {
			select {
			case err := <-p.left:
				if err != nil {
					h.failed[key] = err.Error()
					h.record(key, p.entry, "unavailable", err.Error())
				}
				if p.deps.Switch.BuildEnabled() {
					h.replace.setSource("")
				}
				delete(h.projects, key)
			default:
			}
			continue
		}
		select {
		case err := <-p.runDone:
			h.logProject(p.entry.Path, "run_ended", err)
			p.runDone <- err
			h.failed[key] = fmt.Sprint(err)
			h.record(key, p.entry, "unavailable", fmt.Sprint(err))
			h.leave(key, p)
		default:
		}
	}
}

// CanSwitch can start builds, so only engines still accepting work may participate.
func (h *engineHost) switchProjects() []hostSwitchProject {
	projects := []hostSwitchProject{}
	for _, key := range h.order {
		if p := h.projects[key]; p != nil && p.left == nil {
			projects = append(projects, hostSwitchProject{path: p.entry.Path, engine: p.engine})
		}
	}
	return projects
}

func (h *engineHost) restart() error {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	h.replace.mu.Lock()
	h.lastRestart = &hostRestartState{At: h.clock.Now().UTC(), Reason: "rebuild: " + h.replace.head}
	h.replace.mu.Unlock()
	if err := h.writeStateLocked(); err != nil {
		return err
	}
	return &engine.ErrRestartInto{}
}

// An expired deadline still needs its first decision if another check crossed it.
func (h *engineHost) switchDeadline(timer *time.Timer) (<-chan time.Time, bool) {
	at, checked := h.replace.deadlineState()
	if at.IsZero() {
		return nil, false
	}
	if delay := at.Sub(h.clock.Now()); delay > 0 {
		timer.Reset(delay)
		return timer.C, false
	}
	return nil, !checked
}

func (h *engineHost) Run(ctx context.Context) (err error) {
	defer func() { err = h.shutdown(err) }()
	if err := h.refresh(ctx); err != nil {
		return err
	}
	h.startupGoal(ctx)
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		deadline, due := h.switchDeadline(timer)
		if err := ctx.Err(); err != nil {
			h.checkShutdownSignal()
			return err
		}
		if !due {
			select {
			case <-ctx.Done():
				h.checkShutdownSignal()
				return ctx.Err()
			case <-h.wake:
				if err := h.handleWake(ctx); err != nil {
					h.logger.Warn("refresh engine projects", "error", err)
				}
			case reply := <-h.judgeReads:
				h.answerJudge(ctx, reply)
			case <-h.notice:
				h.collect()
				if err := h.update(ctx, false); err != nil {
					h.logger.Warn("refresh engine projects", "error", err)
				}
			case <-deadline:
			}
			timer.Stop()
		}
		ready, err := h.replace.decide(ctx, h.switchProjects())
		if err != nil {
			h.logger.Warn("engine switch check", "error", err)
		}
		if ready {
			if !h.clock.Now().Before(h.replace.deadline()) {
				h.logger.Warn("rebuild wait cap reached; switching")
			}
			return h.restart()
		}
	}
}
