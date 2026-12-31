// Package conversation connects a persistent human conversation to a tool-using session.
package conversation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/judge"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// The speech guidelines in assistant.md come from considerate-speech 0.2.0:
// skills/considerate-speech/SKILL.md and skills/considerate-speech/references/ko.md.
var contract = lang.Load("assistant.md")

type Options struct {
	Workspace       func(context.Context, string, string, json.RawMessage) (WorkspaceCall, error)
	Report          func(error, error)
	Home, Worker    string
	Profile         string // the user profile: its secrets stay out of reach, ~ in paths names it
	Store           *store.Store
	Delta           func(id string, d StreamDelta)
	ProgressChanged func(id string) // sandbox preparation or the running tool changed
	CommandOutput   func(id, line string)
	JobsChanged     func(id string) // a background command of the conversation started or ended
	// TerminalsChanged tells that a shell tab of the conversation opened or ended.
	TerminalsChanged func(id string)
	// PagesChanged tells that a conversation has other pages of the browser open, or one shows something else.
	PagesChanged func(id string)
	// OwnPort tells whether a port of this computer is the console's.
	OwnPort func(port int) bool
	// FilesChanged tells that a person changed files of a project here, or what is staged of them.
	FilesChanged func(repo string)
	// GitLine tells the last line that the commit or push under way in a folder printed.
	GitLine func(folder, line string)
	// ReviewChanged tells that the review of a conversation's changes, or what the person marked in them, is another one.
	// run: one started or ended.
	ReviewChanged func(id string, run bool)
	// CanvasChanged tells that a person moved a frame of the canvas, which no event of the conversation says.
	CanvasChanged func(id string)
	// MCPConnected takes how a session's connection to a server went, or why it ended.
	MCPConnected   func(server config.MCPServer, status session.MCPStatus)
	CleanupChanged func()
	Listed         func(id string) // what the lists and its screens show of a conversation changed without an event
	TaskStatus     func(context.Context, string) (string, error)
	RunTask        func(context.Context, string) error
	StopTask       func(id string) error
	// Hold keeps the records of a conversation where they are until release, waiting while they are moved but no longer than ctx.
	Hold func(ctx context.Context, id string) (release func(), err error)
	// AttentionChanged tells what conversations and Tasks show now, nil for one that is gone.
	AttentionChanged func(map[string]AttentionChange)
	// SchedulesChanged tells that a schedule or how one of its turns went is another one. NothingToTell takes the conversation
	// of a turn that has nothing for the person, and RunFailed a turn that did not even get one.
	SchedulesChanged func()
	NothingToTell    func(id string)
	RunFailed        func(s store.Schedule, why string)
	// Digest tells the person once a day what waits and what ended. See SetDaily.
	Digest func() error
}

