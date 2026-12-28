package conversation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/session"
	"github.com/almightie0214/igor-theora/core/store"
)

// forkFolder begins the name of the folder that a fork is made in before it has a number. A console that stopped
// meanwhile leaves one, which the next sweeps.
const forkFolder = "fork-"

// forkedHere is what the assistant hears where the fork leaves the other conversation.
func forkedHere() string {
	return lang.Say("사람이 여기서 새 대화로 갈라 나왔다. 앞의 내용은 원래 대화의 사본이고, 원래 대화는 따로 이어진다. 그 뒤로 파일이 바뀌었을 수 있으므로 앞에서 읽은 내용과 다를 수 있다.")
}

// forkedApart is what it hears when the fork has files of its own.
func forkedApart() string {
	return lang.Say("사람이 여기서 새 대화로 갈라 나왔다. 앞의 내용은 원래 대화의 사본이고, 원래 대화는 따로 이어진다. 파일은 이 답이 끝났을 때의 것이고, 이 뒤로 이 대화가 고치는 것은 이 대화의 폴더에만 있다.")
}

// Fork makes a conversation that goes on from an answer of another, in the same folder, or apart in a worktree with the
// files as they were then. Nothing runs in it until the person says something. The other one can be at work meanwhile.
func (e *Engine) Fork(ctx context.Context, id string, answer int64, apart bool) (fork string, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", err
	}
	offset, err := e.Store.AnswerOffset(id, answer)
	if err != nil {
		return "", err
	}
	text := forkedHere()
	if apart {
		text = forkedApart()
	}
	return e.fork(ctx, c, store.Fork{Answer: answer}, session.Until{Answer: offset}, text, apart)
}

// Carry makes a conversation that goes on from all of another, which it compacts before the first request.
func (e *Engine) Carry(ctx context.Context, id string) (fork string, err error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return "", err
	}
	if e.working(id) {
		return "", errAtWork
	}
	if err := e.compactable(id); err != nil {
		return "", err
	}
	answer, err := e.Store.LastAnswer(id)
	if err != nil {
		return "", err
	}
	return e.fork(ctx, c, store.Fork{Answer: answer, Carried: true}, session.Until{}, forkedHere(), false)
}

var errAtWork = lang.Errorf("답이 끝난 뒤에 할 수 있습니다")

// fork copies the first part of a conversation. The assistant hears text where it leaves the other one.
func (e *Engine) fork(ctx context.Context, c store.Conversation, f store.Fork, until session.Until, text string, apart bool) (id string, err error) {
	// A long transcript takes a while, and the database waits for no copying.
	dir, err := os.MkdirTemp(filepath.Dir(c.Dir), forkFolder)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, fileio.RemoveAll(dir))
		}
	}()
	for _, folder := range []string{imageFolder, fileFolder, canvasDir} {
		if err := os.CopyFS(filepath.Join(dir, folder), os.DirFS(filepath.Join(c.Dir, folder))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	if apart {
		w, err := e.planFork(ctx, c, f.Answer, dir)
		if err != nil {
			return "", err
		}
		f.Worktree = w.take
		defer func() {
			if id == "" {
				err = errors.Join(err, w.end(false))
			}
		}()
	} else if c.Worktree != nil {
		pull, err := e.pullOf(c)
		if err != nil {
			return "", err
		}
		if err := pull.Inherit(ctx, dir, c.Worktree.Base, time.Now()); err != nil {
			return "", err
		}
		// Either may go on when the other is archived, with its copy.
		if kept, err := keptTurn(c.Dir); err != nil {
			return "", err
		} else if kept != nil {
			if err := copyKept(ctx, c, keepName, *kept, dir); err != nil {
				return "", err
			}
		}
	}
	part, err := session.Fork(ctx, filepath.Join(c.Dir, "transcript.jsonl"), filepath.Join(dir, "transcript.jsonl"), until, text)
	if err != nil {
		return "", err
	}
	return e.Store.Fork(c, f, store.Part{Heard: part.Heard, Last: part.Last, At: part.At}, func(to string) error {
		if err := clearFolder(to); err != nil {
			return err
		}
		if err := fileio.Rename(dir, to); err != nil {
			return err
		}
		dir = to
		return nil
	})
}

// clearFolder makes room for a new conversation. A console that stopped before it had written the conversation down leaves
// its folder, and the number is given again.
func clearFolder(dir string) error { return fileio.RemoveAll(dir) }
