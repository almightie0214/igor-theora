// Package conversation connects a persistent human conversation to a tool-using session.
package conversation

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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
	CleanupChanged   func()
	TaskStatus       func(context.Context, string) (string, error)
	RunTask          func(context.Context, string) error
	StopTask         func(id string) error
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
	archiving               map[string]bool // under mu; true means a wake arrived during the archive
	wg                      sync.WaitGroup
	settings                sync.Mutex
	rules                   *permission.Rules
	projects                sync.Mutex
	heads                   map[string]string
	blocked                 error
	foldersReady, swept     chan struct{}
	boxMu                   sync.Mutex
	boxes                   map[string]int      // open conversation sandboxes per write or create root
	marks                   map[string][]string // Git placeholders kept while a repository has sandboxes
	// stats keeps one *snapshot.StatCache per project for the change view's work tree
	// scans; it lives with the engine and holds a size, time and ID per file.
	stats          sync.Map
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
	idleSeconds atomic.Int64
	jobSeq      atomic.Uint64 // numbers background commands across sessions
}
type live struct {
	turnSeq      int
	turnTexts    []string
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
	progress        Progress
	turn            Spent // what the turn took so far
	pausedAt        time.Time
	cancel          context.CancelCauseFunc
	approvedTask    *taskArgs
	mode            string
	model           config.ChatTarget // guarded by Engine.mu
	posted          bool
	noticeThrough   int64
	// idle: the session waits for a human word. stopped: the human stopped the last turn,
	// so words held for its end stay held. taken: words that go with the next model call.
	preparing     bool
	idle, stopped bool
	taken         []session.Message

	exec *executor // published and retired under live.mu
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
	if config.IsPlayground(e.Profile, l.c.Repo) {
		advice += "\n" + playgroundAdvice
	}
	s.Contract = contract + "\n" + advice
	s.Tools.ExternalMCP = nil
	if l.reader != nil {
		s.Tools.ExternalMCP = l.externalMCP
	}
	return nil
}

