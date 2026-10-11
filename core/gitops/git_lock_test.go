package gitops

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

func lockContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

type lockWaitContext struct {
	context.Context
	mu       sync.Mutex
	waiting  chan struct{}
	observed bool
}

func (c *lockWaitContext) Done() <-chan struct{} {
	c.mu.Lock()
	if !c.observed {
		close(c.waiting)
		c.observed = true
	}
	c.mu.Unlock()
	return c.Context.Done()
}

func TestRepoLockWaitHonorsContext(t *testing.T) {
	var lock repoLock
	unlock, err := lock.Lock(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	base, cancel := context.WithCancel(context.Background())
	ctx := &lockWaitContext{Context: base, waiting: make(chan struct{})}
	done := make(chan error, 1)
	go func() { _, err := lock.Lock(ctx, false); done <- err }()
	waitStarted(t, ctx.waiting)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("canceled reader still waiting")
	}
}

func waitWriter(t *testing.T, lock *repoLock) {
	ctx, cancel := lockContext()
	defer cancel()
	for {
		lock.mu.Lock()
		queued, changed := lock.waitingWriters, lock.changed
		lock.mu.Unlock()
		if queued > 0 {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatal("writer did not queue")
		}
	}
}

func TestRepoLockWriterNotStarved(t *testing.T) {
	var lock repoLock
	read, err := lock.Lock(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := lockContext()
	defer cancel()
	writer := make(chan func(), 1)
	go func() { unlock, _ := lock.Lock(ctx, true); writer <- unlock }()
	waitWriter(t, &lock)
	blocked, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	if extra, err := lock.Lock(blocked, false); !errors.Is(err, context.DeadlineExceeded) {
		if extra != nil {
			extra()
		}
		t.Fatal("new reader bypassed queued writer", err)
	}
	stop()
	read()
	select {
	case unlock := <-writer:
		if unlock == nil {
			t.Fatal("writer failed admission")
		}
		defer unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := lock.Lock(ctx, false); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("reader bypassed writer", err)
		}
	case <-ctx.Done():
		t.Fatal("writer starved")
	}
}

func TestRepoLockCanceledWriterDropsPriority(t *testing.T) {
	var lock repoLock
	first, err := lock.Lock(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer first()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := lock.Lock(ctx, true); done <- err }()
	waitWriter(t, &lock)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("writer cancellation did not finish")
	}
	next, stop := lockContext()
	defer stop()
	second, err := lock.Lock(next, false)
	if err != nil {
		t.Fatal("canceled writer retained priority", err)
	}
	second()
}

type commandInput struct {
	started, release chan struct{}
	once             bool
}

func (b *commandInput) Read(p []byte) (int, error) {
	if !b.once {
		close(b.started)
		b.once = true
	}
	<-b.release
	return 0, io.EOF
}

// A real Git child remains alive waiting for stdin, making admission observable
// without substituting a fake Git executable or relying on scheduling sleeps.
func holdGit(t *testing.T, r *Repo, dir string, write bool) (chan struct{}, func()) {
	input := &commandInput{started: make(chan struct{}), release: make(chan struct{})}
	args := []string{"cat-file", "--batch"}
	if write {
		args = []string{"hash-object", "-w", "--stdin"}
	}
	ctx, cancel := lockContext()
	done := make(chan error, 1)
	go func() { _, _, err := r.execute(ctx, dir, input, nil, outputLimit, args...); done <- err }()
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		close(input.release)
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-ctx.Done():
			t.Error("held Git did not exit")
		}
		cancel()
	}
	t.Cleanup(release)
	return input.started, release
}

func waitStarted(t *testing.T, started <-chan struct{}) {
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("Git did not start")
	}
}

func TestGitReadersShareWritersExclusive(t *testing.T) {
	r, dir, _ := repository(t)
	first, releaseFirst := holdGit(t, r, dir, false)
	waitStarted(t, first)
	second, releaseSecond := holdGit(t, r, dir, false)
	waitStarted(t, second)
	writer, releaseWriter := holdGit(t, r, dir, true)
	waitWriter(t, &r.refs.lock)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.Local(ctx, dir, "rev-parse", "HEAD"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("new reader bypassed queued writer", err)
	}
	select {
	case <-writer:
		t.Fatal("writer ran beside readers")
	default:
	}
	releaseFirst()
	select {
	case <-writer:
		t.Fatal("writer ran beside remaining reader")
	default:
	}
	releaseSecond()
	waitStarted(t, writer)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	if _, err := r.Local(ctx2, dir, "show", "HEAD"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("reader ran beside writer", err)
	}
	releaseWriter()
	if _, err := r.Local(context.Background(), dir, "log", "-1"); err != nil {
		t.Fatal(err)
	}
}

