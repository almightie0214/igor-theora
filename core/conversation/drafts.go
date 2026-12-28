package conversation

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/almightie0214/igor-theora/core/codex"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/store"
)

// Files attached to words not sent yet wait in the conversation's drafts folder, so they are archived with it.
// Those for the next new conversation, which has no folder, wait in the home's.
const draftFolder = "drafts"

func (e *Engine) newDrafts() string { return filepath.Join(e.Home, "data", draftFolder) }

func (e *Engine) drafts(id string) (string, error) {
	if id == "" {
		return e.newDrafts(), nil
	}
	c, err := e.Store.Conversation(id)
	return filepath.Join(c.Dir, draftFolder), err
}

// AttachFile keeps a file for words not sent yet. An empty id is the next new conversation.
func (e *Engine) AttachFile(ctx context.Context, id, name string, data []byte) (store.WordFile, error) {
	// The sweep at start removes files no draft has; this one has none until the box is saved.
	select {
	case <-ctx.Done():
		return store.WordFile{}, ctx.Err()
	case <-e.foldersReady:
	}
	f := codex.File{Name: name, Data: data}
	ext, err := fileKind(&f)
	if err != nil {
		return store.WordFile{}, err
	}
	dir, err := e.drafts(id)
	if err != nil {
		return store.WordFile{}, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return store.WordFile{}, err
	}
	stored := rand.Text() + ext
	return store.WordFile{Name: f.Name, Stored: stored}, os.WriteFile(filepath.Join(dir, stored), f.Data, 0600)
}

// DraftFile reads a file attached to words not sent yet, with the type a browser shows it as.
func (e *Engine) DraftFile(id, name string) (mime string, data []byte, err error) {
	dir, err := e.drafts(id)
	if err != nil {
		return "", nil, err
	}
	data, err = readAttached(dir, name)
	return storedMime(name), data, err
}

// ChangeDrafts also says whether the list of conversations shows it: a message box went from empty to not, or back,
// or the words of a new conversation begin otherwise.
// A file that another screen removed or sent meanwhile is left out of the words: what is saved can always be read and sent.
func (e *Engine) ChangeDrafts(id string, c store.DraftChange) (left store.Drafts, turned bool, err error) {
	dir, err := e.drafts(id)
	if err != nil {
		return left, false, err
	}
	// Sending and other changes remove files too, so none goes between looking for it and saving the words that have it.
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, d := range []*store.Draft{c.Input, c.Stash} {
		if d != nil {
			d.Files = slices.DeleteFunc(d.Files, func(f store.WordFile) bool {
				_, err := os.Stat(filepath.Join(dir, filepath.Base(f.Stored)))
				return errors.Is(err, os.ErrNotExist)
			})
		}
	}
	var box int64
	if c.Input != nil {
		box = c.Input.ID
	}
	before, err := e.Store.Drafts(id, box)
	if err != nil {
		return left, false, err
	}
	unsent, err := e.Store.Unsent()
	if err != nil {
		return left, false, err
	}
	if left, err = e.Store.ChangeDrafts(id, c); err != nil {
		return left, false, err
	}
	for _, d := range append(before.Stash, before.Input) {
		e.dropDraftFiles(dir, store.HumanWord{Files: d.Files})
	}
	if id != "" {
		return left, (before.Input.ID == 0) != (left.Input.ID == 0), nil
	}
	now, err := e.Store.Unsent()
	return left, !slices.Equal(unsent, now), err
}

// dropDraftFiles removes the word's files that no draft has any more.
func (e *Engine) dropDraftFiles(dir string, w store.HumanWord) {
	names := slices.Clone(w.Images)
	for _, f := range w.Files {
		names = append(names, f.Stored)
	}
	if len(names) == 0 {
		return
	}
	if err := removeUnused(dir, names, e.Store); err != nil {
		e.Report(lang.Errorf("보낸 글이나 지운 글의 첨부 파일을 지우지 못함"), err)
	}
}

func removeUnused(dir string, names []string, db *store.Store) error {
	used, err := db.DraftFiles()
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range names {
		if slices.Contains(used, name) {
			continue
		}
		if rm := root.Remove(name); rm != nil && !errors.Is(rm, os.ErrNotExist) {
			err = errors.Join(err, rm)
		}
	}
	return err
}

// sweepDrafts removes attachments left by a console that stopped before their words were saved or their removal was done.
func sweepDrafts(dir string, db *store.Store) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(entries) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return removeUnused(dir, names, db)
}
