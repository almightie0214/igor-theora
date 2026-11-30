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
	"github.com/almightie0214/igor-theora/core/fileio"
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
	Name          string           `json:"name"`
	Path          string           `json:"path"`
	Status        string           `json:"status"`
	Reason        string           `json:"reason,omitempty"`
	HostingReason string           `json:"hosting_reason,omitempty"`
	Observation   engine.HostState `json:"observation"`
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
	embedder         engine.Embedder
	projects         map[string]*hostProject
	failed           map[string]string
	order            []string
	wake, notice     chan struct{}
	wakeMu           sync.Mutex
	wakeProjects     map[*engine.Engine]struct{}
	judgeReads       chan chan judgeReading
	slots            hostSlots
	replace          hostReplace
	build            func(context.Context, config.Config, *slog.Logger) (engine.Deps, func() error, error)
	checkGh          func(context.Context, string) error
	ghOK             bool            // Owned by the host loop, like membership.
	wanted           map[string]bool // Projects asked for; guarded by stateMu.
	prepareAll       bool            // Prepare every registered project without being asked (host tests).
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
		projects: make(map[string]*hostProject), failed: make(map[string]string), states: make(map[string]hostProjectState), wake: make(chan struct{}, 1), notice: make(chan struct{}, 1), wakeProjects: make(map[*engine.Engine]struct{})}
	// A replaced child keeps preparing what its predecessor had prepared; a cold start clears this (runHost).
	// The predecessor's last write during a switch marks its projects "leaving".
	var previous []hostProjectState
	_ = json.Unmarshal(state["projects"], &previous)
	for _, row := range previous {
		if row.Status == "running" || row.Status == "preparing" || row.Status == "leaving" {
			h.wantedKeys()[strings.ToLower(row.Path)] = true
		}
	}
	h.provider = newFileProviderState(filepath.Dir(home), filepath.Join(home, "data", "accounts.state"), logger, h.clock.Now)
	h.provider.useStore(context.Background(), s)
	h.slots.wake = h.Wake
	h.replace.now, h.replace.wake, h.replace.logger = h.clock.Now, h.Wake, logger
	h.build = h.buildProject
	h.checkGh = ghAuthStatus
	return h, nil
}

func (h *engineHost) Wake() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
	// The host loop can be waiting for a project's admission lock during a switch check.
	h.wakeMu.Lock()
	projects := make([]*engine.Engine, 0, len(h.wakeProjects))
	for e := range h.wakeProjects {
		projects = append(projects, e)
	}
	h.wakeMu.Unlock()
	for _, e := range projects {
		e.Wake()
	}
}
func (h *engineHost) signal() {
	select {
	case h.notice <- struct{}{}:
	default:
	}
}

func (h *engineHost) loadSettings(ctx context.Context) error {
	if h.reader == nil {
		h.reader = newSettingsReader(h.logger, h.provider.client)
	}
	settings, version, err := h.reader.reload(ctx)
	if err != nil || version == h.version {
		return err
	}
	h.settingsMu.Lock()
	if h.version == 0 {
		h.judge = liveJudge{dir: secretsDir(), read: h.reader.judgeSettings, provider: h.provider, home: h.home, now: h.clock.Now}
		h.embedder = liveEmbedder{dir: secretsDir(), home: h.home, read: h.reader.retrievalSettings}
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
	h.writePreparing(0, 0)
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
	h.writePreparing(0, len(registry.Projects))
	for i, entry := range registry.Projects {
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
		h.admit(ctx, key, entry)
		h.writePreparing(i+1, len(registry.Projects))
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
			h.wakeMu.Lock()
			h.wakeProjects[p.engine] = struct{}{}
			h.wakeMu.Unlock()
			go func() { p.runDone <- p.engine.Run(ctx); h.signal() }()
		} else if wakeExisting {
			p.engine.Wake()
		}
	}
}

// A project is prepared only once something asks for it (a console action, a CLI command, a forwarded chat,
// or a start-all launch); until then it stays "idle". The cold reset still covers every project so the
// console's generation contract holds for projects prepared later.
func (h *engineHost) admit(ctx context.Context, key string, entry projectEntry) {
	pending := false
	if h.coldStart != 0 {
		if err := h.resetColdStart(ctx, entry.Path); err != nil {
			h.logProject(entry.Path, "cold_reset_failed", err)
			h.record(key, entry, "unavailable", err.Error())
			return
		}
		pending = pendingDesignWork(ctx, entry.Path)
	}
	h.stateMu.Lock()
	if h.startAll || pending {
		h.wantedKeys()[key] = true
	}
	asked := h.prepareAll || h.wanted[key]
	h.stateMu.Unlock()
	if h.projects[key] == nil && !asked {
		h.record(key, entry, "idle", "")
		return
	}
	if h.projects[key] == nil && h.coldStart == 0 {
		h.record(key, entry, "preparing", "")
		h.stateMu.Lock()
		if err := h.writeStateLocked(); err != nil {
			h.logger.Warn("write preparing project", "project", entry.Path, "error", err)
		}
		h.stateMu.Unlock()
	}
	h.include(ctx, key, entry)
}