func TestGitWithBranchSharesLock(t *testing.T) {
	r, dir, _ := repository(t)
	gitTest(t, dir, "branch", "other")
	next, err := r.WithBranch(context.Background(), "other")
	if err != nil {
		t.Fatal(err)
	}
	started, release := holdGit(t, r, dir, true)
	waitStarted(t, started)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := next.Head(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("copy did not wait", err)
	}
	release()
	if _, err := next.Head(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Hold a reader while exercising the real process boundary. A command in the
// write class must time out before starting, while a read can complete.
func assertGitClass(t *testing.T, r *Repo, dir string, args []string, want gitClass) {
	if got := classifyGit(args); got != want {
		t.Fatalf("%v class=%v want=%v", args, got, want)
	}
	unlock, err := r.refs.lock.Lock(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	duration := 10 * time.Second
	if want == gitWrite {
		duration = 100 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	result, _, err := r.executeCommand(ctx, dir, nil, nil, outputLimit, args...)
	if want == gitWrite && len(result.Argv) != 0 {
		t.Fatal("writer started beside reader", result)
	}
	if errors.Is(err, context.DeadlineExceeded) != (want == gitWrite) {
		t.Fatalf("%v admission: %v", args, err)
	}
}

func TestGitUnknownCommandIsWrite(t *testing.T) {
	r, dir, _ := repository(t)
	assertGitClass(t, r, dir, []string{"not-a-git-subcommand"}, gitWrite)
	for _, name := range []string{"worktree", "branch", "update-ref", "commit", "merge", "reset", "checkout", "read-tree", "add", "tag", "notes", "stash", "clean", "apply", "am", "cherry-pick", "revert", "rm", "mv", "restore", "switch", "prune", "gc", "pack-refs", "repack", "maintenance"} {
		if classifyGit([]string{name}) != gitWrite {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"rev-parse", "show", "log", "cat-file", "ls-tree", "for-each-ref", "merge-base", "rev-list", "check-ref-format", "--version"} {
		if classifyGit([]string{name}) != gitRead {
			t.Fatal(name)
		}
	}
}

func TestGitConfigReadWriteClass(t *testing.T) {
	r, dir, _ := repository(t)
	for _, args := range [][]string{{"config", "--get", "core.autocrlf"}, {"config", "--get-all", "core.autocrlf"}, {"config", "--list"}, {"config", "--get-regexp", "core.*"}} {
		assertGitClass(t, r, dir, args, gitRead)
	}
	for _, args := range [][]string{{"config", "test.key", "value"}, {"config", "--unset", "test.key"}, {"config", "--get", "--unset", "test.key"}, {"config", "--edit"}} {
		assertGitClass(t, r, dir, args, gitWrite)
	}
}

func TestGitFiltersArgIsWrite(t *testing.T) {
	r, dir, _ := repository(t)
	for _, args := range [][]string{{"cat-file", "--filters", "HEAD:file"}, {"show", "--textconv", "HEAD"}, {"log", "--ext-diff", "-1"}, {"diff", "--cached", "--textconv"}} {
		assertGitClass(t, r, dir, args, gitWrite)
	}
}

func TestGitWorktreeReadsAreWrites(t *testing.T) {
	r, dir, _ := repository(t)
	for _, args := range [][]string{{"status"}, {"diff"}, {"diff", "HEAD"}, {"diff", "--no-index", "file", "file"}, {"ls-files", "-m"}, {"ls-files", "-o"}, {"ls-files", "-d"}, {"ls-files", "--eol"}} {
		assertGitClass(t, r, dir, args, gitWrite)
	}
	for _, args := range [][]string{{"diff", "--cached"}, {"diff", "HEAD", "HEAD"}, {"diff", "HEAD..HEAD"}, {"show", "HEAD"}, {"ls-files", "--stage"}, {"--literal-pathspecs", "ls-files", "--stage", "--", "file"}} {
		assertGitClass(t, r, dir, args, gitRead)
	}
}
