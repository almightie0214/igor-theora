package conversation

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

const boxed = 1 << 62 // marks a background command that runs in the sandbox

type boxStartup struct {
	ready  chan struct{}
	worker *sandbox.Worker
	dir    string
	err    error
}

// Each tool call selects its worker only after permission succeeds.
type executor struct {
	*sandbox.Worker
	l             *live
	life          context.Context
	callCtx       context.Context
	selected, box *sandbox.Worker
	start         *boxStartup // guarded by live.mu; result is published by closing ready
	network       sandbox.NetworkMemory
	nextBoxID     uint64
	boxJobs       map[uint64]uint64
}

func (x *executor) prepareBoxLocked() *boxStartup {
	if x.start == nil {
		start := &boxStartup{ready: make(chan struct{})}
		x.start = start
		go func() {
			start.err = x.openBox(start)
			close(start.ready)
		}()
	}
	return x.start
}

func (x *executor) selectWorker(ctx context.Context, mode string, host bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if mode == "full" {
		x.closeBox(false)
	}
	if mode == "full" || host {
		x.selected = x.Worker
		return nil
	}
	if x.box == nil {
		x.l.mu.Lock()
		start := x.prepareBoxLocked()
		x.l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-start.ready:
		}
		if start.err != nil {
			x.l.mu.Lock()
			x.start = nil
			x.l.mu.Unlock()
			return fmt.Errorf("샌드박스를 띄우지 못함: %w", start.err)
		}
		x.box = start.worker
		x.boxJobs = make(map[uint64]uint64)
	}
	x.selected = x.box
	return nil
}

func (x *executor) openBox(start *boxStartup) (err error) {
	l := x.l
	if err := fileio.EnsurePrivateDirectory(filepath.Join(l.Home, "archive")); err != nil {
		return err
	}
	l.settings.Lock()
	rules, err := l.loadRules()
	var denyRead, denyWrite []string
	if err == nil {
		denyRead, denyWrite, err = rules.SandboxPaths(l.c.Repo)
	}
	l.settings.Unlock()
	if err != nil {
		return err
	}
	parent := filepath.Join(l.Home, "sandbox")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(parent, l.c.ID+"-")
	if err != nil {
		return err
	}
	l.holdRepo(l.c.Repo)
	defer func() {
		if err != nil {
			err = errors.Join(err, l.dropBox(context.WithoutCancel(x.life), l.c.Repo, dir))
		}
	}()
	env := sandbox.Env{State: filepath.Join(dir, "state"), Cache: filepath.Join(dir, "cache"), Profile: l.Profile}
	for _, d := range []string{env.State, env.Cache} {
		if err := os.Mkdir(d, 0700); err != nil {
			return err
		}
	}
	// Only add denials inside a writable root. On Windows srt may create
	// placeholders for absent denyWrite entries, including outside that root.
	if rel, err := filepath.Rel(l.c.Repo, l.Home); err == nil && filepath.IsLocal(rel) {
		entries, err := os.ReadDir(l.Home)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Name() != "sandbox" {
				denyWrite = append(denyWrite, filepath.Join(l.Home, entry.Name()))
			}
		}
	}
	policy := sandbox.Policy{Network: x.decideNetwork, AllowWrite: []string{l.c.Repo, dir}, DenyRead: denyRead, DenyWrite: denyWrite}
	box, err := sandbox.Start(x.life, l.Worker, l.c.Repo, policy, env)
	if err != nil {
		return err
	}
	start.worker, start.dir = box, dir
	return nil
}

// Between tool calls and turns only full mode retires the sandbox. Session
// shutdown also detaches the executor so a concurrent mode change cannot reopen it.
func (x *executor) closeBox(ending bool) {
	l := x.l
	l.mu.Lock()
	if !ending && l.mode != "full" {
		l.mu.Unlock()
		return
	}
	if ending {
		l.exec = nil
	}
	start := x.start
	x.start = nil
	l.mu.Unlock()
	if start != nil {
		<-start.ready
		if start.worker != nil {
			l.leftover(errors.Join(start.worker.Close(), l.dropBox(context.WithoutCancel(x.life), l.c.Repo, start.dir)))
		}
	}
	x.box, x.boxJobs = nil, nil
}

func (e *Engine) holdRepo(repo string) {
	e.boxMu.Lock()
	e.boxes[repo]++
	e.boxMu.Unlock()
}

// dropBox removes a closed sandbox's folder and write grants. The repository's grant
// goes with the last sandbox on it, so another conversation's sandbox keeps writing.
// ponytail: counted in this console only; a second console on the same repository can lose its grant.
func (e *Engine) dropBox(ctx context.Context, repo, dir string) error {
	e.boxMu.Lock()
	defer e.boxMu.Unlock()
	err := errors.Join(sandbox.Forget(ctx, dir), fileio.RemoveAll(dir))
	if e.boxes[repo]--; e.boxes[repo] > 0 {
		return err
	}
	delete(e.boxes, repo)
	return errors.Join(err, sandbox.Forget(ctx, repo))
}

