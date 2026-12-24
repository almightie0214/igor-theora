// Package conversation connects a persistent human conversation to a tool-using session.
package conversation

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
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
//
//go:embed assistant.md
var contract string

type Options struct {
	Report          func(*lang.Text, error)
	Home, Worker    string
	Profile         string // the user profile: its secrets stay out of reach, ~ in paths names it
	Store           *store.Store
	Delta           func(id string, d StreamDelta)
	ProgressChanged func(id string) // sandbox preparation or the running tool changed
	CommandOutput   func(id, line string)
	JobsChanged     func(id string) // a background command of the conversation started or ended
	// TerminalsChanged tells that a shell tab of the conversation opened or ended.
	TerminalsChanged func(id string)
	// FilesChanged tells that a person changed files of a project here, or what is staged of them.
	FilesChanged func(repo string)
	// CommitLine tells the last line that the commit under way in a project printed.
	CommitLine func(repo, line string)
	// ReviewChanged tells that the review of a conversation's changes, or what the person marked in them, is another one.
	// run: one started or ended.
	ReviewChanged func(id string, run bool)
	// CanvasChanged tells that a person moved a frame of the canvas, which no event of the conversation says.
	CanvasChanged func(id string)
	// MCPConnected takes how a session's connection to a server went, or why it ended.
	MCPConnected   func(server config.MCPServer, status session.MCPStatus)
	CleanupChanged func()
	Listed         func() // what the lists show of a conversation changed without an event
	TaskStatus     func(context.Context, string) (string, error)
	RunTask        func(context.Context, string) error
	StopTask       func(id string) error
	// Hold keeps the records of a conversation where they are until release, waiting while they are moved but no longer than ctx.
	Hold func(ctx context.Context, id string) (release func(), err error)
	// AttentionChanged tells what conversations and Tasks show now, nil for one that is gone.
	AttentionChanged func(map[string]AttentionChange)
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
	attentionMu sync.Mutex
	attention   map[string]Attention // what each live item was last told to show
	alarm       *time.Timer          // for the conversation put off until the earliest time
	rewording   rewording
	commits     commits
	reviews     reviews
	pulls       pulls
	jobSeq      atomic.Uint64 // numbers background commands across sessions
}
type live struct {
	turnSeq      int // the word that began the last turn a person began, which the session tells also of an earlier console's
	backedUp     int
	fileTurn     bool
	judgeDenials int
	judgeChanged bool
	// steps holds each tool call from its permission check to its output, by call id, and step the one at work.
	steps map[string]*Step
	step  *Step
	done  chan struct{}
	*Engine
	reader          session.Provider
	c               store.Conversation
	wake, interrupt chan struct{}
	mu              sync.Mutex
	askSlot         chan struct{}
	pending         *Pending
	answer          chan askResult
	stream          []StreamPart
	thoughts        thoughts
	progress        Progress
	turn            Spent                       // what the turn took so far
	beside          func(func(context.Context)) // runs work of the session that the next turn does not wait for
	pausedAt        time.Time
	cancel          context.CancelCauseFunc
	approvedTask    *taskArgs
	mode            string
	planning        bool              // the conversation only reads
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
	defer e.mu.Unlock()
	e.chatModels, e.readerModel, e.judgeModel, e.providerErr = chat, reader, design, err
	e.checker = checker
}

// The design judge is read per check, so a saved setting applies to the next one.
func (e *Engine) judge() session.Provider {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.judgeModel
}

const playgroundAdvice = "이 대화는 프로젝트 없이 시작했다. 작업 폴더는 이 대화 전용으로 만든 빈 Git 저장소이고 새 파일과 실험은 여기에 둔다. " +
	"사람이 다른 폴더나 프로젝트의 파일을 고쳐 달라고 하면 그 폴더의 절대 경로로 read·search·write·edit를 쓰고, 셸은 dir에 그 폴더를 준다. " +
	"그 폴더나 상위 폴더에 AGENTS.md나 CLAUDE.md가 있으면 먼저 읽고 따른다. 작업 폴더 밖 쓰기는 권한 모드에 따라 사람에게 묻거나 판정 모델이 확인한다."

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
	advice := sandbox.ShellAdvice
	if l.mode == "full" {
		advice = "전체 권한 모드다. 셸과 write·edit는 격리 없이 사용자 권한으로 실행한다. 셸과 프로젝트 밖 쓰기는 판정 모델의 검토를 거친다."
	}
	if config.IsPlayground(e.Profile, l.c.Project) {
		advice += "\n" + playgroundAdvice
	}
	s.Contract = contract + "\n" + advice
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
	if e.attention, err = e.readAttention(nil); err != nil {
		return nil, err
	}
	e.setAlarm()
	return e, nil
}