// A chat left waiting across a cold start still needs its project; a read failure leaves it to the next ask.
func pendingDesignWork(ctx context.Context, project string) bool {
	s, err := store.Open(filepath.Join(project, ".theora", "data", "core.sqlite3"))
	if err != nil {
		return false
	}
	defer s.Close()
	turns, err := s.PendingDesignTurns(ctx)
	return err == nil && len(turns) > 0
}

// want marks a project as asked for; the host keeps it prepared for its lifetime.
func (h *engineHost) want(path string) {
	if p, err := projectPathValue(path); err == nil {
		path = p
	}
	h.stateMu.Lock()
	h.wantedKeys()[strings.ToLower(filepath.Clean(path))] = true
	h.stateMu.Unlock()
	h.Wake()
}

// Callers hold stateMu.
func (h *engineHost) wantedKeys() map[string]bool {
	if h.wanted == nil {
		h.wanted = map[string]bool{}
	}
	return h.wanted
}

func (h *engineHost) include(ctx context.Context, key string, entry projectEntry) {
	if p := h.projects[key]; p != nil {
		p.entry = entry
		h.stateMu.Lock()
		row := h.states[key]
		row.Name = entry.Name
		h.states[key] = row
		h.stateMu.Unlock()
		own, err := fileio.ReadFile(projectConfigPath(entry.Path))
		if err != nil || string(own) != string(p.own) {
			h.leave(key, p)
		} else if p.left == nil && (row.HostingReason == "gh_missing" || row.HostingReason == "gh_login") {
			h.retryHosting(ctx, key, p)
		}
		return
	}
	if reason, failed := h.failed[key]; failed {
		h.record(key, entry, "unavailable", reason)
		return
	}
	h.setHostingReason(key, "")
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
	own, err := fileio.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.ParseWith(path, own, h.shared)
	// Noted before admission can fail, so retries and reentries with the same bytes stay silent.
	h.reader.ignored.note(path, own, cfg.Ignored.Project)
	if err != nil {
		return nil, err
	}
	deps, close, err := h.build(ctx, cfg, h.logger.With("project", entry.Path))
	if err != nil {
		return nil, err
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
	if status == "idle" || status == "preparing" {
		h.wantedKeys()[strings.ToLower(path)], status = true, "running" // The Wake after opening prepares it.
	}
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

func (h *engineHost) resetColdStart(ctx context.Context, project string) (err error) {
	if h.coldStart == 0 {
		return nil
	}
	release, err := lockExecutionControl(ctx, project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, release()) }()
	state, err := readRunState(project)
	if err != nil {
		return err
	}
	done, err := childColdDone(state)
	if err != nil {
		return err
	}
	if done == h.coldStart {
		return nil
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

// Cold start progress (total 0 = reading settings). Each write is also the console readiness wait's progress notice;
// writeStateLocked replaces the whole file, so the completion write clears it.
func (h *engineHost) writePreparing(done, total int) {
	if h.coldStart == 0 {
		return
	}
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	root := filepath.Dir(h.home)
	state, err := readRunState(root)
	if err == nil {
		state["preparing"], _ = json.Marshal(map[string]int{"done": done, "total": total})
		err = writeChildState(root, state)
	}
	if err != nil {
		h.logger.Warn("write preparing progress", "error", err)
	}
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
	}{{"implementer", roles.Implementer}, {"reviewer", roles.Reviewer}} {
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
		fields["rebuild"], err = json.Marshal(map[string]any{"stage": "ready", "head": h.replace.head, "at": h.replace.since})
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
	h.wakeMu.Lock()
	delete(h.wakeProjects, p.engine)
	h.wakeMu.Unlock()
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

func (h *engineHost) Run(ctx context.Context) (err error) {
	defer func() { err = h.shutdown(err) }()
	if err := h.refresh(ctx); err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			h.checkShutdownSignal()
			return err
		}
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
		}
		ready, err := h.replace.decide(ctx, h.switchProjects())
		if err != nil {
			h.logger.Warn("engine switch check", "error", err)
		}
		if ready {
			return h.restart()
		}
	}
}
