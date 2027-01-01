package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// goingTo is what a project is put back to.
type goingTo struct {
	list []backup // the first that speaks for a file has it
	turn int      // the one whose start this is, 0 for a copy
	copy *undoTurn
	from Undo // that of the copy
}

// undoTurn is a copy of a project as it was right before it was put back. The files and refs are in the backups of its name.
type undoTurn struct {
	Left []string `json:"left"` // the backups that were put back then, by their files
	// Index is what the index of the repository in Top held of the files that changed.
	Top   string                `json:"top,omitempty"`
	Index map[string]indexEntry `json:"index,omitempty"`
}

func copyName(n int) string { return "u" + strconv.Itoa(n) }

func (u undoTurn) left() (list []backup) {
	for _, file := range u.Left {
		if b, ok := backupOf(file); ok {
			list = append(list, b)
		}
	}
	return list
}

var errRestoring = lang.Errorf("이 대화의 파일을 이미 되돌리는 중입니다")

// goBack ends the session, with the commands it left running, before it puts the files back, if it goes to some. What they
// hold now is kept for Undo first. Then talk changes the conversation, given the copy and how many files went back.
func (e *Engine) goBack(ctx context.Context, c store.Conversation, to goingTo, talk func(Undo, int) error) (undo Undo, err error) {
	// Half of it would be left if it ended with the request, and Git's locks with it.
	ctx = context.WithoutCancel(ctx)
	if len(to.list) > 0 {
		if err := e.mayGoBack(c, to.list); err != nil {
			return undo, err
		}
	}
	if !e.halt(c.ID) {
		return undo, errRestoring
	}
	files := 0
	if len(to.list) > 0 {
		undo, files, err = e.filesBack(ctx, c, to)
	}
	if err == nil && talk != nil {
		if err = talk(undo, files); err != nil && undo.N != 0 {
			err = lang.Errorf("파일은 되돌렸고 대화는 그대로임: %w", err)
		}
	}
	if err != nil || talk == nil {
		err = errors.Join(err, e.Store.Settle(c.ID))
	}
	if undo.N != 0 {
		e.FilesChanged(c.Folder)
	}
	e.left(ctx, c, true)
	return undo, errors.Join(err, e.goOn(c.ID))
}

func (e *Engine) filesBack(ctx context.Context, c store.Conversation, to goingTo) (undo Undo, files int, err error) {
	if err := e.Store.ConversationEvent(c.ID, "rewinding", "status", lang.Say("되감는 중")); err != nil {
		return undo, 0, err
	}
	// A Git folder that broke is one that a restore repairs. The files are kept without it.
	whole := e.soundCheckout(ctx, c.Folder)
	e.projects.Lock()
	defer e.projects.Unlock()
	return e.putBack(ctx, c, to, whole)
}

// halt ends the session of a conversation, which starts none before goOn. It refuses one that is halted.
func (e *Engine) halt(id string) bool {
	e.mu.Lock()
	ended := e.haltLocked(id)
	e.mu.Unlock()
	if ended == nil {
		return false
	}
	ended()
	return true
}

// haltLocked gives what waits for the session to end, or nil when the conversation is halted already.
func (e *Engine) haltLocked(id string) (ended func()) {
	if _, busy := e.halted[id]; busy {
		return nil
	}
	e.halted[id] = false
	l := e.active[id]
	if l == nil {
		return func() {}
	}
	l.cancel(errSessionEnd)
	return func() { <-l.done }
}

// mayGoBack refuses to change the files of a project under a commit, another conversation at work or a Task applying changes.
// The same holds for the folders of the files outside that go back with them.
func (e *Engine) mayGoBack(c store.Conversation, list []backup) error {
	folder := folderOf(c)
	index, git, err := e.freeIndex(folder)
	if err != nil {
		return err
	}
	outside, _, err := ownOutside(c.Dir, list)
	if err != nil {
		return err
	}
	_, conversations, tasks, err := e.attendedIn(func(dir string) bool {
		for path := range outside {
			if inside(dir, path) {
				return true
			}
		}
		if git {
			return index.sameRepository(dir) || index.sharesFiles(dir)
		}
		return inside(dir, folder) || inside(folder, dir)
	})
	if err != nil {
		return err
	}
	for _, other := range conversations {
		if other.ID != c.ID && e.working(other.ID) {
			return lang.Errorf("같은 폴더에서 다른 대화가 일하는 중이라 파일을 되돌릴 수 없습니다: %s", other.Title)
		}
	}
	for _, t := range tasks {
		if t.Display == "landing" {
			return lang.Errorf("같은 폴더에 Task를 반영하는 중이라 파일을 되돌릴 수 없습니다: %s", t.Title)
		}
	}
	return nil
}