type Engine struct {
	Options
	// Set only by SetProviders, under mu.
	chatModels              func(config.ChatTarget) (session.Provider, error) // binds a conversation's chosen model
	readerModel, judgeModel session.Provider
	checker                 judge.Checker
	providerErr             error
	ctx                     context.Context
	cancel                  context.CancelFunc
	mu                      sync.Mutex
	active                  map[string]*live
	making                  map[string]chan struct{} // under mu; folders of worktrees that are being made or removed
	undecided               map[string]bool          // under mu; folders of cleared worktrees that may come back
	removing                sync.Mutex               // held while the folders of cleared worktrees are removed
	halted                  map[string]bool          // under mu; conversations that start no session for now, true when one was to start
	packing                 map[string]packing       // under mu; conversations to compact once a session runs again
	resting                 map[string]bool          // under mu; not nil while the console ends, with the conversations that have a Task to report: see Rest
	wg                      sync.WaitGroup
	settings                sync.Mutex
	rules                   *permission.Rules
	projects                sync.Mutex
	leaving                 sync.Mutex // orders what ended turns leave for the lists
	heads                   map[string]string
	blocked                 error
	foldersReady, swept     chan struct{}
	boxMu                   sync.Mutex
	boxes                   map[string]int // open conversation sandboxes per write or create root
	// stats keeps one *snapshot.StatCache per project for the change view's work tree
	// scans; it lives with the engine and holds a size, time and ID per file.
	stats          sync.Map
	counts         sync.Map // by the folder of a project a map of countedFile, those of its last list
	access         accessRequests
	pendingCleanup map[string]error
	staleTasks     *taskloop.StaleWorkspaces
	folderMu       sync.Mutex
	staleFolders   map[string]bool // true while a live session uses the directory
	activeRecords  map[string]*shellBox
	retained       map[string]*repoGrants // by conversation, under boxMu
	// canvasLocks holds a *sync.Mutex per conversation id that orders reads and changes of its canvas board.
	// ponytail: entries stay for the engine's life, a few bytes per conversation opened.
	canvasLocks sync.Map
	terms       terminals
	Browser     *browser.Browser
	attentionMu sync.Mutex
	attention   map[string]Attention // what each live item was last told to show
	alarm       *time.Timer          // see setAlarm
	turnAt      time.Time            // when the next turn of a schedule is
	catching    sync.Mutex           // held while the turns begin whose time came
	turning     sync.Map             // the ids of the schedules of which one begins
	daily       string               // the time of the clock at which Digest runs
	dailyAt     time.Time            // when that is next
	rewording   rewording
	git         gitWorks
	reviews     reviews
	pulls       pulls
	jobSeq      atomic.Uint64 // numbers background commands across sessions
}
type live struct {
	workspaceCall *WorkspaceCall
	turnSeq       int // the word that began the last turn a person began, which the session tells also of an earlier console's
	backedUp      int
	fileTurn      bool
	judgeDenials  int
	judgeChanged  bool
	recovers      map[string]string // by the path of a file outside the project its contents that are not lost with it, see recoverable
	// steps holds each tool call from its permission check to its output, by call id, and step the one at work.
	steps map[string]*Step
	step  *Step
	done  chan struct{}
	*Engine
	reader          session.Provider
	c               store.Conversation
	wake, interrupt chan struct{}
	mu              sync.Mutex
	hurry           chan struct{} // tells the turn at work that the person may have words to be heard now
	askSlot         chan struct{}
	pending         *Pending
	answer          chan askResult
	stream          []StreamPart
	thoughts        thoughts
	progress        Progress
	turn            Spent                       // what the turn took so far
	called          config.Target               // last model called this turn, even if it failed
	beside          func(func(context.Context)) // runs work of the session that the next turn does not wait for
	pausedAt        time.Time
	cancel          context.CancelCauseFunc
	approvedTasks   []Registration  // of the card that the person allowed
	approvedPlan    *store.Schedule // that the person let the assistant make
	letGo           letGo           // the push that git_push was let do
	browsing        browsing        // what the browser tool was let do
	mode            string
	planning        bool              // the conversation only reads
	held            *heldTurn         // the turn that a schedule began, nil for a session with a person
	under           bounds            // what the call at work was let run under
	loose           string            // the agent that has the turn, when it runs commands of its own
	model           config.ChatTarget // guarded by Engine.mu
	answered        codex.Destination // what answered last by that model's choice, guarded by Engine.mu
	posted          bool
	noticeThrough   int64 // the last row the assistant has heard of as a notice
	// idle: the session waits for a human word. stopped: the human stopped the last turn,
	// so words held for its end stay held.
	preparing     bool
	idle, stopped bool
	state         string               // the status last recorded
	packing       packing              // the next request compacts, or the idle session
	tidying       bool                 // the idle session does
	context       *session.ContextSize // after the last response of this session

	exec *executor // published and retired under live.mu
	mcp  mcpServers
	// leftOut is what the person kept out of the conversation, set before the session opens its servers.
	leftOut store.LeftOut
}

func (e *Engine) SetProviders(chat func(config.ChatTarget) (session.Provider, error), reader, design session.Provider, checker judge.Checker, err error) {
	e.mu.Lock()
	e.chatModels, e.readerModel, e.judgeModel, e.providerErr = chat, reader, design, err
	e.checker = checker
	e.mu.Unlock()
	if err := e.reschedule(); err != nil { // Until now nothing could go by itself.
		e.Report(lang.Errorf("예약을 읽지 못함"), err)
		e.wind()
	}
}

// The design judge is read per check, so a saved setting applies to the next one.
func (e *Engine) judge() session.Provider {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.judgeModel
}

