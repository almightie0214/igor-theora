package agentcli

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/fileio"
)

// CodexSession belongs to one transcript. Ephemeral threads cannot be loaded
// from disk. Only a live process can take the next turn without a replay.
type CodexSession struct{ proc *codexProcess }

type codexProcess struct {
	home, revision, dir, mode string
	readOnly                  bool
	idle                      atomic.Bool
	next                      chan Turn
	answer                    chan codex.Response
	stop                      chan struct{}
	cancel                    context.CancelFunc
	done                      chan struct{}
	once                      sync.Once
	last                      codex.Response
	err                       error
}

// Only for shutdown on logout. Never look up a thread by account for reuse.
var codexProcesses sync.Map

// CloseIdleCodex frees local idle leases before an exclusive logout attempt.
// Active turns and other processes keep their leases.
func CloseIdleCodex(home string) (err error) {
	codexProcesses.Range(func(key, _ any) bool {
		p := key.(*codexProcess)
		if p.home == home && p.idle.CompareAndSwap(true, false) {
			err = errors.Join(err, p.close())
		}
		return true
	})
	return err
}

func (p *codexProcess) close() error {
	p.once.Do(func() { close(p.stop) })
	<-p.done
	return p.err
}

func (session *CodexSession) Close() error {
	p := session.proc
	session.proc = nil
	if p == nil {
		return nil
	}
	return p.close()
}

func (p *codexProcess) claim(cmd Command, t Turn) bool {
	return t.Resume != "" && p.home == cmd.Home && p.dir == t.Dir && p.revision == cmd.Revision &&
		p.readOnly == t.Request.ReadOnly && p.mode == t.Request.PermissionMode && p.idle.CompareAndSwap(true, false)
}

func (session *CodexSession) run(ctx context.Context, cmd Command, t Turn) (codex.Response, error) {
	if err := ctx.Err(); err != nil {
		return codex.Response{}, err
	}
	p := session.proc
	if p != nil && !p.claim(cmd, t) {
		if err := session.Close(); err != nil {
			return codex.Response{}, err
		}
		p = nil
	}
	if p != nil {
		select {
		case p.next <- t:
		case <-p.done:
			if err := session.Close(); err != nil {
				return codex.Response{}, err
			}
			p = nil
		}
	}
	if p == nil {
		p = &codexProcess{home: cmd.Home, revision: cmd.Revision, dir: t.Dir, readOnly: t.Request.ReadOnly, mode: t.Request.PermissionMode,
			next: make(chan Turn), answer: make(chan codex.Response), stop: make(chan struct{}), done: make(chan struct{})}
		session.proc = p
		life, cancel := context.WithCancel(context.Background())
		p.cancel = cancel
		codexProcesses.Store(p, struct{}{})
		go p.serve(life, cmd, t)
	}
	select {
	case resp := <-p.answer:
		return resp, nil
	case <-p.done:
		session.proc = nil
		return p.last, p.err
	case <-ctx.Done():
		p.cancel()
		err := session.Close()
		return p.last, errors.Join(ctx.Err(), err)
	}
}

func (p *codexProcess) serve(life context.Context, cmd Command, first Turn) {
	defer close(p.done)
	defer codexProcesses.Delete(p)
	defer p.cancel()
	// The outer account lease covers the current request, not the idle server.
	unlock, err := fileio.LockFile(life, cmd.Home+".used", false)
	if err != nil {
		p.err = err
		return
	}
	defer func() { p.err = errors.Join(p.err, unlock()) }()
	p.err = cmd.codexServer(life, first.Stall, func(c *client) error {
		if _, err := c.codexAccount(); err != nil {
			return err
		}
		t := first
		first = Turn{}
		for {
			resp, err := c.codex.exchange(t)
			if err != nil {
				p.last = resp
				return err
			}
			c.busy.Store(true)
			p.idle.Store(true)
			select {
			case p.answer <- resp:
			case <-life.Done():
				p.last = resp
				return life.Err()
			}
			t, resp = Turn{}, codex.Response{}
			select {
			case t = <-p.next:
				c.busy.Store(false)
			case <-p.stop:
				return nil
			case <-time.After(2 * time.Minute):
				return nil
			case <-c.alive.Done():
				return nil
			}
		}
	})
}

func (s *codexStream) exchange(t Turn) (codex.Response, error) {
	var tier any
	if t.Request.ServiceTier != "" && t.Request.ServiceTier != "default" {
		tier = t.Request.ServiceTier
	}
	*s = codexStream{client: s.client, thread: s.thread, resumed: s.thread != "", calls: make(map[string]bool)}
	s.turn = &t
	defer func() {
		s.turn = nil
		s.resp = codex.Response{}
		s.text.Reset()
		s.said, s.split = "", false
		s.interrupt.Store(nil)
	}()
	if !s.resumed {
		if err := s.openThread(t, tier); err != nil {
			return s.resp, err
		}
	}
	return s.run(tier)
}
