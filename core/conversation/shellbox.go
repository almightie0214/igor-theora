package conversation

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// A plan is consumed by the same serial tool call that got permission.
// live.mu protects the workers, timers and jobs shared with the panel.
type executor struct {
	hostMu         sync.Mutex
	host           *sandbox.Worker
	hostDir        string
	endHost        context.CancelFunc
	folders        sync.Once
	releaseFolders func()
	l              *live
	life, callCtx  context.Context
	stall          time.Duration
	plan           shellPlan
	network        sandbox.NetworkMemory
	jobs           []*Job
	front          *Job // the last command a turn waited for
	scope          writeScope
	current        *shellBox
	boxes          map[*sandbox.Worker]*shellBox
	closing        sync.WaitGroup
	lastFailure    error
	starting       context.CancelFunc
}

// idleBox is how long a sandbox in which nothing runs waits for the next command, which would else wait for a new one.
const idleBox = 10 * time.Minute

type shellBox struct {
	refresh atomic.Bool // the next command needs a fresh grant after an approval
	cancel  context.CancelFunc
	worker  *sandbox.Worker
	record  boxRecord
	held    heldGit
	name    string
	scope   writeScope
	reads   []string // the folders of commands elsewhere that it was let read
	timer   *time.Timer
	busy    int
}

func (x *executor) acquire(ctx context.Context, p shellPlan) (*sandbox.Worker, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	l := x.l
	if err := x.prepareDir(ctx, p); err != nil {
		return nil, nil, err
	}
	if p.bare() {
		return x.host, func() {}, nil
	}
	away := l.readsAway(p)
	l.mu.Lock()
	b := x.current
	scope, changed := x.nextScopeLocked(p)
	reads, changed := x.nextReadsLocked(away, changed)
	if b == nil || changed || b.refresh.Load() {
		l.mu.Unlock()
		next, err := x.launch(ctx, p, scope, sandbox.Policy{Network: x.decideNetwork, ReadOnly: reads})
		if err != nil {
			return nil, nil, err
		}
		next.reads = reads
		l.mu.Lock()
		if l.boundsLocked() != l.under || ctx.Err() != nil || x.life.Err() != nil {
			l.mu.Unlock()
			x.closeWorkers(next)
			return nil, nil, errBoundaryChanged
		}
		old := x.current
		x.current, b = next, next
		if p.root != "" {
			x.scope = scope
		}
		x.boxes[b.worker] = b
		x.idleLocked(old)
	}
	b.busy++
	b.disarm()
	l.mu.Unlock()
	if changed {
		l.jobsChanged()
	}
	return b.worker, func() { x.release(b) }, nil
}

func (x *executor) release(b *shellBox) {
	x.l.mu.Lock()
	b.busy--
	x.idleLocked(b)
	x.l.mu.Unlock()
}

func (x *executor) setStarting(cancel context.CancelFunc) {
	x.l.mu.Lock()
	x.starting = cancel
	x.l.mu.Unlock()
	x.l.progressChanged()
}

// Do not let the session context close a running worker outside boxMu.
// Cancellation during startup still interrupts the launch itself.
func (x *executor) launch(ctx context.Context, p shellPlan, scope writeScope, policy sandbox.Policy) (*shellBox, error) {
	if err := x.releaseConflicts(p); err != nil {
		return nil, x.startFailed(err)
	}
	life, cancel := context.WithCancel(context.WithoutCancel(x.life))
	x.setStarting(cancel)
	stop := context.AfterFunc(ctx, cancel)
	end := context.AfterFunc(x.life, cancel)
	next, err := x.openBox(life, scope, policy)
	stop()
	end()
	x.setStarting(nil)
	canceled := ctx.Err() != nil || x.life.Err() != nil || life.Err() != nil
	if err != nil {
		cancel()
		if canceled {
			if failed, ok := err.(*startError); ok {
				x.l.leftover(failed.cleanup)
			}
			return nil, lang.Errorf("샌드박스를 띄우지 못함: %w", err)
		}
		return nil, x.startFailed(err)
	}
	next.cancel = cancel
	if canceled {
		x.closeWorkers(next)
		return nil, context.Canceled
	}
	x.lastFailure = nil
	warning := next.worker.WriteWarning
	next.worker.WriteWarning = nil
	tickets := x.l.access.update(x.l.c.ID, warning, false)
	if warning != nil {
		line := lang.Errorf("샌드박스 쓰기 제한 · %w", warning)
		x.l.sandboxNotice(line, tickets...)
		next.worker.Note = strings.TrimSpace(next.worker.Note + "\n" + line.Error())
	}
	return next, nil
}