func New(ctx context.Context, options Options) (*Engine, error) {
	seconds, err := options.Store.SandboxIdleSeconds()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	e := &Engine{Options: options, ctx: ctx, cancel: cancel, active: make(map[string]*live), heads: make(map[string]string), boxes: make(map[string]int), marks: make(map[string][]string),
		terms: terminals{tabs: map[string][]*TerminalTab{}, last: map[string]int{}, run: rand.Text()}}
	e.foldersReady, e.swept = make(chan struct{}), make(chan struct{})
	e.pendingCleanup = make(map[string]error)
	e.activeRecords = make(map[string]*shellBox)
	e.retained = make(map[string]*repoGrants)
	e.archiving = make(map[string]bool)
	e.staleFolders = make(map[string]bool)
	e.idleSeconds.Store(seconds)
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

// Create starts a conversation in mode, or inherits the last conversation's mode.
func (e *Engine) Create(ctx context.Context, repo, task, mode string, model config.ChatTarget, text string, files []store.WordFile) (store.Conversation, error) {
	w, err := prepareWord(text, files)
	if err != nil {
		return store.Conversation{}, err
	}
	if mode != "" && !permission.ValidMode(mode) {
		return store.Conversation{}, lang.Errorf("알 수 없는 권한 모드")
	}
	if strings.TrimSpace(repo) == "" {
		return e.createPlayground(ctx, task, mode, model, w)
	}
	return e.create(ctx, repo, task, mode, model, w)
}

// createPlayground starts a conversation without a project in a new empty Git repository of its own,
// so the sandboxed shell may change any file in it. Permanent deletion of the conversation removes it.
func (e *Engine) createPlayground(ctx context.Context, task, mode string, model config.ChatTarget, w store.HumanWord) (store.Conversation, error) {
	if task != "" {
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
		c, err = e.create(ctx, dir, task, mode, model, w)
	}
	if err != nil {
		if e := fileio.RemoveAll(dir); e != nil {
			err = errors.Join(err, lang.Errorf("플레이그라운드 폴더를 지우지 못함 (%s): %w", dir, e))
		}
	}
	return c, err
}

func (e *Engine) create(ctx context.Context, repo, task, mode string, model config.ChatTarget, w store.HumanWord) (store.Conversation, error) {
	root, branch, err := e.resolveProject(ctx, repo)
	if err != nil {
		return store.Conversation{}, err
	}
	key, err := taskloop.ProjectKey(root)
	if err != nil {
		return store.Conversation{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return store.Conversation{}, err
	}
	drafts := e.newDrafts()
	var made []string
	c, err := e.Store.CreateConversation(root, task, filepath.Join(e.Home, "projects", key, "conversations"), mode, model, w, func(dir string) (err error) {
		made, err = saveWord(dir, w, drafts)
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
func (e *Engine) Send(id, text string, files []store.WordFile, later bool) error {
	w, err := prepareWord(text, files)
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
	seq, err := e.Store.AddHumanWord(id, w)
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

// SetDelivery changes when a waiting word goes, or withdraws it.
func (e *Engine) SetDelivery(id string, seq int, delivery string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return err
	}
	if err := e.Store.SetWordDelivery(id, seq, delivery); err != nil || delivery != "now" {
		return err
	}
	if err := e.closeAskWithWords(id, seq); err != nil {
		return err
	}
	c, err := e.Store.Conversation(id)
	if err == nil {
		e.wakeLocked(c)
	}
	return err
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

// wakeLocked lets the conversation's session pick up a word or notice that may go now.
func (e *Engine) wakeLocked(c store.Conversation) {
	if _, busy := e.archiving[c.ID]; busy {
		e.archiving[c.ID] = true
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
	l := &live{progress: Progress{WorkingSince: time.Now().UTC()}, preparing: true, steps: map[string]*Step{}, step: &Step{}, askSlot: make(chan struct{}, 1), done: make(chan struct{}), Engine: e, c: c, mode: c.Mode, model: c.Model, cancel: cancel, wake: make(chan struct{}, 1), interrupt: make(chan struct{}, 1)}
	e.active[c.ID] = l
	e.wg.Go(func() {
		defer close(l.done)
		err := l.run(ctx, branch)
		e.mu.Lock()
		defer e.mu.Unlock()
		if errors.Is(context.Cause(ctx), errSessionEnd) {
			err = errSessionEnd
		}
		if e.ctx.Err() != nil || errors.Is(err, errSessionEnd) {
			l.status("idle", "기다림")
		} else if err != nil {
			l.mu.Lock()
			l.turnEnded(false)
			l.mu.Unlock()
			l.status("error", e.language().Error(err))
		}
		delete(e.active, c.ID)
		cancel(nil)
		if e.ctx.Err() != nil || !l.posted || errors.Is(err, errSessionEnd) {
			return
		}
		// A word sent to a session that then ended is answered by a new one.
		if words, err := e.Store.PendingWords(c.ID); err != nil || len(words) > 0 {
			c.Mode, c.Model = l.mode, l.model
			e.wakeLocked(c)
		}
	})
}

func (l *live) status(state, summary string) {
	if err := l.Store.ConversationEvent(l.c.ID, state, "status", summary); err != nil {
		l.cancel(err)
	}
}

func (l *live) run(ctx context.Context, branch string) error {
	l.status("preparing", "준비 중")
	spec := session.Session{Role: "assistant", WorkDir: l.c.Repo, Worker: l.Worker, Profile: l.Profile, Transcript: filepath.Join(l.c.Dir, "transcript.jsonl"),
		Permit: l.permit, BeforeNativeChange: l.backupTurn, Interrupt: l.interrupt, Record: l.record, BeforeReceive: l.beforeReceive, BeginAssistantTurn: l.beginTurn, BeforeTurnEnd: l.unfinishedTodos}
	if err := l.beginTurn(&spec); err != nil {
		return err
	}
	seq, notice, err := session.Delivered(ctx, spec.Transcript)
	l.noticeThrough = notice
	// Until a new word arrives, a turn the harness starts continues the last human turn.
	if len(seq) > 0 {
		l.turnSeq = seq[len(seq)-1]
	}
	spec.Resume = err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Words are taken before the transcript is written; a crash between the two returns them.
	if err := l.Store.ReturnWords(l.c.ID, seq); err != nil {
		return err
	}
	settings, err := config.ReadSettings(l.Home, sandbox.DefaultStall)
	if err != nil {
		return err
	}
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
	inbox := make(chan session.Message)
	spec.Inbox = inbox
	done := make(chan struct{})
	go func() { defer close(done); l.feed(ctx, inbox) }()
	result, err := session.Run(ctx, spec)
	stop()
	<-done
	if cause := context.Cause(life); cause != nil {
		return cause
	}
	if err != nil {
		return err
	}
	return lang.Errorf("대화 종료: %s", result.Reason)
}

func (l *live) configure(ctx context.Context, branch string, worker *executor, s *session.Session, settings config.Settings) error {
	var err error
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
			_, branch, err = l.resolveProject(ctx, l.c.Repo)
			if err != nil {
				return err
			}
		}
		s.Brief, s.AgentsMD, s.ClaudeMD, err = l.firstInput(branch)
		if err != nil {
			return err
		}
	}
	s.Compact = settings.Compact
	if !s.Resume {
		s.Brief += l.pluginInput(ctx, worker, settings.Stall)
	}
	servers, warnings := config.LoadMCP(l.Profile)
	for name, problem := range warnings {
		s.Brief += "\nMCP " + name + ": " + problem.Error()
	}
	s.Tools.OpenExecutor = func() (session.Executor, error) { return worker, nil }
	s.Tools.Harness, s.Tools.MCP, s.Tools.Stall = l.tools(), servers, settings.Stall
	return nil
}
func (l *live) take(all bool) ([]session.Message, error) {
	words, err := l.Store.TakeWords(l.c.ID, all)
	if err != nil {
		return nil, err
	}
	var result []session.Message
	for _, w := range words {
		m := session.Message{From: "human", Instruction: true, Text: w.Body, Seq: w.Seq}
		for _, name := range w.Images {
			img, err := readImage(l.c.Dir, name)
			if err != nil {
				return nil, err
			}
			m.Images = append(m.Images, img)
		}
		for _, f := range w.Files {
			file, pictures, err := wordFile(l.c.Dir, f)
			if err != nil {
				return nil, err
			}
			m.Files, m.Images = append(m.Files, file), append(m.Images, pictures...)
		}
		result = append(result, m)
	}
	return result, nil
}

// feed wakes an idle session with the first waiting word, or with a Task's landing or stop
// notice when no word waits. The rest go with that turn's first model call. During a turn words are taken just before each model call, so a
// change made while a word waits always applies.
func (l *live) feed(ctx context.Context, inbox chan<- session.Message) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}
		l.mu.Lock()
		var messages []session.Message
		var err error
		if l.idle {
			messages, err = l.take(!l.stopped)
		}
		if l.idle && len(messages) == 0 && err == nil {
			messages, err = l.taskReport()
		}
		if len(messages) > 0 {
			l.idle, l.stopped, l.taken = false, false, messages[1:]
			l.progress.WorkingSince = time.Now().UTC()
			if l.pending != nil {
				l.pausedAt = time.Now()
			}
		}
		l.mu.Unlock()
		if err != nil {
			l.cancel(err)
			return
		}
		if len(messages) == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case inbox <- messages[0]:
		}
	}
}

// unfinishedTodos holds a reply open once when it would end with the to-do list unfinished: the harness cannot tell
// what is done, so the assistant settles the list. Items that truly remain stay, and the reply says why.
func (l *live) unfinishedTodos() (string, error) {
	todos, err := l.Store.Todos(l.c.ID)
	if err != nil {
		return "", err
	}
	var open []string
	for _, t := range todos {
		if t.Status != "done" {
			open = append(open, "- "+t.Body+" ("+t.Status+")")
		}
	}
	if len(open) == 0 {
		return "", nil
	}
	return fmt.Sprintf("할 일 %d개가 끝나지 않은 채 응답이 끝나려 한다.\n%s\n끝난 항목은 todo 도구로 done으로 바꾼다. 아직 남은 일이면 그대로 두고 남은 이유를 사람에게 한 줄로 알린다. 앞에서 한 답을 되풀이하지 않는다.", len(open), strings.Join(open, "\n")), nil
}

func (l *live) beforeReceive() ([]session.Message, error) {
	l.mu.Lock()
	result := l.taken
	l.taken = nil
	l.mu.Unlock()
	now, err := l.take(false)
	if err != nil {
		return nil, err
	}
	result = append(result, now...)
	l.mu.Lock()
	defer l.mu.Unlock()
	notices, err := l.notices()
	return append(result, notices...), err
}

// notices takes the harness notices the session has not received yet. Callers hold l.mu.
func (l *live) notices() ([]session.Message, error) {
	notices, err := l.Store.Notices(l.c.ID, l.noticeThrough)
	var result []session.Message
	for _, v := range notices {
		result = append(result, session.Message{From: "harness", Text: v.Text, Seq: int(v.ID)})
		l.noticeThrough = v.ID
	}
	return result, err
}

// taskReport starts a turn without a human word when a commissioned Task has landed or
// stopped, so the assistant reports the result as soon as it is known. Callers hold l.mu.
func (l *live) taskReport() ([]session.Message, error) {
	due, err := l.Store.TaskNoticeAfter(l.c.ID, l.noticeThrough)
	if err != nil || !due {
		return nil, err
	}
	messages, err := l.notices()
	if len(messages) > 0 {
		l.turnTexts = []string{}
		for _, m := range messages {
			l.turnTexts = append(l.turnTexts, m.Text)
		}
	}
	return messages, err
}

func (e *Engine) Interrupt(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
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