// putBack changes the files, and takes those that it changes out of what is staged: the next commit would bring back what
// the person took back. What is staged of other files stays. A copy also brings back what was staged of them.
func (e *Engine) putBack(ctx context.Context, c store.Conversation, to goingTo, whole bool) (undo Undo, count int, err error) {
	if to.copy != nil {
		if _, err := os.Stat(undoPath(c.Dir, to.from.N)); err != nil {
			return undo, 0, err // Another screen brought it back.
		}
	}
	files, err := savedFiles(ctx, c.Dir, to.list)
	if err == nil {
		err = e.mayRestoreFiles(c, files)
	}
	if err != nil {
		return undo, 0, err
	}
	changed, err := e.changing(ctx, c, to.list)
	if err != nil {
		return undo, 0, err
	}
	if same, err := nothingBack(ctx, c, to, whole, changed); same || err != nil {
		return undo, 0, err
	}
	index, kept, was, err := e.stagedNow(ctx, c, to, whole, changed)
	if err != nil {
		return undo, 0, err
	}
	if undo, err = e.keepNow(ctx, c, to, files, whole, kept); err != nil {
		return Undo{}, 0, lang.Errorf("지금 파일을 떠 두지 못해 되돌리지 않았습니다: %w", err)
	}
	if err := e.restoreAll(ctx, c, to.list, files); err != nil {
		return undo, 0, err
	}
	if was != nil {
		if err := index.leave(ctx, ofProject(changed), *was); err != nil {
			return undo, len(changed), lang.Errorf("파일은 되돌렸고 스테이지는 맞추지 못함: %w", err)
		}
	}
	if to.copy != nil {
		err = e.copyBack(ctx, c, to, index, kept.Top)
	}
	e.dropUndos(ctx, c)
	return undo, len(changed), err
}

// copyBack stages again what was staged when a copy was made, and forgets the copy that came back.
func (e *Engine) copyBack(ctx context.Context, c store.Conversation, to goingTo, index projectIndex, top string) error {
	if top != "" && to.copy.Top == top {
		if err := index.holdAgain(ctx, to.copy.Index); err != nil {
			return lang.Errorf("파일은 되돌렸고 스테이지는 맞추지 못함: %w", err)
		}
	}
	if err := dropUndo(ctx, c.Dir, to.from, *to.copy, true); err != nil {
		e.Report(lang.Errorf("되살린 기록을 지우지 못함"), err)
	}
	return nil
}

// nothingBack tells that a project is as it would be put back already, so that no copy is made of it. A copy always comes
// back, for it goes with that.
func nothingBack(ctx context.Context, c store.Conversation, to goingTo, whole bool, changed []ChangedFile) (bool, error) {
	git := slices.ContainsFunc(to.list, func(b backup) bool { return !b.files })
	if to.copy != nil || len(changed) > 0 || git && !whole {
		return false, nil
	}
	moves, err := movesOf(ctx, c, to.list)
	return !moves.Moved, err
}

// stagedNow reads what is staged, if the project has Git, and for the copy what the index holds of the files that going
// back changes.
func (e *Engine) stagedNow(ctx context.Context, c store.Conversation, to goingTo, whole bool, changed []ChangedFile) (index projectIndex, kept undoTurn, was *stage, err error) {
	index, git, err := e.freeIndex(folderOf(c))
	if index.prefix != "." && slices.ContainsFunc(to.list, func(b backup) bool { return !b.files }) {
		git = false // The repository of the project is gone, and this is one around it.
	}
	if index.prefix == "." && !whole {
		git = false // It broke, and nothing can be read of it.
	}
	if err != nil || !git {
		return index, kept, nil, err
	}
	kept.Top = index.repository()
	if kept.Index, err = index.held(ctx, ofProject(changed), to.copy); err != nil {
		return index, kept, nil, err
	}
	s, err := index.stage(ctx)
	return index, kept, &s, err
}