// Close ends every session and shell tab.
func (e *Engine) Close() {
	e.mu.Lock()
	e.cancel()
	e.mu.Unlock()
	// OpenTerminal checks the engine's end under the lock CloseTerminals takes.
	e.CloseTerminals("")
	e.wg.Wait()
	e.boxMu.Lock()
	for id := range e.retained {
		if err := e.releaseReposLocked(id); err != nil {
			e.Report(lang.Textf("저장소 쓰기 권한 회수 실패"), err)
		}
	}
	e.boxMu.Unlock()
}

// Create starts a conversation in mode, or inherits the last conversation's mode. The words leave the box of that number.
func (e *Engine) Create(ctx context.Context, b store.Beginning, text string, files []store.WordFile) (store.Conversation, error) {
	w, err := prepareWord(text, "", files)
	if err != nil {
		return store.Conversation{}, err
	}
	if b.Mode != "" && !permission.ValidMode(b.Mode) {
		return store.Conversation{}, lang.Errorf("알 수 없는 권한 모드")
	}
	for _, name := range b.LeftOut {
		if _, server := strings.CutPrefix(name, store.LeftServer); !server && name != store.LeftMemory && name != store.LeftSkills {
			return store.Conversation{}, lang.Errorf("새 대화에서 뺄 수 없는 것: %s", name)
		}
	}
	if b.Planning {
		if err := checkHeld(b.Model); err != nil {
			return store.Conversation{}, err
		}
	}
	if strings.TrimSpace(b.Project) == "" {
		return e.createPlayground(ctx, b, w)
	}
	return e.create(ctx, b, w)
}

// createPlayground starts a conversation without a project in a new empty Git repository of its own,
// so the sandboxed shell may change any file in it. Permanent deletion of the conversation removes it.
func (e *Engine) createPlayground(ctx context.Context, b store.Beginning, w store.HumanWord) (store.Conversation, error) {
	if b.Task != "" {
		return store.Conversation{}, lang.Errorf("Task에 붙은 대화는 Task의 프로젝트에서 엽니다")
	}
	parent := config.PlaygroundDir(e.Profile)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return store.Conversation{}, err
	}
	dir, err := os.MkdirTemp(parent, time.Now().Format("20060102-150405-"))
	if err != nil {
		return store.Conversation{}, err
	}
	cmd, err := gitops.ProjectCommand(ctx, dir, "init", "--quiet")
	if err == nil {
		var out []byte
		if out, err = cmd.CombinedOutput(); err != nil {
			err = gitops.CommandError(cmd.Args[1:], err, out)
		}
	}
	var c store.Conversation
	if err == nil {
		b.Project = dir
		c, err = e.create(ctx, b, w)
	}
	if err != nil {
		if e := fileio.RemoveAll(dir); e != nil {
			err = errors.Join(err, lang.Errorf("플레이그라운드 폴더를 지우지 못함 (%s): %w", dir, e))
		}
	}
	return c, err
}

func (e *Engine) create(ctx context.Context, b store.Beginning, w store.HumanWord) (store.Conversation, error) {
	root, branch, err := e.resolveProject(ctx, b.Project)
	if err != nil {
		return store.Conversation{}, err
	}
	key, err := taskloop.ProjectKey(root)
	if err != nil {
		return store.Conversation{}, err
	}
	folder := filepath.Join(e.Home, "projects", key, "conversations")
	var apart *newWorktree
	if b.Apart != nil {
		if apart, err = e.planWorktree(ctx, root, branch, folder, *b.Apart); err != nil {
			return store.Conversation{}, err
		}
		b.Worktree = apart.take
	}
	b.Project = root
	c, err := e.begin(b, folder, branch, w, apart)
	if apart != nil {
		if left := apart.end(err == nil); left != nil {
			e.Report(lang.Textf("새 작업 사본을 만들며 쓴 폴더를 지우지 못함"), left)
		}
	}
	return c, err
}

func (e *Engine) begin(b store.Beginning, folder, branch string, w store.HumanWord, apart *newWorktree) (store.Conversation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return store.Conversation{}, err
	}
	drafts := e.newDrafts()
	var made []string
	c, err := e.Store.CreateConversation(b, folder, w, func(dir string) (err error) {
		if err = clearFolder(dir); err != nil {
			return err
		}
		if made, err = saveWord(dir, w, drafts); err == nil && apart != nil {
			err = apart.begin(dir)
		}
		return err
	})
	if err == nil {
		e.dropDraftFiles(drafts, w)
		e.startLocked(c, branch)
	} else if c.Dir != "" {
		err = errors.Join(err, discardWord(c.Dir, made))
	}
	return c, err
}