func playgroundAdvice() string {
	return lang.Say("이 대화는 프로젝트 없이 시작했다. 작업 폴더는 이 대화 전용으로 만든 빈 Git 저장소이고 새 파일과 실험은 여기에 둔다. 사람이 다른 폴더나 프로젝트의 파일을 고쳐 달라고 하면 그 폴더의 절대 경로로 read·search·write·edit를 쓰고, 셸은 dir에 그 폴더를 준다. 그 폴더나 상위 폴더에 AGENTS.md나 CLAUDE.md가 있으면 먼저 읽고 따른다. 작업 폴더 밖 쓰기는 권한 모드에 따라 사람에게 묻거나 판정 모델이 확인한다.")
}

func (l *live) assistantContract() string {
	advice := sandbox.ShellAdvice()
	if l.currentMode() == "full" {
		advice = lang.Say("전체 권한 모드다. 셸과 write·edit는 격리 없이 사용자 권한으로 실행한다. 셸과 프로젝트 밖 쓰기는 판정 모델의 검토를 거친다.")
	}
	if config.IsPlayground(l.Profile, l.c.Project) {
		advice += "\n" + playgroundAdvice()
	}
	return strings.NewReplacer("{{planMark}}", planMark(), "{{other}}", otherOption(lang.Current()), "{{writeOwn}}", writeOwn(lang.Current()), "{{recommended}}", recommended()).Replace(contract.Text()) + "\n" + advice
}

func (l *live) beginTurn(s *session.Session) error {
	e := l.Engine
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.providerErr != nil {
		return e.providerErr
	}
	if e.chatModels == nil {
		return lang.Errorf("provider: 역할 설정 없음")
	}
	if l.model.Model == "" {
		return lang.Errorf("대화 모델 없음: 입력창 아래에서 모델을 고르세요")
	}
	s.Provider, l.reader = chatModel{l}, e.readerModel
	// The settings screen tells of a file that cannot be read; the first choices stand in for it here.
	console, _ := config.ReadConsole(e.Home)
	s.Thoughts = console.Think != "hide"
	s.Tools.ExternalMCP = nil
	if l.reader != nil {
		s.Tools.ExternalMCP = l.externalMCP
	}
	return nil
}

func New(ctx context.Context, options Options) (*Engine, error) {
	if err := options.Store.EndLeftTurns(func(t store.LeftTurn) (string, any) { return options.leftTurn(ctx, t) }); err != nil {
		return nil, err
	}
	if err := options.Store.EndLeftRuns(errConsoleOff.Error()); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	e := &Engine{Options: options, ctx: ctx, cancel: cancel, active: make(map[string]*live), heads: make(map[string]string), boxes: make(map[string]int),
		terms: terminals{tabs: map[string][]*TerminalTab{}, last: map[string]int{}, run: rand.Text()}}
	e.foldersReady, e.swept = make(chan struct{}), make(chan struct{})
	e.pendingCleanup = make(map[string]error)
	e.activeRecords = make(map[string]*shellBox)
	e.retained = make(map[string]*repoGrants)
	e.halted = make(map[string]bool)
	e.making = make(map[string]chan struct{})
	e.undecided = make(map[string]bool)
	e.packing = make(map[string]packing)
	e.staleFolders = make(map[string]bool)
	e.reviews.runs = make(map[string]*reviewRun)
	e.pulls.waiting = make(map[string]*waitingPull)
	var err error
	if e.Browser, err = e.newBrowser(); err != nil {
		return nil, err
	}
	if e.attention, err = e.readAttention(nil); err != nil {
		return nil, err
	}
	return e, nil
}

// Close ends every session and shell tab.
func (e *Engine) Close() {
	e.mu.Lock()
	e.cancel()
	e.mu.Unlock()
	// OpenTerminal checks the engine's end under the lock CloseTerminals takes.
	e.CloseTerminals("")
	e.Browser.Close()
	e.wg.Wait()
	e.boxMu.Lock()
	for id := range e.retained {
		if err := e.releaseReposLocked(id); err != nil {
			e.Report(lang.Errorf("저장소 쓰기 권한 회수 실패"), err)
		}
	}
	e.boxMu.Unlock()
}

