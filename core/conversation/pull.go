package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// Pulling is a pull that waits for the assistant to merge both sides, or that failed when it had.
type Pulling struct {
	Failed string `json:"failed,omitempty"`
}

// pulls holds the one of each conversation. They go with the console, and the person pulls again.
type pulls struct {
	sync.Mutex
	waiting map[string]*waitingPull
}

type waitingPull struct {
	Pulling
	seq     int  // of the words that asked for the merge
	running bool // the turn is over, and it is tried
}

// Pulling is what a conversation shows of its pull, nil for nothing.
func (e *Engine) Pulling(id string) *Pulling {
	e.pulls.Lock()
	defer e.pulls.Unlock()
	if w := e.pulls.waiting[id]; w != nil {
		return new(w.Pulling)
	}
	return nil
}

func (e *Engine) pullOf(c store.Conversation) (p taskloop.Pull, err error) {
	if p.Into, err = gitops.PhysicalPath(c.Project); err != nil {
		return p, err
	}
	key, err := taskloop.ProjectKey(c.Project)
	if err != nil {
		return p, err
	}
	p.From, p.Dir, p.Lock = c.Worktree.Folder, c.Dir, filepath.Join(e.Home, "projects", key, "landing.lock")
	in, err := e.worksIn(*c.Worktree)
	if err != nil {
		return p, err
	}
	for _, w := range in {
		if w.ID == c.ID {
			continue
		}
		other, err := e.Store.Conversation(w.ID)
		if err != nil {
			return p, err
		}
		p.Beside = append(p.Beside, other.Dir)
	}
	return p, nil
}

// mayPull finds the worktree of a conversation, and tells why nothing can be pulled of it for now.
func (e *Engine) mayPull(id string) (c store.Conversation, p taskloop.Pull, err error) {
	if c, err = e.Store.Conversation(id); err != nil {
		return c, p, err
	}
	if c.Worktree == nil || c.Worktree.State != store.WorktreeMade {
		return c, p, lang.Errorf("가져올 작업 사본이 없습니다")
	}
	in, err := e.worksIn(*c.Worktree)
	if err != nil {
		return c, p, err
	}
	if slices.ContainsFunc(in, func(w store.HeldWorktree) bool { return e.working(w.ID) }) {
		return c, p, errAtWork
	}
	if p, err = e.pullOf(c); err != nil {
		return c, p, err
	}
	for folder, why := range map[string]error{
		p.From: lang.Errorf("작업 사본에서 합치던 것이 끝나지 않아 가져올 수 없습니다. 모델에게 마저 합치거나 그만두라고 말하세요"),
		p.Into: lang.Errorf("프로젝트 폴더에서 합치던 것이 끝나지 않아 가져올 수 없습니다. 마저 합치거나 그만둔 뒤 다시 누르세요"),
	} {
		index, err := openIndex(folder)
		if err != nil {
			return c, p, err
		}
		if err := e.commits.free(index); err != nil {
			return c, p, err
		}
		if on, err := merging(folder); err != nil {
			return c, p, err
		} else if on {
			return c, p, why
		}
	}
	return c, p, nil
}

// PullView is what a pull would do now, and who works in the project's folder.
type PullView struct {
	taskloop.PullPlan
	Busy []AtWork `json:"busy,omitempty"`
}

func (e *Engine) PullPlan(ctx context.Context, id string) (v PullView, err error) {
	c, p, err := e.mayPull(id)
	if err != nil {
		return v, err
	}
	release, err := e.holdFolder(ctx, c.Folder)
	if err != nil {
		return v, err
	}
	defer release()
	if v.PullPlan, err = p.Plan(ctx); err != nil {
		return v, err
	}
	index, err := openIndex(p.Into)
	if err != nil {
		return v, err
	}
	_, v.Busy, err = e.inRepository(index)
	return v, err
}

// Pulled is a pull that went through.
type Pulled struct {
	At       time.Time `json:"at"`
	Files    int       `json:"files"`
	Unstaged bool      `json:"unstaged,omitzero"` // What was staged in the project's folder is not any more.
	Stays    string    `json:"stays,omitempty"`   // why it cannot be taken back
}