// Approval survives idleness, but a read-only command never re-grants it. While nothing may be written, what was approved
// does not hold either: such a command gets a sandbox of its own, and the one before ends with what runs in it.
func (x *executor) nextScopeLocked(p shellPlan) (writeScope, bool) {
	if p.reading {
		return writeScope{}, x.current != nil && len(x.current.scope.paths()) > 0
	}
	if p.root == "" {
		return writeScope{}, false
	}
	scope, changed := x.scope.expand(p)
	if b := x.current; b != nil && len(b.scope.Write) == 0 && len(b.scope.Create) == 0 {
		changed = true
	}
	return scope, changed
}

// prepareDir opens the worker that a command without a sandbox runs in, or that makes its folder. As the worker takes a while
// to start, what the person holds the conversation to is looked at after that.
func (x *executor) prepareDir(ctx context.Context, p shellPlan) error {
	if p.missing || p.bare() {
		if err := x.ensureHost(ctx); err != nil {
			return err
		}
	}
	if err := x.l.stillLet(); err != nil || !p.missing {
		return err
	}
	dir := p.dir
	if !p.bare() {
		home, err := filepath.EvalSymlinks(x.l.Home)
		if err != nil {
			return err
		}
		if inside(home, dir) {
			return lang.Errorf("Theora 홈에는 셸 작업 폴더를 만들 수 없음: %s", dir)
		}
	}
	if err := x.host.MakeDirectory(dir); err != nil {
		return err
	}
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil || !sameDirectory(actual, dir) {
		return errBoundaryChanged
	}
	return nil
}

func sameDirectory(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}

func (b *shellBox) disarm() {
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
}