// Send stores a human word, which goes when the person chose.
func (e *Engine) Send(id string, comments []Comment, text, looking string, files []store.WordFile, when When) error {
	w, err := prepareWord(comments, text, looking, files)
	if err == nil {
		err = when.set(&w)
	}
	if err != nil {
		return err
	}
	if err := e.send(id, w); err != nil || w.At == "" {
		return err
	}
	return e.waits(id)
}

func (e *Engine) send(id string, w store.HumanWord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c, seq, err := e.queueWord(id, &w)
	if err != nil || w.At != "" {
		return err
	}
	if w.Delivery != "later" {
		if err := e.closeAskWithWords(id, seq); err != nil {
			return err
		}
	}
	e.wakeLocked(c)
	return nil
}

// queueWord persists a word while the engine lock protects the conversation's lifetime.
func (e *Engine) queueWord(id string, w *store.HumanWord) (c store.Conversation, seq int, err error) {
	if err := e.ctx.Err(); err != nil {
		return c, 0, err
	}
	c, err = e.Store.Conversation(id)
	if err != nil {
		return c, 0, err
	}
	if _, busy := e.halted[id]; busy && c.Side {
		return c, 0, lang.Errorf("이미 지우는 중인 곁질문입니다")
	}
	if e.chatModels != nil {
		if _, err := e.chatModels(c.Model); err != nil {
			return c, 0, err
		}
	}
	if c.Resumes != "" {
		w.Delivery = "later"
	}
	drafts := filepath.Join(c.Dir, draftFolder)
	made, err := saveWord(c.Dir, *w, drafts)
	if err != nil {
		return c, 0, err
	}
	seq, err = e.Store.SendWord(id, *w)
	if err != nil {
		return c, 0, errors.Join(err, discardWord(c.Dir, made))
	}
	e.dropDraftFiles(drafts, *w)

	return c, seq, nil
}

// ReportTask lets the conversation's session report a Task notice that it has not answered, but not while the console ends.
func (e *Engine) ReportTask(id string) error {
	e.mu.Lock()
	rests := e.resting != nil
	if rests {
		e.resting[id] = true
	}
	e.mu.Unlock()
	if rests {
		return nil
	}
	return e.Wake(id)
}

// Wake lets the conversation's session go on with what it has not answered. A person may have asked for it, who gets it
// also while the console ends.
func (e *Engine) Wake(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	// The watcher may have selected this notice before the conversation
	// was archived or deleted.
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil {
		e.wakeLocked(c)
	}
	return err
}

// Rest has the engine begin nothing by itself while the console ends, for the end would cut it: no report of a Task, no
// turn of a schedule, no word whose time came and no turn that stopped until then. The next console takes them up, and goOn
// does once the end is called off. What a person does meanwhile begins as ever.
func (e *Engine) Rest() (goOn func()) {
	e.mu.Lock()
	e.resting = make(map[string]bool)
	e.mu.Unlock()
	return func() {
		e.mu.Lock()
		tasks := e.resting
		e.resting = nil
		e.mu.Unlock()
		e.wind()
		for id := range tasks {
			if err := e.ReportTask(id); err != nil && e.ctx.Err() == nil {
				e.Report(lang.Errorf("%s: Task 결과 보고 시작 실패", id), err)
			}
		}
	}
}

// Retry goes on with a turn that ended in an error. A turn already going on again needs nothing.
func (e *Engine) Retry(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	if err == nil && c.Status == "error" {
		c.Resumes = "" // The person does not wait for that.
		e.wakeLocked(c)
	}
	return err
}

