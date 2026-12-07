// Package conversation connects a persistent human conversation to a tool-using session.
package conversation

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

//go:embed assistant.md
var contract string

type Options struct {
	Home, Worker             string
	Store                    *store.Store
	Assistant, Reader, Judge session.Provider
	ProviderError            error
	Delta                    func(id string, d codex.StreamEvent)
	TaskStatus               func(context.Context, string) (string, error)
	RunTask, StopTask        func(string) error
}

type Engine struct {
	Options
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	active   map[string]*live
	wg       sync.WaitGroup
	settings sync.Mutex
	rules    *permission.Rules
	projects sync.Mutex
	heads    map[string]string
}
type live struct {
	*Engine
	c                store.Conversation
	wake, interrupt  chan struct{}
	mu               sync.Mutex
	pending          *Pending
	answer           chan string
	stream           strings.Builder
	cancel           context.CancelCauseFunc
	lastCall         codex.Item
	approvedTask     *taskArgs
	mode             string
	posted, received int
	noticeThrough    int64
}

func New(ctx context.Context, options Options) *Engine {
	ctx, cancel := context.WithCancel(ctx)
	return &Engine{Options: options, ctx: ctx, cancel: cancel, active: make(map[string]*live), heads: make(map[string]string)}
}
func (e *Engine) Close() {
	e.mu.Lock()
	e.cancel()
	e.mu.Unlock()
	e.wg.Wait()
}