// Only an actual command start cancels idleness. Reading output does not.
func (x *executor) idleLocked(b *shellBox) {
	if b == nil || b.busy != 0 || x.boxes[b.worker] == nil {
		return
	}
	for _, j := range x.jobs {
		if j.worker == b.worker && j.EndedAt.IsZero() {
			return
		}
	}
	if b != x.current {
		x.detachLocked(b)
		go x.closeBoxes([]*shellBox{b})
		return
	}
	if b.timer != nil {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(idleBox, func() {
		x.l.mu.Lock()
		if b.timer != timer {
			x.l.mu.Unlock()
			return
		}
		x.detachLocked(b)
		x.l.mu.Unlock()
		x.closeWorkers(b)
		x.closing.Done()
	})
	b.timer = timer
}

func (x *executor) detachLocked(b *shellBox) {
	b.disarm()
	delete(x.boxes, b.worker)
	if x.current == b {
		x.current = nil
	}
	x.closing.Add(1)
}

func (x *executor) detachAllLocked() []*shellBox {
	if x.starting != nil {
		x.starting()
	}
	var boxes []*shellBox
	for _, b := range x.boxes {
		x.detachLocked(b)
		boxes = append(boxes, b)
	}
	x.scope = writeScope{}
	return boxes
}

func (x *executor) closeBoxes(boxes []*shellBox) {
	for _, b := range boxes {
		x.closeWorkers(b)
		x.closing.Done()
	}
}

func (x *executor) shutdown() {
	x.l.mu.Lock()
	x.l.exec = nil
	boxes := x.detachAllLocked()
	x.l.mu.Unlock()
	x.closeBoxes(boxes)
	x.closing.Wait()
	if x.host != nil {
		x.endJobs(x.host, 0, sandbox.Result{Stopped: "closed"})
		x.l.leftover(errors.Join(x.host.Close(), fileio.RemoveAll(x.hostDir)))
		x.endHost()
	}
	if x.releaseFolders != nil {
		x.releaseFolders()
	}
	x.l.access.update(x.l.c.ID, nil, false)
}

func (x *executor) WriteFile(path string, data []byte) error {
	if err := x.ensureHost(x.callCtx); err != nil {
		return err
	}
	return x.writeTurnFile(path, true, func(dest string) error { return x.host.WriteFile(dest, data) })
}
func (x *executor) EditMany(path string, edits []sandbox.Edit) error {
	if err := x.ensureHost(x.callCtx); err != nil {
		return err
	}
	return x.writeTurnFile(path, false, func(dest string) error { return x.host.EditMany(dest, edits) })
}

func (x *executor) command(ctx context.Context, c *sandbox.Command) (*sandbox.Worker, func(), error) {
	if !x.plan.reading { // Nothing changes, so the turn is still as it began.
		if err := x.l.backupTurn(ctx); err != nil {
			return nil, nil, err
		}
	}
	c.Dir = x.plan.dir
	return x.acquire(ctx, x.plan)
}

// unaskedNote tells the model why a command may have failed, as no sandbox tells which write it refused.
func unaskedNote() string {
	return lang.Say("아무 파일도 쓸 수 없는 곳에서 묻지 않고 실행함. 쓰지 못해 실패했으면 같은 명령을 writes=true로 다시 부른다.")
}

func (p shellPlan) note(text string) string {
	if p.unasked {
		text = unaskedNote() + "\n" + text
	}
	return strings.TrimSpace(text)
}

func (x *executor) Run(ctx context.Context, c sandbox.Command) (sandbox.Result, bool, error) {
	w, release, err := x.command(ctx, &c)
	if err != nil {
		return sandbox.Result{}, false, err
	}
	defer release()
	j := x.startFront(w, c.Line)
	c.Printed = func(data []byte) {
		j.output.write(data)
		x.l.lastPrinted(j.N, j.output.recent(1<<10))
	}
	c.Left = func(id uint64) { x.leaveFront(j, id) }
	res, done, err := w.Run(ctx, c)
	if res.Left != 0 {
		res.Left = j.N
	} else {
		x.endFront(j, res, done, err)
	}
	if done && res.Stopped != "" {
		x.l.leftover(err)
		if res.Note != "" {
			x.l.sandboxNotice(lang.Errorf("%s", res.Note))
		}
	}
	if w.Note != "" {
		res.Note = strings.TrimSpace(res.Note + "\n" + w.Note)
		w.Note = ""
	}
	res.Note = x.plan.note(res.Note)
	return res, done, err
}

func (x *executor) StartBackground(c sandbox.Command, started func(uint64)) (uint64, string, error) {
	w, release, err := x.command(x.callCtx, &c)
	if err != nil {
		return 0, "", err
	}
	defer release()
	n := x.l.jobSeq.Add(1)
	id, note, err := w.StartBackground(c, func(id uint64) {
		x.startJob(w, id, n, c.Line)
		if started != nil {
			started(n)
		}
	})
	note = x.plan.note(note)
	if err != nil {
		x.dropJob(w, id)
		return 0, note, err
	}
	return n, note, nil
}

func (x *executor) job(n uint64) (*Job, error) {
	x.l.mu.Lock()
	defer x.l.mu.Unlock()
	i := slices.IndexFunc(x.jobs, func(j *Job) bool { return j.N == n })
	if i < 0 {
		return nil, lang.Errorf("백그라운드 명령 %d의 기록이 없음", n)
	}
	return x.jobs[i], nil
}

func (x *executor) Output(n uint64) (sandbox.Result, bool, error) {
	j, err := x.job(n)
	if err != nil {
		return sandbox.Result{}, false, err
	}
	return j.result(true)
}

func (x *executor) Stop(n uint64) error {
	j, err := x.job(n)
	if err != nil {
		return err
	}
	x.l.mu.Lock()
	if !j.EndedAt.IsZero() {
		x.l.mu.Unlock()
		return nil
	}
	b := x.boxes[j.worker]
	if b != nil {
		b.busy++
	}
	x.l.mu.Unlock()
	if b != nil {
		defer x.release(b)
	}
	if err = j.worker.Stop(j.id); err != nil {
		x.l.mu.Lock()
		j.Problem = err.Error()
		x.l.mu.Unlock()
		x.l.jobsChanged()
		x.l.leftover(lang.Errorf("명령 %d 끝내기 실패 · 작업 폴더 %s: %w", n, j.dir, err))
	}
	return err
}
func (x *executor) Status(n uint64) (sandbox.Result, bool, error) {
	j, err := x.job(n)
	if err != nil {
		return sandbox.Result{}, false, err
	}
	return j.result(false)
}

func (x *executor) startFailed(err error) error {
	start := err
	var cleanup error
	if failed, ok := err.(*startError); ok {
		start, cleanup = failed.start, failed.cleanup
	}
	line := lang.Errorf("샌드박스를 띄우지 못함: %w", err)
	if !reflect.DeepEqual(err, x.lastFailure) {
		x.lastFailure = err
		tickets := x.l.access.update(x.l.c.ID, start, false)
		if cleanup != nil {
			tickets = append(tickets, x.l.access.cleanupTickets(cleanup)...)
		}
		x.l.sandboxNotice(line, tickets...)
	}
	return line
}

// The fork cannot change the kind of a root while another worker holds it.
// Never interrupt a running job to promote its directory to a Git repository.
func (x *executor) releaseConflicts(p shellPlan) error {
	if runtime.GOOS != "windows" || p.root == "" {
		return nil
	}
	x.l.mu.Lock()
	var conflicts []*shellBox
	for _, b := range x.boxes {
		if p.repo && slices.Contains(b.scope.Create, p.root) || !p.repo && slices.Contains(b.scope.Write, p.root) {
			if b.timer == nil {
				x.l.mu.Unlock()
				return lang.Errorf("기존 명령이 끝난 뒤 쓰기 범위를 바꿀 수 있음 · %s", p.root)
			}
			conflicts = append(conflicts, b)
		}
	}
	for _, b := range conflicts {
		x.detachLocked(b)
	}
	x.l.mu.Unlock()
	x.closeBoxes(conflicts)
	return nil
}