// Pull brings what the worktree of a conversation holds into the folder of its project, as long as both are as the person
// saw them.
func (e *Engine) Pull(ctx context.Context, id, sum string) (*Pulled, error) {
	c, p, err := e.mayPull(id)
	if err != nil {
		return nil, err
	}
	release, err := e.holdFolder(ctx, c.Folder)
	if err != nil {
		return nil, err
	}
	defer release()
	var hooks strings.Builder
	done, err := p.Do(context.WithoutCancel(ctx), sum, &hooks) // It would only be undone if it ended with the request.
	if err != nil {
		return nil, err
	}
	if hooks.Len() > 0 {
		e.Report(lang.Textf("가져온 뒤 저장소의 post-merge 훅이 실패함 (%s)", p.Into), errors.New(strings.TrimSpace(hooks.String())))
	}
	e.forgetPull(id)
	e.FilesChanged(c.Project)
	return &Pulled{At: done.At, Files: done.Files, Unstaged: done.Unstaged}, nil
}

// LastPull is the one that can be taken back, nil for none.
func (e *Engine) LastPull(ctx context.Context, id string) (*Pulled, error) {
	c, err := e.Store.Conversation(id)
	if err != nil || c.Worktree == nil {
		return nil, err
	}
	p, err := e.pullOf(c)
	if err != nil {
		return nil, err
	}
	last, err := p.Last()
	if err != nil || last == nil {
		return nil, err
	}
	done := &Pulled{At: last.At, Files: last.Files}
	if why := p.Left(ctx, last); why != nil {
		done.Stays = e.language().Error(why)
	}
	return done, nil
}

// UndoPull takes the last pull back.
func (e *Engine) UndoPull(ctx context.Context, id string) error {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return err
	}
	if c.Worktree == nil {
		return lang.Errorf("되돌릴 가져오기가 없습니다")
	}
	p, err := e.pullOf(c)
	if err != nil {
		return err
	}
	index, err := openIndex(p.Into)
	if err != nil {
		return err
	}
	if err := e.commits.free(index); err != nil {
		return err
	}
	if err := p.Undo(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	e.FilesChanged(c.Project)
	return nil
}

// MergeThenPull asks the assistant to merge the project's folder into the worktree where both changed the same lines, and
// pulls once when it has. message commits what the person has not committed of these files, for only a commit can be merged.
func (e *Engine) MergeThenPull(ctx context.Context, id, sum, message string) error {
	c, p, err := e.mayPull(id)
	if err != nil {
		return err
	}
	plan, err := p.Plan(ctx)
	if err != nil {
		return err
	}
	overlaps := plan.Overlaps()
	if plan.Sum != sum || len(overlaps) == 0 {
		return taskloop.ErrPullStale
	}
	var mine []string
	for _, f := range plan.Files {
		if f.Mine {
			mine = append(mine, f.Path)
		}
	}
	if len(mine) > 0 {
		if err := e.commitMine(ctx, c, p.Into, message, mine); err != nil {
			return err
		}
	}
	e.pulls.Lock() // The turn may be over before its words have a number here.
	defer e.pulls.Unlock()
	if w := e.pulls.waiting[id]; w != nil && w.Failed == "" {
		return errAtWork
	}
	seq, err := e.say(id, e.language().Say("작업 사본의 변경을 커밋하고, `%s`의 새 커밋을 합친 뒤 겹친 곳을 풀고 커밋해 줘. 겹친 파일: %s", plan.Into.Branch, "`"+strings.Join(overlaps, "`, `")+"`"))
	if err != nil {
		return err
	}
	e.pulls.waiting[id] = &waitingPull{seq: seq}
	e.ProgressChanged(id)
	return nil
}