// wakeLocked lets the conversation's session pick up a word or notice that may go now. One that goes on at a time does so
// then, for no account would answer before, and to stop again would take that time from it.
func (e *Engine) wakeLocked(c store.Conversation) {
	if c.Resumes != "" {
		return
	}
	if _, busy := e.halted[c.ID]; busy {
		e.halted[c.ID] = true
		return
	}
	l := e.active[c.ID]
	if l == nil {
		e.startLocked(c, "")
		return
	}
	l.posted = true
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) startLocked(c store.Conversation, branch string) {
	ctx, cancel := context.WithCancelCause(e.ctx)
	l := &live{progress: Progress{WorkingSince: time.Now().UTC()}, preparing: true, steps: map[string]*Step{}, step: &Step{}, askSlot: make(chan struct{}, 1), done: make(chan struct{}), Engine: e, c: c, mode: c.Mode, planning: c.Planning, model: c.Model, cancel: cancel, wake: make(chan struct{}, 1), interrupt: make(chan struct{}, 1), hurry: make(chan struct{}, 1), packing: e.packing[c.ID]}
	delete(e.packing, c.ID)
	e.active[c.ID] = l
	e.wg.Go(func() {
		defer close(l.done)
		err := l.run(ctx, branch)
		e.mu.Lock()
		defer e.mu.Unlock()
		if cause := context.Cause(ctx); errors.Is(cause, errSessionEnd) || errors.Is(cause, errSessionAnew) || errors.Is(cause, errHeldOver) {
			err = cause
		}
		anew := errors.Is(err, errSessionAnew) && e.ctx.Err() == nil // It took words that it answers nowhere, and rested before.
		l.ended(err, anew)
		delete(e.active, c.ID)
		cancel(nil)
		// A word sent to a session that then ended is answered by a new one.
		if e.ctx.Err() == nil && !errors.Is(err, errSessionEnd) && (anew || l.wordsWait()) {
			c.Mode, c.Planning, c.Model = l.mode, l.planning, l.model
			e.wakeLocked(c)
		} else if l.held != nil && l.held.nothing && e.ctx.Err() == nil {
			e.wg.Go(func() { e.NothingToTell(c.ID) })
		}
	})
}

// ended records how the session ended. Callers hold the engine's lock.
func (l *live) ended(err error, anew bool) {
	over := l.ctx.Err() != nil || errors.Is(err, errSessionEnd) || errors.Is(err, errHeldOver)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil && !l.idle {
		err = errConsoleOff
	}
	// A turn that failed can go on, and then hears of the leave it has not heard of.
	if failed := l.Store.EndLeave(l.c.ID, over); failed != nil {
		l.Report(lang.Errorf("쓰지 않은 허락을 끝내지 못함"), failed)
	}
	if !over && !anew && l.turnEnded(false) {
		l.wg.Go(func() { l.left(l.ctx, l.c, l.touched()) })
	}
	l.pullAfter(l.c.ID, l.turnSeq, false)
	if (over || anew) && !errors.Is(err, errConsoleOff) {
		l.status("idle", lang.Say("기다림"))
		l.runEnds("stopped", "")
	} else {
		line, f := why(err)
		l.status("error", line, f)
		l.runEnds("failed", line)
	}
}

func (l *live) wordsWait() bool {
	if !l.posted {
		return false
	}
	wait, err := l.Store.WordsWait(l.c.ID)
	return err != nil || wait
}

// status records what the session does now. One that already rests records no rest again: nothing happened. The caller
// holds the live session lock.
func (l *live) status(state, summary string, data ...any) {
	if state == "idle" && l.state == state {
		return
	}
	l.state = state
	if err := l.Store.ConversationEvent(l.c.ID, state, "status", summary, data...); err != nil {
		l.cancel(err)
	}
}

