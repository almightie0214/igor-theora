package conversation

import (
	"context"
	"path"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// left notes on the row of the turn that ended what the lists show without asking Git: the branch and, when the turn
// may have changed files, what the conversation changed since it began. The next turn does not wait for it.
func (e *Engine) left(ctx context.Context, c store.Conversation, touched bool) {
	if c.Side { // No list shows it.
		return
	}
	e.leaving.Lock() // The later turn reads the files later and keeps the last word.
	defer e.leaving.Unlock()
	_, branch, err := e.ProjectBranch(ctx, c.Folder)
	var changed *store.Changed
	if touched && err == nil {
		var files []ChangedFile
		if files, err = e.Changes(ctx, c.ID, "all"); err == nil {
			changed = sumChanges(files)
		}
	}
	if err == nil {
		err = e.Store.TurnLeft(c.ID, branch, changed)
	}
	if err == nil {
		e.Listed(c.ID)
	} else if ctx.Err() == nil {
		e.Report(lang.Errorf("바뀐 줄과 브랜치를 목록에 남기지 못함"), err)
	}
}

// touched reports that the turn may have changed files: each backs them up before its first change.
func (l *live) touched() bool { return l.turnSeq > 0 && l.backedUp == l.turnSeq }

func sumChanges(files []ChangedFile) *store.Changed {
	sum := &store.Changed{Files: len(files), Names: []string{}}
	for i, f := range files {
		if f.Added != nil {
			sum.Added += *f.Added
			sum.Deleted += *f.Deleted
		}
		if i < 2 {
			sum.Names = append(sum.Names, path.Base(f.Path))
		}
	}
	return sum
}
