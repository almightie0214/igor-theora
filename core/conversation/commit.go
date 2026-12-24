package conversation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
	"github.com/almightie0214/igor-theora/core/store"
)

// CommitWish asks for a commit with what the screen shows of it.
type CommitWish struct {
	Message string   `json:"message"`
	Sum     string   `json:"sum"`   // of NextCommit
	Amend   string   `json:"amend"` // the id of the last one, which it takes the place of
	only    []string // files that it takes whole and alone, whatever is staged
}

// CommitEnd is how a commit went. NextCommit.Failed says why there is none, or what hooks that were stopped left behind.
type CommitEnd struct {
	*Commit
	Stopped bool `json:"stopped,omitzero"`
}

const (
	commitStall = 5 * time.Minute  // without a byte read or written by the hooks
	hookTidy    = 10 * time.Second // for hooks that are stopped to put back what they put aside
	hookOutput  = 64 << 10         // of the end of what they print
)

var (
	errCommitting = lang.Errorf("커밋하는 중입니다. 끝난 뒤에 다시 누르세요")
	// errPushed says that others may have the commit already that would be written anew.
	errPushed = lang.Errorf("직전 커밋이 원격에 이미 있어 고칠 수 없습니다")
	errMoved  = lang.Errorf("직전 커밋이 바뀌었습니다. ‘직전 커밋에 덧붙이기’를 껐다가 다시 고르세요")
)

// commits holds the commit under way in each repository, and why the last one failed, by its folder as repository names it.
type commits struct {
	mu     sync.Mutex
	runs   map[string]*committing
	failed map[string]string
}

// committing is a commit whose hooks may take their time. It goes on when nobody waits for it.
type committing struct {
	c     store.Conversation
	files []gitEntry // what was not committed before
	all   bool       // nothing of it was staged

	stop context.CancelFunc
	done chan struct{}
	end  CommitEnd
	err  error

	mu     sync.Mutex
	output []byte
	line   string
	say    func(line string)
}

// repository names the repository the same however its folder was written.
func (x projectIndex) repository() string { return fileio.NormalizedPath(x.top) }

func (c *commits) begin(x projectIndex, run *committing) error {
	top := x.repository()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runs[top] != nil {
		return errCommitting
	}
	if c.runs == nil {
		c.runs, c.failed = map[string]*committing{}, map[string]string{}
	}
	c.runs[top] = run
	delete(c.failed, top)
	return nil
}

func (c *commits) finish(x projectIndex, failed string) {
	top := x.repository()
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.runs, top)
	if failed != "" {
		c.failed[top] = failed
	}
}

// free refuses what would change the files of a commit under way.
func (c *commits) free(x projectIndex) error {
	if c.under(x) != nil {
		return errCommitting
	}
	return nil
}

func (c *commits) under(x projectIndex) *committing {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runs[x.repository()]
}

func (c *commits) state(x projectIndex) (line *string, failed string) {
	if run := c.under(x); run != nil {
		run.mu.Lock()
		defer run.mu.Unlock()
		last := run.line
		return &last, ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return nil, c.failed[x.repository()]
}

// Write keeps the end of what the hooks print and tells its last line.
func (c *committing) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.output = append(c.output, p...)
	c.output = c.output[max(0, len(c.output)-hookOutput):]
	text := strings.TrimSpace(printed(c.output[max(0, len(c.output)-1<<10):]))
	line, was := store.Line(text[strings.LastIndexAny(text, "\r\n")+1:], 140), c.line
	c.line = line
	c.mu.Unlock()
	if line != was {
		c.say(line)
	}
	return len(p), nil
}

// printed is what a program wrote without the colours and the marks of a terminal.
func printed(data []byte) string {
	return strings.ToValidUTF8(terminalEscape.ReplaceAllString(strings.ReplaceAll(string(data), "\r\n", "\n"), ""), "�")
}