func (l *live) run(ctx context.Context, branch string) error {
	if err := l.hold(); err != nil {
		return err
	}
	l.mu.Lock()
	l.status("preparing", lang.Say("준비 중"))
	l.mu.Unlock()
	c, err := l.ensureFolder(ctx, l.c.ID)
	if err != nil {
		return err
	}
	l.c.Folder, l.c.Worktree = c.Folder, c.Worktree // It may be in another place than before.
	spec := session.Session{Role: "assistant", WorkDir: l.c.Folder, Worker: l.Worker, Profile: l.Profile, Transcript: filepath.Join(l.c.Dir, "transcript.jsonl"),
		Permit: l.permit, Interrupt: l.interrupt, Record: l.record, BeforeReceive: l.beforeReceive, Hurry: l.hurry, WordsWait: l.wordsHurry, BeginAssistantTurn: l.beginTurn, BeforeTurnEnd: l.unfinishedTodos, CompactAsked: l.compactAsked}
	if err := l.beginTurn(&spec); err != nil {
		return err
	}
	seq, notice, err := session.Delivered(ctx, spec.Transcript)
	l.noticeThrough = notice
	spec.Resume = err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if spec.Rewind, err = l.goesBack(l.c.ID); err == nil && !spec.Resume {
		spec.Rewind, err = nil, l.Store.RewindHeard(l.c.ID) // Nothing was written that it goes back over.
	}
	if err != nil {
		return err
	}
	// Words are taken before the transcript is written; a crash between the two returns them.
	if err := l.Store.ReturnWords(l.c.ID, seq); err != nil {
		return err
	}
	settings, _ := config.ReadSettings(l.Home, sandbox.DefaultStall) // the settings screen tells of a file that cannot be read
	x := &executor{stall: settings.Stall, l: l, life: ctx, callCtx: ctx, boxes: make(map[*sandbox.Worker]*shellBox)}
	l.mu.Lock()
	l.exec = x
	l.mu.Unlock()
	defer x.shutdown()
	if err := l.configure(ctx, branch, x, &spec, settings); err != nil {
		return err
	}
	life := ctx
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	inbox := make(chan []session.Message)
	spec.Inbox = inbox
	var beside sync.WaitGroup
	beside.Go(func() { l.feed(ctx, inbox) })
	l.beside = func(work func(context.Context)) { beside.Go(func() { work(ctx) }) }
	result, err := session.Run(ctx, spec)
	stop()
	beside.Wait()
	if cause := context.Cause(life); cause != nil {
		return cause
	}
	if err != nil {
		return err
	}
	return lang.Errorf("대화 종료: %s", result.Reason)
}

func (l *live) configure(ctx context.Context, branch string, worker *executor, s *session.Session, settings config.Settings) error {
	left, err := l.Store.LeftOut(l.c.ID)
	if err != nil {
		return err
	}
	l.leftOut = left
	if s.Resume {
		s.IndexedThrough, err = l.Store.LastAssistantOffset(l.c.ID)
		if err != nil {
			return err
		}
		l.judgeDenials, err = l.Store.LastActionDenials(l.c.ID)
		if err != nil {
			return err
		}
	} else {
		if branch == "" {
			_, branch, err = l.resolveProject(ctx, l.c.Folder)
			if err != nil {
				return err
			}
		}
		var first firstInput
		if err := l.writeFirstInput(branch, s, &first); err != nil {
			return err
		}
		if !left.Has(store.LeftSkills) {
			first.add("skills", "", skillInput(l.Home))
			l.pluginInput(ctx, worker, settings.Stall, &first)
		}
		first.add("worktree", "", worktreeInput(l.c))
		if err := l.scheduleInput(&first); err != nil {
			return err
		}
		s.Brief, s.Sections, s.LeftOut = first.text.String(), first.sections, first.leftOut
	}
	s.Compact = settings.Compact
	s.Tools.OpenExecutor = func() (session.Executor, error) { return worker, nil }
	s.Tools.Stall = settings.Stall
	scheduled := l.held != nil
	s.AssistantPrompt = func() (string, []session.HarnessTool) {
		tools := l.tools()
		if scheduled {
			tools = l.toolsAlone(tools)
		}
		return l.assistantContract(), tools
	}
	if l.c.Side {
		s.Tools.Missing = l.notOnSide
		return nil
	}
	if scheduled { // No servers either.
		return nil
	}
	l.openMCP(s)
	return nil
}

// Interrupt stops the turn at work. It tells whether its words went back into the message box, nothing having come of them.
func (e *Engine) Interrupt(ctx context.Context, id string) (returned bool, err error) {
	if returned, err = e.returnWords(ctx, id); returned || err != nil {
		return returned, err
	}
	return false, e.interrupt(id)
}

func (e *Engine) interrupt(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.interruptLocked(id)
}

func (e *Engine) interruptLocked(id string) error {
	l := e.active[id]
	if l == nil {
		_, err := e.Store.Conversation(id)
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.preparing {
		// Plugin hooks and MCP setup precede the first interruptible turn.
		l.cancel(errSessionEnd)
		return nil
	}
	select {
	case l.interrupt <- struct{}{}:
	default:
	}
	return nil
}
