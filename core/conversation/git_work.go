package conversation

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

const (
	hookOutput  = 64 << 10        // of the end of what Git and its hooks print
	remoteStall = 5 * time.Minute // without a byte read or written by a Git that reaches a remote, or by its hooks
)

// gitKind is what the Git of a person does in a folder for as long as hooks, a remote or many files take.
type gitKind struct {
	busy  error // for what else the person asks for meanwhile
	stays error // for a worktree that is to be cleared
	seen  bool  // a person sees its last line and may stop it
}

var (
	committing = &gitKind{inUse{lang.Errorf("커밋하는 중입니다. 끝난 뒤에 다시 누르세요")}, inUse{lang.Errorf("커밋하는 중이라 작업 사본을 치울 수 없습니다")}, true}
	pushing    = &gitKind{inUse{lang.Errorf("올리는 중입니다. 끝난 뒤에 다시 누르세요")}, inUse{lang.Errorf("올리는 중이라 작업 사본을 치울 수 없습니다")}, true}
	receiving  = &gitKind{inUse{lang.Errorf("원격에서 받는 중입니다. 끝난 뒤에 다시 누르세요")}, inUse{lang.Errorf("원격에서 받는 중이라 작업 사본을 치울 수 없습니다")}, false}
	clearing   = &gitKind{inUse{lang.Errorf("작업 사본을 치우는 중입니다. 끝난 뒤에 다시 누르세요")}, inUse{lang.Errorf("작업 사본을 이미 치우는 중입니다")}, false}
)

// inUse is why something has to wait until the Git of a person is done in a folder.
type inUse struct{ error }

func (e inUse) Unwrap() error { return e.error }

// InUse tells whether something was refused only for now, because the Git of a person is at work in the folder.
func InUse(err error) bool {
	_, is := errors.AsType[inUse](err)
	return is
}

// gitWorks holds what goes on in each repository, by its folder as repository names it, and why the last commit or push
// failed. One goes on at a time, for each changes or reads what the others do.
type gitWorks struct {
	mu     sync.Mutex
	runs   map[string]*gitWork
	failed map[string]gitFailure
}

// gitFailure is why a commit or a push did not go through. A new one begins without it.
type gitFailure struct {
	commit string
	push   *unsentPush
}

// gitWork goes on when nobody waits for it.
type gitWork struct {
	kind *gitKind
	stop context.CancelFunc
	done chan struct{}
	say  func(line string)

	mu     sync.Mutex
	output []byte
	line   string
}

func (g *gitWorks) forgetPush(x projectIndex) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if failed, ok := g.failed[x.repository()]; ok {
		failed.push = nil
		g.failed[x.repository()] = failed
	}
}

// repository names the repository the same however its folder was written.
func (x projectIndex) repository() string { return fileio.NormalizedPath(x.top) }

func (g *gitWorks) begin(x projectIndex, w *gitWork) error {
	top := x.repository()
	g.mu.Lock()
	defer g.mu.Unlock()
	if on := g.runs[top]; on != nil {
		if w.kind == clearing {
			return on.kind.stays
		}
		return on.kind.busy
	}
	if g.runs == nil {
		g.runs, g.failed = map[string]*gitWork{}, map[string]gitFailure{}
	}
	g.runs[top] = w
	if w.kind.seen {
		delete(g.failed, top)
	}
	return nil
}

func (g *gitWorks) finish(x projectIndex, failed gitFailure) {
	top := x.repository()
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.runs, top)
	if failed != (gitFailure{}) {
		g.failed[top] = failed
	}
}

// free refuses what would change the files under a commit, or what a push or a clearing works with.
func (g *gitWorks) free(x projectIndex) error {
	if on := g.under(x); on != nil {
		return on.kind.busy
	}
	return nil
}

func (g *gitWorks) under(x projectIndex) *gitWork {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs[x.repository()]
}

// GitState is what the screens of a folder show of a commit or push in it.
type GitState struct {
	// Running is the last line that the one under way printed.
	Running *string `json:"running,omitempty"`
	Pushing bool    `json:"pushing,omitempty"` // it is a push
	Failed  string  `json:"failed,omitempty"`  // what the last commit said that did not go through
}

func (g *gitWorks) state(x projectIndex) GitState {
	if on := g.under(x); on != nil {
		if !on.kind.seen {
			return GitState{}
		}
		on.mu.Lock()
		defer on.mu.Unlock()
		return GitState{Running: new(on.line), Pushing: on.kind == pushing}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return GitState{Failed: g.failed[x.repository()].commit}
}

// unsent is why the last push did not go through. What is committed since may have changed that.
func (g *gitWorks) unsent(x projectIndex, out *Outgoing) *Refusal {
	g.mu.Lock()
	defer g.mu.Unlock()
	if last := g.failed[x.repository()].push; last != nil && last.branch == out.Branch && last.commit == out.Commit {
		return last.why
	}
	return nil
}

// Write keeps the end of what Git and the hooks print and tells its last line.
func (w *gitWork) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.output = append(w.output, p...)
	w.output = w.output[max(0, len(w.output)-hookOutput):]
	text := strings.TrimSpace(printed(w.output[max(0, len(w.output)-1<<10):]))
	line, was := store.Line(text[strings.LastIndexAny(text, "\r\n")+1:], 140), w.line
	w.line = line
	w.mu.Unlock()
	if line != was {
		w.say(line)
	}
	return len(p), nil
}

// said is what Git and its hooks printed, once they have ended.
func (w *gitWork) said() string { return strings.TrimSpace(printed(w.output)) }

// run runs a Git that reaches a remote or runs hooks, and ends all that these leave behind.
func (w *gitWork) run(ctx context.Context, cmd *exec.Cmd) error {
	w.output, cmd.Stdout, cmd.Stderr = nil, w, w
	done, err := sandbox.StartManaged(ctx, cmd, remoteStall, nil, hookTidy)
	if err != nil {
		return err
	}
	exit := <-done
	return errors.Join(exit.Err, exit.Cleanup)
}

// printed is what a program wrote without the colours and the marks of a terminal.
func printed(data []byte) string {
	return strings.ToValidUTF8(terminalEscape.ReplaceAllString(strings.ReplaceAll(string(data), "\r\n", "\n"), ""), "�")
}

// carryOut runs what a person asked of Git in a folder and waits for it no longer than ctx. It goes on after that.
func (e *Engine) carryOut(ctx context.Context, x projectIndex, folder string, kind *gitKind, do func(context.Context, *gitWork) (gitFailure, error)) error {
	life, stop := context.WithCancel(e.ctx)
	w := &gitWork{kind: kind, stop: stop, done: make(chan struct{}), say: func(line string) {
		if kind.seen {
			e.GitLine(folder, line)
		}
	}}
	if err := e.git.begin(x, w); err != nil {
		stop()
		return err
	}
	var err error
	e.wg.Go(func() {
		defer stop()
		var failed gitFailure
		failed, err = do(life, w)
		e.git.finish(x, failed)
		close(w.done)
		e.FilesChanged(folder)
	})
	e.FilesChanged(folder)
	select {
	case <-w.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// stopGit ends what a person sees going on in a folder, if it is that.
func (e *Engine) stopGit(x projectIndex, kind *gitKind) {
	if w := e.git.under(x); w != nil && w.kind == kind {
		w.stop()
		<-w.done
	}
}