// Commit commits what is staged, or without any of it all that the project changed, as the person's own Git would: with
// their settings and hooks. The commit goes on when the one who asked no longer waits.
func (e *Engine) Commit(ctx context.Context, id string, wish CommitWish) (CommitEnd, error) {
	if strings.TrimSpace(wish.Message) == "" {
		return CommitEnd{}, lang.Errorf("커밋 메시지가 비었습니다")
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return CommitEnd{}, err
	}
	compared, err := e.difference(ctx, id, "work")
	if err != nil {
		return CommitEnd{}, err
	}
	return e.commitIn(ctx, c, compared.(*gitChanges), wish)
}

// commitIn commits in the folder of c, which may be that of the project of a conversation with a worktree.
func (e *Engine) commitIn(ctx context.Context, c store.Conversation, d *gitChanges, wish CommitWish) (CommitEnd, error) {
	d.counts = nil // It needs what the files hold: see keepChanged.
	index, err := openIndex(d.dir)
	if err != nil {
		return CommitEnd{}, err
	}
	life, stop := context.WithCancel(e.ctx)
	run := &committing{c: c, stop: stop, done: make(chan struct{}), say: func(line string) { e.CommitLine(c.Folder, line) }}
	if err := e.commits.begin(index, run); err != nil {
		stop()
		return CommitEnd{}, err
	}
	e.wg.Go(func() {
		defer stop()
		var failed string
		run.end, failed, run.err = e.runCommit(life, d, index, run, wish)
		if run.err != nil && ctx.Err() != nil {
			failed = strings.TrimSpace(failed + "\n\n" + e.language().Error(run.err)) // The one who asked no longer waits.
		}
		e.commits.finish(index, failed)
		close(run.done)
		e.FilesChanged(c.Folder)
	})
	e.FilesChanged(c.Folder)
	select {
	case <-run.done:
		return run.end, run.err
	case <-ctx.Done():
		return CommitEnd{}, ctx.Err()
	}
}

// gather makes sure that a commit holds what the person saw, and stages it all when nothing was.
func (e *Engine) gather(ctx context.Context, d *gitChanges, index projectIndex, wish CommitWish) (files []gitEntry, all bool, err error) {
	e.projects.Lock()
	defer e.projects.Unlock()
	files, err = d.entries(ctx)
	if err != nil {
		return nil, false, err
	}
	s, err := index.stage(ctx)
	if err != nil {
		return nil, false, err
	}
	if s.next(filesOf(files)).Sum != wish.Sum {
		return nil, false, ErrStale
	}
	if wish.Amend != "" {
		last, err := index.last(ctx)
		switch {
		case err != nil:
			return nil, false, err
		case last.ID != wish.Amend:
			return nil, false, errMoved
		case last.Pushed:
			return nil, false, errPushed
		}
	}
	if len(wish.only) > 0 {
		// Git commits a file by its name only when it knows of it.
		loose := slices.DeleteFunc(slices.Clone(files), func(f gitEntry) bool { return !f.loose || !slices.Contains(wish.only, f.Path) })
		return files, false, index.add(ctx, loose...)
	}
	if len(s.files) > 0 {
		return files, false, nil // Git itself refuses while files in conflict are left.
	}
	for _, name := range s.conflicts {
		if err := settled(diskPath(index.top, name)); err != nil {
			return nil, false, fmt.Errorf("%s: %w", name, err)
		}
	}
	return files, true, index.add(ctx, files...)
}

func (e *Engine) runCommit(ctx context.Context, d *gitChanges, index projectIndex, run *committing, wish CommitWish) (end CommitEnd, failed string, err error) {
	after := context.WithoutCancel(ctx)
	run.files, run.all, err = e.gather(ctx, d, index, wish)
	if ctx.Err() != nil && err != nil {
		return CommitEnd{Stopped: true}, "", nil
	}
	if err != nil {
		return end, "", err
	}
	before, err := commitID(after, d.dir, "HEAD")
	if err != nil {
		return end, "", err
	}
	cause := run.git(ctx, d.dir, wish)
	stalled := errors.Is(cause, sandbox.ErrStalled)
	if ctx.Err() != nil || stalled {
		if failed, err = e.keepChanged(after, run.c, d.dir, run.files); failed != "" && e.ctx.Err() != nil {
			e.Report(lang.Textf("커밋하는 중에 콘솔을 끝냄: %s", d.dir), errors.New(failed)) // No screen is left to say it.
		}
	}
	// A hook that runs after the commit cannot take it back.
	now, headErr := commitID(after, d.dir, "HEAD")
	err = errors.Join(err, headErr)
	if headErr == nil && now != before {
		last, lastErr := index.last(after)
		return CommitEnd{Commit: &last.Commit}, failed, errors.Join(err, lastErr)
	}
	err = errors.Join(err, run.unstage(after, index, wish))
	if ctx.Err() != nil {
		return CommitEnd{Stopped: true}, failed, err
	}
	said := strings.TrimSpace(printed(run.output))
	if said == "" || stalled {
		said = strings.TrimSpace(said + "\n\n" + e.language().Error(cause))
	}
	return end, strings.TrimSpace(said + "\n\n" + failed), err
}