// ofProject leaves out the files outside. What is staged of these is not touched: others stage there too.
func ofProject(files []ChangedFile) []ChangedFile {
	return slices.DeleteFunc(slices.Clone(files), func(f ChangedFile) bool { return !filepath.IsLocal(filepath.FromSlash(f.Path)) })
}

// changing lists the files that going back changes.
func (e *Engine) changing(ctx context.Context, c store.Conversation, to []backup) ([]ChangedFile, error) {
	d, err := e.goingBack(c, to)
	if err != nil {
		return nil, err
	}
	paths, _, end, _, err := d.read(ctx, "", 0)
	files := make([]ChangedFile, len(paths))
	for i, p := range paths {
		files[i].Path = p
		if end[p].missing {
			files[i].Kind = "gone"
		}
	}
	return files, err
}

// savedFiles reads what backups of single files hold, of each file the first. Of those outside only what ownOutside gives
// goes back.
func savedFiles(ctx context.Context, dir string, list []backup) (map[string]turnFile, error) {
	files, _, err := ownOutside(dir, list)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, f := range files {
		if f.Blob != "" {
			ids = append(ids, f.Blob)
		}
	}
	blobs, err := snapshot.ReadBlobs(ctx, filepath.Join(dir, "turns.git"), ids, math.MaxInt64)
	if err != nil {
		return nil, err
	}
	for path, f := range files {
		if f.Blob != "" && f.Mode&os.ModeSymlink != 0 {
			files[path] = turnFile{Link: string(blobs[f.Blob].Data)}
		} else if f.Blob != "" {
			files[path] = turnFile{Data: blobs[f.Blob].Data, Mode: f.Mode}
		}
	}
	for _, b := range list {
		if !b.files || b.outside {
			continue
		}
		saved := map[string]turnFile{}
		if _, err := fileio.ReadJSON(b.path(dir), &saved, false); err != nil {
			return nil, err
		}
		for path, f := range saved {
			if _, first := files[path]; !first {
				files[path] = f
			}
		}
	}
	return files, nil
}

// ownOutside gives what the files outside held before some turns, going back no further than somebody else's change, and the
// files that stay because one came after the last of these turns.
func ownOutside(dir string, list []backup) (files map[string]turnFile, stay []string, err error) {
	found := map[string][]turnFile{} // what each turn that changed the file found there
	for _, b := range list {
		if !b.outside {
			continue
		}
		saved := map[string]turnFile{}
		if _, err := fileio.ReadJSON(b.path(dir), &saved, false); err != nil {
			return nil, nil, err
		}
		for path, f := range saved {
			found[path] = append(found[path], f)
		}
	}
	files = map[string]turnFile{}
	for path, turns := range found {
		now, err := captureTurnFile(path)
		if errors.Is(err, errNotFile) {
			stay = append(stay, path)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		name := contentName(now)
		if i := ownSince(turns, name); i >= 0 {
			files[path] = turns[i]
		} else if contentName(turns[0]) != name {
			stay = append(stay, path)
		}
	}
	return files, stay, nil
}

// ownSince picks, of the turns that changed a file, the first from which on nobody else did. It is less than 0 when somebody
// else changed it after the last, or all of them went back already.
func ownSince(turns []turnFile, now string) int {
	i := len(turns) - 1 // the last that left it as it is now: those after it went back already
	for i >= 0 && turns[i].Left != nil && *turns[i].Left != now {
		i--
	}
	for i > 0 && turns[i-1].Left != nil && *turns[i-1].Left == contentName(turns[i]) {
		i--
	}
	return i
}

// keepNow writes down what a project holds before it is put back, by the same means and of the same files.
func (e *Engine) keepNow(ctx context.Context, c store.Conversation, to goingTo, files map[string]turnFile, whole bool, kept undoTurn) (undo Undo, err error) {
	n, err := nextUndo(c.Dir)
	if err != nil {
		return undo, err
	}
	name := copyName(n)
	// One of this number was never finished.
	if err := dropBackup(ctx, c.Dir, name); err != nil {
		return undo, err
	}
	take := (*snapshot.Repo).CaptureFiles
	if whole {
		take = (*snapshot.Repo).CaptureTurn
	}
	for _, b := range to.list {
		kept.Left = append(kept.Left, filepath.Base(b.path(c.Dir)))
		if b.files || err != nil {
			continue
		}
		var turn snapshot.Turn
		if turn, err = readTurn(c.Dir, b); err != nil {
			continue
		}
		var saved map[string]snapshot.File
		if saved, err = snapshot.SavedFiles(ctx, filepath.Join(c.Dir, "turns.git"), turn.Tree); err == nil {
			err = capture(ctx, c, name, snapshot.Scope{Tracked: slices.Collect(maps.Keys(saved)), Excludes: turn.Excludes}, take)
		}
	}
	if err == nil && len(files) > 0 {
		err = keepFiles(fileTurnPath(c.Dir, name), files)
	}
	undo = Undo{N: n, At: undoTime(), Turn: to.turn}
	if err == nil {
		_, err = saveUndo(c.Dir, undo, kept)
	}
	if err != nil {
		err = errors.Join(err, dropBackup(ctx, c.Dir, name))
	}
	return undo, err
}

func keepFiles(manifest string, files map[string]turnFile) (err error) {
	now := map[string]turnFile{}
	for path := range files {
		if now[path], err = captureTurnFile(path); err != nil {
			return err
		}
	}
	data, err := json.Marshal(now)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		return err
	}
	return fileio.WriteFile(manifest, data, 0600)
}