// Send stores a human word. A later word waits until the assistant's current turn ends.
func (e *Engine) Send(id, text, looking string, files []store.WordFile, later bool) error {
	w, err := prepareWord(text, looking, files)
	if err != nil {
		return err
	}
	if later {
		w.Delivery = "later"
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if e.chatModels != nil {
		if _, err := e.chatModels(c.Model); err != nil {
			return err
		}
	}
	drafts := filepath.Join(c.Dir, draftFolder)
	made, err := saveWord(c.Dir, w, drafts)
	if err != nil {
		return err
	}
	seq, err := e.Store.SendWord(id, w)
	if err != nil {
		return errors.Join(err, discardWord(c.Dir, made))
	}
	e.dropDraftFiles(drafts, w)
	if !later {
		if err := e.closeAskWithWords(id, seq); err != nil {
			return err
		}
	}
	e.wakeLocked(c)
	return nil
}

// Wake lets the conversation's session report a Task notice it has not answered.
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

// Retry goes on with a turn that ended in an error. A turn already going on again needs nothing.
func (e *Engine) Retry(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	if err == nil && c.Status == "error" {
		e.wakeLocked(c)
	}
	return err
}

// wakeLocked lets the conversation's session pick up a word or notice that may go now.
func (e *Engine) wakeLocked(c store.Conversation) {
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
	l := &live{progress: Progress{WorkingSince: time.Now().UTC()}, preparing: true, steps: map[string]*Step{}, step: &Step{}, askSlot: make(chan struct{}, 1), done: make(chan struct{}), Engine: e, c: c, mode: c.Mode, planning: c.Planning, model: c.Model, cancel: cancel, wake: make(chan struct{}, 1), interrupt: make(chan struct{}, 1), packing: e.packing[c.ID]}
	delete(e.packing, c.ID)
	e.active[c.ID] = l
	e.wg.Go(func() {
		defer close(l.done)
		err := l.run(ctx, branch)
		e.mu.Lock()
		defer e.mu.Unlock()
		if cause := context.Cause(ctx); errors.Is(cause, errSessionEnd) || errors.Is(cause, errSessionAnew) {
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
		}
	})
}

// ended records how the session ended. Callers hold the engine's lock.
func (l *live) ended(err error, anew bool) {
	over := l.ctx.Err() != nil || errors.Is(err, errSessionEnd)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() != nil && !l.idle {
		err = errConsoleOff
	}
	// A turn that failed can go on, and then hears of the leave it has not heard of.
	if failed := l.Store.EndLeave(l.c.ID, over); failed != nil {
		l.Report(lang.Textf("쓰지 않은 허락을 끝내지 못함"), failed)
	}
	if !over && !anew && l.turnEnded(false) {
		l.wg.Go(func() { l.left(l.ctx, l.c, l.touched()) })
	}
	l.pullAfter(l.c.ID, l.turnSeq, false)
	if (over || anew) && !errors.Is(err, errConsoleOff) {
		l.status("idle", "기다림")
	} else {
		l.status("error", l.language().Error(err), failureOf(err))
	}
}

func (l *live) wordsWait() bool {
	if !l.posted {
		return false
	}
	words, err := l.Store.PendingWords(l.c.ID)
	return err != nil || len(words) > 0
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
	l.mu.Lock()
	l.status("preparing", "준비 중")
	l.mu.Unlock()
	c, err := l.ensureFolder(ctx, l.c.ID)
	if err != nil {
		return err
	}
	l.c.Folder, l.c.Worktree = c.Folder, c.Worktree // It may be in another place than before.
	spec := session.Session{Role: "assistant", WorkDir: l.c.Folder, Worker: l.Worker, Profile: l.Profile, Transcript: filepath.Join(l.c.Dir, "transcript.jsonl"),
		Permit: l.permit, Interrupt: l.interrupt, Record: l.record, BeforeReceive: l.beforeReceive, BeginAssistantTurn: l.beginTurn, BeforeTurnEnd: l.unfinishedTodos, CompactAsked: l.compactAsked}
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
		s.Brief, s.Sections, s.LeftOut = first.text.String(), first.sections, first.leftOut
	}
	s.Compact = settings.Compact
	s.Tools.OpenExecutor = func() (session.Executor, error) { return worker, nil }
	s.Tools.Harness, s.Tools.Stall = l.tools(), settings.Stall
	if l.c.Side {
		s.Tools.Missing = l.notOnSide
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