// Create starts a conversation in mode, or in the saved default when mode is empty.
func (e *Engine) Create(ctx context.Context, repo, task, mode, text string, images []codex.Image) (store.Conversation, error) {
	w, err := prepareWord(text, images)
	if err != nil {
		return store.Conversation{}, err
	}
	root, branch, err := e.repository(ctx, repo)
	if err != nil {
		return store.Conversation{}, err
	}
	key, err := taskloop.ProjectKey(root)
	if err != nil {
		return store.Conversation{}, err
	}
	if mode == "" {
		mode, err = e.defaultMode()
	} else if !permission.ValidMode(mode) {
		err = errors.New("알 수 없는 권한 모드")
	} else {
		err = e.SetDefaultMode(mode)
	}
	if err != nil {
		return store.Conversation{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return store.Conversation{}, err
	}
	c, err := e.Store.CreateConversation(root, task, filepath.Join(e.Home, "projects", key, "conversations"), mode, w, func(dir string) error { return saveImages(dir, w.Images, images) })
	if err == nil {
		e.startLocked(c, branch)
	} else if c.Dir != "" {
		discardImages(c.Dir, w.Images)
	}
	return c, err
}
func (e *Engine) Send(id, text string, images []codex.Image) error {
	w, err := prepareWord(text, images)
	if err != nil {
		return err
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
	if err = saveImages(c.Dir, w.Images, images); err != nil {
		return err
	}
	seq, err := e.Store.AddHumanWord(id, w)
	if err != nil {
		discardImages(c.Dir, w.Images)
		return err
	}
	if l := e.active[id]; l != nil {
		l.posted = seq
		select {
		case l.wake <- struct{}{}:
		default:
		}
	} else {
		e.startLocked(c, "")
	}
	return nil
}

func (e *Engine) startLocked(c store.Conversation, branch string) {
	ctx, cancel := context.WithCancelCause(e.ctx)
	l := &live{Engine: e, c: c, mode: c.Mode, cancel: cancel, wake: make(chan struct{}, 1), interrupt: make(chan struct{}, 1)}
	e.active[c.ID] = l
	e.wg.Go(func() {
		err := l.run(ctx, branch)
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.ctx.Err() != nil {
			l.status("idle", "기다림")
		} else if err != nil {
			l.status("error", firstLine(err.Error()))
		}
		delete(e.active, c.ID)
		cancel(nil)
		if e.ctx.Err() == nil && l.posted > l.received {
			c.Mode = l.mode
			e.startLocked(c, "")
		}
	})
}
func firstLine(s string) string {
	v, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(v)
}
func (l *live) status(state, summary string) {
	if err := l.Store.ConversationEvent(l.c.ID, state, "status", summary); err != nil {
		l.cancel(err)
	}
}

func (l *live) run(ctx context.Context, branch string) error {
	l.status("working", "일하는 중")
	if l.ProviderError != nil {
		return l.ProviderError
	}
	if l.Assistant == nil {
		return errors.New("provider: roles.assistant 설정 없음")
	}
	path := filepath.Join(l.c.Dir, "transcript.jsonl")
	seq, notice, err := session.Delivered(ctx, path)
	l.received, l.noticeThrough = seq, notice
	resume := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	worker, err := sandbox.StartHost(ctx, l.Worker, l.c.Repo, filepath.Join(l.c.Dir, "workers", time.Now().UTC().Format("20060102T150405.000000000")))
	if err != nil {
		return err
	}
	defer worker.Close()
	spec, err := l.spec(ctx, branch, path, resume, worker)
	if err != nil {
		return err
	}
	life := ctx
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	words, err := l.messages(seq)
	if err != nil {
		return err
	}
	inbox := make(chan session.Message, max(1, len(words)))
	for _, m := range words {
		inbox <- m
		seq = m.Seq
	}
	spec.Inbox = inbox
	done := make(chan struct{})
	go func() { defer close(done); l.feed(ctx, inbox, seq) }()
	result, err := session.Run(ctx, spec)
	stop()
	<-done
	if cause := context.Cause(life); cause != nil {
		return cause
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("대화 종료: %s", result.Reason)
}

func (l *live) spec(ctx context.Context, branch, path string, resume bool, worker *sandbox.Worker) (session.Session, error) {
	s := session.Session{Provider: l.Assistant, Contract: contract, Role: "assistant", Resume: resume, Transcript: path, Permit: l.permit, Interrupt: l.interrupt, Record: l.record, BeforeReceive: l.beforeReceive}
	var err error
	if resume {
		s.IndexedThrough, err = l.Store.LastAssistantOffset(l.c.ID)
		if err != nil {
			return s, err
		}
	}
	if !resume {
		if branch == "" {
			_, branch, err = l.repository(ctx, l.c.Repo)
			if err != nil {
				return s, err
			}
		}
		s.Brief, s.AgentsMD, s.ClaudeMD, err = l.firstInput(branch)
		if err != nil {
			return s, err
		}
	}
	s.Compact, err = config.CompactionPercent(l.Home)
	if err != nil {
		return s, err
	}
	stall, err := config.NoProgressLimit(l.Home, sandbox.DefaultStall)
	if err != nil {
		return s, err
	}
	servers, warnings := config.LoadMCP()
	for name, msg := range warnings {
		s.Brief += "\nMCP " + name + ": " + msg
	}
	s.Tools = session.Tools{Executor: worker, Harness: l.tools(), MCP: servers, Stall: stall}
	if l.Reader != nil {
		s.Tools.ExternalMCP = l.externalMCP
	}
	return s, nil
}
func (l *live) messages(seq int) ([]session.Message, error) {
	words, err := l.Store.HumanWords(l.c.ID, seq)
	if err != nil {
		return nil, err
	}
	var result []session.Message
	for _, w := range words {
		m := session.Message{From: "human", Text: w.Body, Seq: w.Seq}
		for _, name := range w.Images {
			img, err := readImage(l.c.Dir, name)
			if err != nil {
				return nil, err
			}
			m.Images = append(m.Images, img)
		}
		result = append(result, m)
	}
	return result, nil
}
func (l *live) feed(ctx context.Context, inbox chan<- session.Message, seq int) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
		}
		messages, err := l.messages(seq)
		if err != nil {
			l.cancel(err)
			return
		}
		for _, m := range messages {
			select {
			case <-ctx.Done():
				return
			case inbox <- m:
				seq = m.Seq
			}
		}
	}
}
func (l *live) beforeReceive() ([]session.Message, error) {
	notices, err := l.Store.Notices(l.c.ID, l.noticeThrough)
	var result []session.Message
	for _, v := range notices {
		result = append(result, session.Message{From: "harness", Text: v.Text, Seq: int(v.ID)})
		l.noticeThrough = v.ID
	}
	return result, err
}