func readTurn(dir string, b backup) (turn snapshot.Turn, err error) {
	_, err = fileio.ReadJSON(b.path(dir), &turn, false)
	return turn, err
}

// dropBackup deletes what is kept under a name.
func dropBackup(ctx context.Context, dir, name string) error {
	errs := []error{snapshot.DropTurn(ctx, filepath.Join(dir, "turns.git"), name)}
	for _, path := range []string{turnPath(dir, name), fileTurnPath(dir, name)} {
		if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// restoreAll puts back the Git backup, and then the files that others know better.
func (e *Engine) restoreAll(ctx context.Context, c store.Conversation, list []backup, files map[string]turnFile) error {
	for _, b := range list {
		if b.files {
			continue
		}
		r, turn, err := openTurn(ctx, c, b)
		if err != nil {
			return err
		}
		if err := r.RestoreTurn(ctx, b.name, turn); err != nil {
			return err
		}
		break
	}
	if err := e.mayRestoreFiles(c, files); err != nil {
		return err
	}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if err := files[path].restore(path); err != nil {
			return err
		}
	}
	return nil
}

// moves tells what the Git backup among some would change in the project's Git.
func (e *Engine) moves(ctx context.Context, c store.Conversation, list []backup) (snapshot.Moves, error) {
	if !e.soundCheckout(ctx, c.Folder) {
		return snapshot.Moves{}, nil // It is made anew.
	}
	return movesOf(ctx, c, list)
}

func movesOf(ctx context.Context, c store.Conversation, list []backup) (snapshot.Moves, error) {
	i := slices.IndexFunc(list, func(b backup) bool { return !b.files })
	if i < 0 {
		return snapshot.Moves{}, nil
	}
	r, turn, err := openTurn(ctx, c, list[i])
	if err != nil {
		return snapshot.Moves{}, err
	}
	return r.TurnMoves(ctx, list[i].name, turn)
}

func openTurn(ctx context.Context, c store.Conversation, b backup) (*snapshot.Repo, snapshot.Turn, error) {
	turn, err := readTurn(c.Dir, b)
	if err != nil {
		return nil, turn, err
	}
	r, err := snapshot.Open(ctx, c.Folder, filepath.Join(c.Dir, "turns.git"), "refs/snapshots/"+b.name, turn.Excludes)
	return r, turn, err
}

// mayRestoreFiles finds out before any file is written that all may be, and makes the folders that are gone.
func (e *Engine) mayRestoreFiles(c store.Conversation, files map[string]turnFile) error {
	folder := folderOf(c)
	var paths []string
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if _, err := os.Stat(filepath.Dir(path)); files[path].Missing && absent(err) {
			delete(files, path) // It is gone with its folder.
			continue
		}
		if err := makeFolder(folder, displayPath(folder, path)); err != nil {
			return err
		}
		paths = append(paths, path)
	}
	return e.checkRestore(c, paths...)
}
