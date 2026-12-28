package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
	"github.com/almightie0214/igor-theora/core/store"
	"github.com/almightie0214/igor-theora/core/taskloop"
)

// mostCompared is how many models may get the same words at once.
const mostCompared = 4

// Create starts a conversation in mode, or in that of the last conversation in the project. The words leave the box of that number.
// With models to compare it starts one for each and returns the first. When the words go at a time, it rests until then.
func (e *Engine) Create(ctx context.Context, b store.Beginning, comments []Comment, text string, files []store.WordFile, when When) (store.Conversation, error) {
	w, err := prepareWord(comments, text, "", files)
	if err == nil {
		err = when.set(&w)
	}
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
		models := []config.ChatTarget{b.Model}
		if b.Apart != nil && len(b.Apart.Models) > 0 {
			models = b.Apart.Models
		}
		for _, m := range models {
			if err := checkHeld(m); err != nil {
				return store.Conversation{}, err
			}
		}
	}
	b.Words, _ = e.shown(w.Body, w.Comments)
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

func (e *Engine) create(ctx context.Context, b store.Beginning, w store.HumanWord) (c store.Conversation, err error) {
	root, branch, err := e.resolveProject(ctx, b.Project)
	if err != nil {
		return c, err
	}
	key, err := taskloop.ProjectKey(root)
	if err != nil {
		return c, err
	}
	folder := filepath.Join(e.Home, "projects", key, "conversations")
	b.Project = root
	b.OfProject = e.ofProject(root)
	all := []beginning{{Beginning: b}}
	defer func() {
		for _, b := range all {
			if b.worktree == nil {
				continue
			}
			if left := b.worktree.end(err == nil); left != nil {
				e.Report(lang.Textf("새 작업 사본을 만들며 쓴 폴더를 지우지 못함"), left)
			}
		}
	}()
	if b.Apart != nil {
		if all, err = e.planApart(ctx, b, branch, folder); err != nil {
			return c, err
		}
	}
	return e.begin(all, folder, branch, w)
}

// beginning is a conversation to be made, with the worktree planned for it, if any.
type beginning struct {
	store.Beginning
	worktree *newWorktree
}

// planApart plans a worktree for the conversation, or one for each of the models that are compared. All begin with the
// same files, which are read once.
func (e *Engine) planApart(ctx context.Context, b store.Beginning, branch, conversations string) (all []beginning, err error) {
	models := b.Apart.Models
	if n := len(models); n == 1 || n > mostCompared {
		return nil, lang.Errorf("비교할 모델은 둘에서 넷까지 고릅니다")
	}
	for i, m := range models {
		if slices.ContainsFunc(models[:i], func(o config.ChatTarget) bool { return o.Provider == m.Provider && o.Model == m.Model }) {
			return nil, lang.Errorf("같은 모델은 한 번만 고릅니다")
		}
	}
	w, err := e.planWorktree(ctx, b.Project, branch, conversations, *b.Apart)
	if err != nil {
		return nil, err
	}
	b.Worktree = w.take
	all = []beginning{{b, w}}
	for i, m := range models {
		if i > 0 {
			if w, err = w.another(conversations); err != nil {
				return all, err
			}
			b.Worktree = w.take
			all = append(all, beginning{b, w})
		}
		all[i].Model = m
	}
	return all, nil
}

// begin writes the conversations down, all of them or none, and lets their models begin.
func (e *Engine) begin(all []beginning, folder, branch string, w store.HumanWord) (first store.Conversation, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ctx.Err(); err != nil {
		return first, err
	}
	drafts := e.newDrafts()
	var begin []store.Beginning
	for _, b := range all {
		begin = append(begin, b.Beginning)
	}
	made := make(map[string][]string) // what each folder got
	conversations, err := e.Store.CreateConversations(begin, folder, w, func(at int, dir string) (err error) {
		if err = clearFolder(dir); err != nil {
			return err
		}
		if made[dir], err = saveWord(dir, w, drafts); err == nil && all[at].worktree != nil {
			err = all[at].worktree.begin(dir)
		}
		return err
	})
	if err != nil {
		for dir, names := range made {
			err = errors.Join(err, discardWord(dir, names))
		}
		return first, err
	}
	e.dropDraftFiles(drafts, w)
	for _, c := range conversations {
		if w.At == "" {
			e.startLocked(c, branch)
		}
	}
	return conversations[0], nil
}

// FirstWord is what the person began a conversation with. Those that are compared all have the same.
func (e *Engine) FirstWord(id string) (Item, error) {
	w, err := e.Store.FirstWord(id)
	return e.humanItem(id, w, Item{Kind: "human", RecordedAt: w.RecordedAt}), err
}