// unstage puts back what was staged only for the commit.
func (c *committing) unstage(ctx context.Context, index projectIndex, wish CommitWish) (err error) {
	if c.all { // Nothing was staged before.
		_, err = projectGit(ctx, index.top, nil, "reset", "--quiet", "--", ":/")
	}
	for _, f := range c.files {
		if f.loose && slices.Contains(wish.only, f.Path) {
			err = errors.Join(err, index.put(ctx, f.Path, indexEntry{}))
		}
	}
	return err
}

func (c *committing) git(ctx context.Context, dir string, wish CommitWish) error {
	// Its tidying would be cut short with the hooks' programs.
	args := []string{"-c", "gc.auto=0", "-c", "maintenance.auto=false", "commit", "--file=-"}
	if wish.Amend != "" {
		args = append(args, "--amend")
	}
	if len(wish.only) > 0 {
		args = append(args, "--only", "--")
		for _, name := range wish.only {
			args = append(args, ":(top,literal)"+name)
		}
	}
	cmd, err := gitops.ProjectCommand(ctx, dir, args...)
	if err != nil {
		return err
	}
	// The hooks speak the person's language.
	cmd.Env = slices.DeleteFunc(cmd.Env, func(s string) bool { return slices.Contains(gitops.English, s) })
	message, input, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = message, c, c
	done, err := sandbox.StartManaged(ctx, cmd, commitStall, nil, hookTidy)
	message.Close()
	if err != nil {
		input.Close()
		return err
	}
	go func() {
		// It ends with Git, which may refuse before it reads.
		input.WriteString(wish.Message)
		input.Close()
	}()
	exit := <-done
	return errors.Join(exit.Err, exit.Cleanup)
}

// StopCommit ends the hooks of the commit under way in the project of a conversation.
func (e *Engine) StopCommit(id string) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	index, err := openIndex(folderOf(c))
	if err != nil {
		return err
	}
	if run := e.commits.under(index); run != nil {
		run.stop()
		<-run.done
	}
	return nil
}

// LastCommit is the commit that the next one follows, or takes the place of.
type LastCommit struct {
	Commit
	Message string `json:"message"`
	Pushed  bool   `json:"pushed"` // a remote has it too
}

func (x projectIndex) last(ctx context.Context) (LastCommit, error) {
	var last LastCommit
	if id, err := commitID(ctx, x.top, "HEAD"); err != nil || id == "" {
		return last, err
	}
	out, err := readProjectGit(ctx, x.top, nil, "log", "--max-count=1", "--no-show-signature", "--format=%h%x00%cI%x00%s%x00%B")
	if err != nil {
		return last, err
	}
	if parts := strings.SplitN(string(out), "\x00", 4); len(parts) == 4 {
		last.Commit, last.Message = Commit{ID: parts[0], At: parts[1], Title: parts[2]}, strings.TrimSpace(parts[3])
	}
	refs, err := readProjectGit(ctx, x.top, nil, "for-each-ref", "--count=1", "--contains=HEAD", "refs/remotes")
	last.Pushed = len(refs) > 0
	return last, err
}

// LastCommit reads the commit in use in the project of a conversation.
func (e *Engine) LastCommit(ctx context.Context, id string) (LastCommit, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return LastCommit{}, err
	}
	index, err := openIndex(folderOf(c))
	if err != nil {
		return LastCommit{}, err
	}
	return index.last(ctx)
}