func (x *executor) WriteFile(path string, data []byte) error {
	return x.writeTurnFile(path, func(dest string) error { return x.selected.WriteFile(dest, data) })
}

func (x *executor) Edit(path, old, replacement string) error {
	return x.writeTurnFile(path, func(dest string) error { return x.selected.Edit(dest, old, replacement) })
}

func (x *executor) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, bool, error) {
	if err := x.l.backupTurn(ctx); err != nil {
		return sandbox.Result{}, false, err
	}
	res, done, err := x.selected.Run(ctx, c)
	if x.selected != x.Worker {
		x.addBoxNote(&res)
	}
	return res, done, err
}

// Tool results are delivered serially. Only the first sandbox result carries
// the session's profile notice; per-command network denials stay on the result.
func (x *executor) addBoxNote(res *sandbox.Result) {
	if x.box.Note != "" {
		res.Note = strings.TrimSpace(res.Note + "\n" + x.box.Note)
		x.box.Note = ""
	}
}

func (x *executor) Background(c sandbox.Command) (uint64, error) {
	if err := x.l.backupTurn(x.callCtx); err != nil {
		return 0, err
	}
	id, err := x.selected.Background(c)
	if err == nil && x.selected != x.Worker {
		x.nextBoxID++
		x.boxJobs[x.nextBoxID|boxed] = id
		id = x.nextBoxID | boxed
	}
	return id, err
}

var errBoxJob = errors.New("샌드박스 명령이 이미 끝났거나 작업기가 닫힘")

func (x *executor) Output(id uint64) (sandbox.Result, bool, error) {
	if id&boxed == 0 {
		return x.Worker.Output(id)
	}
	job, ok := x.boxJobs[id]
	if !ok {
		return sandbox.Result{}, false, errBoxJob
	}
	res, done, err := x.box.Output(job)
	if done {
		delete(x.boxJobs, id)
	}
	x.addBoxNote(&res)
	return res, done, err
}

func (x *executor) Stop(id uint64) error {
	if id&boxed == 0 {
		return x.Worker.Stop(id)
	}
	job, ok := x.boxJobs[id]
	if !ok {
		return errBoxJob
	}
	return x.box.Stop(job)
}

func (x *executor) Status(id uint64) (sandbox.Result, bool, error) {
	if id&boxed == 0 {
		return x.Worker.Status(id)
	}
	job, ok := x.boxJobs[id]
	if !ok {
		return sandbox.Result{}, false, errBoxJob
	}
	return x.box.Status(job)
}

// leftover shows the conversation what its ended session could not clean up.
func (l *live) leftover(err error) {
	if err == nil {
		return
	}
	line := "세션 정리 실패: " + err.Error()
	if record := l.Store.ConversationEvent(l.c.ID, "notice", "turn", line, map[string]string{"text": line}); record != nil {
		fmt.Fprintln(os.Stderr, line, record)
	}
}

// Sweep clears what sessions that ended with the last console left behind, before any
// session starts: sandbox and worker folders, the repository grants only conversation
// sandboxes make, then srt write grants on missing folders.
func Sweep(ctx context.Context, home string, db *store.Store) error {
	boxes := filepath.Join(home, "sandbox")
	err := fileio.RemoveAll(boxes)
	err = errors.Join(err, sweepWorkers(filepath.Join(home, "projects")))
	repos, query := db.ConversationRepos()
	return errors.Join(err, query, sandbox.ForgetStale(ctx, home, repos...))
}

func sweepWorkers(root string) error {
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("잘못된 프로젝트 폴더: %s", root)
	}
	// Walk only projects/<project>/conversations/<id>. Glob would suppress
	// permission errors, and a linked intermediate directory must not be followed.
	walk := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, readErr error) error {
		if readErr != nil {
			if !errors.Is(readErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("%s: %w", root, readErr))
			}
			return nil
		}
		if !d.IsDir() || path == "." {
			return nil
		}
		switch strings.Count(path, "/") {
		case 1:
			if d.Name() != "conversations" {
				return fs.SkipDir
			}
		case 2:
			dir := filepath.Join(root, filepath.FromSlash(path))
			err = errors.Join(err, fileio.RemoveAll(filepath.Join(dir, "workers")), fileio.RemoveAll(filepath.Join(dir, "readers")))
			return fs.SkipDir
		}
		return nil
	})
	return errors.Join(err, walk)
}