// commitMine commits files of the project's folder alone, as the person's own Git would.
func (e *Engine) commitMine(ctx context.Context, c store.Conversation, into, message string, files []string) error {
	if strings.TrimSpace(message) == "" {
		return lang.Errorf("커밋 메시지가 비었습니다")
	}
	d, err := gitDifference(ctx, into, "work", "")
	if err != nil {
		return err
	}
	list, err := d.files(ctx)
	if err != nil {
		return err
	}
	index, err := openIndex(d.dir)
	if err != nil {
		return err
	}
	s, err := index.stage(ctx)
	if err != nil {
		return err
	}
	c.Folder, c.Worktree = c.Project, nil
	end, err := e.commitIn(ctx, c, d, CommitWish{Message: message, Sum: s.next(list).Sum, only: files})
	if err != nil {
		return err
	}
	if end.Commit == nil {
		_, failed := e.commits.state(index)
		return lang.Errorf("프로젝트 폴더에서 커밋하지 못했습니다: %s", failed)
	}
	return nil
}

// say sends words of a person that they did not type. What they are typing stays.
func (e *Engine) say(id, text string) (seq int, err error) {
	w, err := prepareWord(text, "", nil)
	if err != nil {
		return 0, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return 0, err
	}
	c, err := e.Store.Conversation(id)
	if err != nil {
		return 0, err
	}
	if seq, err = e.Store.AddWord(id, w); err != nil {
		return 0, err
	}
	e.wakeLocked(c)
	return seq, nil
}

// StopPull has the end of the turn pull nothing, or takes away why it did not. The assistant goes on.
func (e *Engine) StopPull(id string) {
	if e.forgetPull(id) {
		e.ProgressChanged(id)
	}
}

func (e *Engine) forgetPull(id string) (was bool) {
	e.pulls.Lock()
	defer e.pulls.Unlock()
	was = e.pulls.waiting[id] != nil
	delete(e.pulls.waiting, id)
	return was
}

// pullAfter pulls once the turn is over that was to merge. seq is the word that began the turn. One that failed or was
// stopped says so itself, and nothing is pulled.
func (e *Engine) pullAfter(id string, seq int, answered bool) {
	e.wg.Go(func() {
		e.pulls.Lock()
		w := e.pulls.waiting[id]
		if w == nil || w.running || w.Failed != "" || seq < w.seq {
			e.pulls.Unlock()
			return
		}
		if !answered {
			delete(e.pulls.waiting, id)
			e.pulls.Unlock()
			e.ProgressChanged(id)
			return
		}
		w.running = true
		e.pulls.Unlock()
		_, err := e.Pull(e.ctx, id, "")
		if err == nil || e.ctx.Err() != nil {
			e.ProgressChanged(id)
			return
		}
		e.pulls.Lock()
		if e.pulls.waiting[id] == w {
			w.running = false
			overlap, still := errors.AsType[taskloop.PullOverlap](err)
			switch {
			case errors.Is(err, errAtWork): // Another turn began at once, and its end is told too.
			case errors.Is(err, taskloop.ErrPulled):
				delete(e.pulls.waiting, id)
			case still:
				w.Failed = e.language().Say("아직 겹칩니다 · %s", strings.Join(overlap.Paths, ", "))
			default:
				w.Failed = e.language().Error(err)
			}
		}
		e.pulls.Unlock()
		e.ProgressChanged(id)
	})
}

// resumePulls undoes what a console that stopped left half done in the folders of projects.
func (e *Engine) resumePulls(ctx context.Context) {
	all, err := e.Store.Worktrees()
	if err != nil {
		e.Report(lang.Textf("가져오다 멈춘 것이 있는지 보지 못함"), err)
	}
	for _, w := range all {
		c, err := e.Store.Conversation(w.ID)
		if err == nil {
			if _, none := os.Lstat(filepath.Join(c.Dir, "pull")); errors.Is(none, os.ErrNotExist) {
				continue
			}
			var p taskloop.Pull
			if p, err = e.pullOf(c); err == nil {
				err = p.Resume(ctx)
			}
		}
		if err != nil && ctx.Err() == nil {
			line := lang.Textf("프로젝트 폴더로 가져오다 멈춘 것을 되돌리지 못했습니다: %w", err)
			if failed := e.notice(w.ID, line, nil); failed != nil {
				e.Report(line, failed)
			}
		}
	}
}
