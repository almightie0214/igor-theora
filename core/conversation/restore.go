package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
		name, files := strings.CutSuffix(file, ".files.json")
		if !files {
			name = strings.TrimSuffix(file, ".json")
		}
		seq, _ := strconv.Atoi(name)
		list = append(list, backup{name, seq, files})
	}
	return list
}

var errRestoring = lang.Errorf("이 대화의 파일을 이미 되돌리는 중입니다")

// RestoreTurn puts the files of a project back as they were before a turn, and with a Git backup its branches too.
// It gives the number of what brings them back.
func (e *Engine) RestoreTurn(ctx context.Context, id string, seq int) (int, error) {
	c, err := e.Store.Conversation(id)
	if err != nil {
		return 0, err
	}
	list, err := backupsNamed(c.Dir, strconv.Itoa(seq))
	if err != nil {
		return 0, err
	}
	return e.goBack(ctx, c, goingTo{list: list, turn: seq})
}

// goBack ends the session, with the commands it left running, before it puts the files back. What they hold now is kept
// for Undo first.
func (e *Engine) goBack(ctx context.Context, c store.Conversation, to goingTo) (undo int, err error) {
	if len(to.list) == 0 {
		return 0, os.ErrNotExist
	}
	// Half of it would be left if it ended with the request, and Git's locks with it.
	ctx = context.WithoutCancel(ctx)
	if err := e.mayGoBack(c); err != nil {
		return 0, err
	}
	if !e.halt(c.ID) {
		return 0, errRestoring
	}
	// A Git folder that broke is one that a restore repairs. The files are kept without it.
	whole, _ := e.wholeCheckout(ctx, c.Repo)
	e.projects.Lock()
	undo, err = e.putBack(ctx, c, to, whole)
	e.projects.Unlock()
	e.changedFiles(ctx, c)
	return undo, errors.Join(err, e.goOn(c.ID))
}

// halt ends the session of a conversation, which starts none before goOn. It refuses one that is halted.
func (e *Engine) halt(id string) bool {
	e.mu.Lock()
	if _, busy := e.halted[id]; busy {
		e.mu.Unlock()
		return false
	}
	e.halted[id] = false
	l := e.active[id]
	if l != nil {
		l.cancel(errSessionEnd)
	}
	e.mu.Unlock()
	if l != nil {
		<-l.done
	}
	return true
}

// mayGoBack refuses to change the files of a project under a commit, another conversation at work or a Task that lands.
func (e *Engine) mayGoBack(c store.Conversation) error {
	project := projectFolder(c)
	index, git, err := e.freeIndex(project)
	if err != nil {
		return err
	}
	_, conversations, tasks, err := e.attendedIn(func(dir string) bool {
		if git {
			return index.sameRepository(dir)
		}
		return inside(dir, project) || inside(project, dir)
	})
	if err != nil {
		return err
	}
	for _, other := range conversations {
		if other.ID != c.ID && e.working(other.ID) {
			return lang.Errorf("같은 폴더에서 다른 대화가 일하는 중이라 파일을 되돌리지 않았습니다: %s", other.Title)
		}
	}
	for _, t := range tasks {
		if t.Display == "landing" {
			return lang.Errorf("같은 폴더에 Task를 반영하는 중이라 파일을 되돌리지 않았습니다: %s", t.Title)
		}
	}
	return nil
}

// putBack changes the files, and takes those that it changes out of what is staged: the next commit would bring back what
// the person took back. What is staged of other files stays. A copy also brings back what was staged of them.
func (e *Engine) putBack(ctx context.Context, c store.Conversation, to goingTo, whole bool) (undo int, err error) {
	if to.copy != nil {
		if _, err := os.Stat(undoPath(c.Dir, to.from.N)); err != nil {
			return 0, err // Another screen brought it back.
		}
	}
	files, err := savedFiles(c.Dir, to.list)
	if err == nil {
		err = e.mayRestoreFiles(projectFolder(c), files)
	}
	if err != nil {
		return 0, err
	}
	index, kept, changed, err := e.stagedNow(ctx, c, to)
	if err != nil {
		return 0, err
	}
	if undo, err = e.keepNow(ctx, c, to, files, whole, kept); err != nil {
		return 0, lang.Errorf("지금 파일을 떠 두지 못해 되돌리지 않았습니다: %w", err)
	}
	if err := e.restoreAll(ctx, c, to.list, files); err != nil {
		return undo, err
	}
	err = index.leave(ctx, changed)
	if err == nil && to.copy != nil && kept.Top != "" && to.copy.Top == kept.Top {
		err = index.holdAgain(ctx, to.copy.Index)
	}
	if err != nil {
		return undo, lang.Errorf("파일은 되돌렸고 스테이지는 맞추지 못함: %w", err)
	}
	if to.copy != nil {
		if err := dropUndo(ctx, c.Dir, to.from, *to.copy, true); err != nil {
			e.Report(lang.Textf("되살린 기록을 지우지 못함"), err)
		}
	}
	e.dropUndos(ctx, c)
	return undo, nil
}

// stagedNow reads what is staged of the files that going back changes, for the copy made before it.
func (e *Engine) stagedNow(ctx context.Context, c store.Conversation, to goingTo) (index projectIndex, kept undoTurn, changed []ChangedFile, err error) {
	index, git, err := e.freeIndex(projectFolder(c))
	if index.prefix != "." && slices.ContainsFunc(to.list, func(b backup) bool { return !b.files }) {
		git = false // The repository of the project is gone, and this is one around it.
	}
	if err != nil || !git {
		return index, kept, nil, err
	}
	if changed, err = e.changing(ctx, c, to.list); err != nil {
		return index, kept, nil, err
	}
	kept.Top = index.repository()
	kept.Index, err = index.held(ctx, changed, to.copy)
	return index, kept, changed, err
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

// savedFiles reads what backups of single files hold, of each file the first.
func savedFiles(dir string, list []backup) (map[string]turnFile, error) {
	files := map[string]turnFile{}
	for _, b := range list {
		if !b.files {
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

// keepNow writes down what a project holds before it is put back, by the same means and of the same files.
func (e *Engine) keepNow(ctx context.Context, c store.Conversation, to goingTo, files map[string]turnFile, whole bool, kept undoTurn) (int, error) {
	n, err := nextUndo(c.Dir)
	if err != nil {
		return 0, err
	}
	name := copyName(n)
	// One of this number was never finished.
	if err := dropBackup(ctx, c.Dir, name); err != nil {
		return 0, err
	}
	for _, b := range to.list {
		kept.Left = append(kept.Left, filepath.Base(b.path(c.Dir)))
		if b.files || err != nil {
			continue
		}
		var turn snapshot.Turn
		if turn, err = readTurn(c.Dir, b); err == nil {
			err = capture(ctx, c, name, turn.Excludes, whole)
		}
	}
	if err == nil && len(files) > 0 {
		err = keepFiles(fileTurnPath(c.Dir, name), files)
	}
	if err == nil {
		_, err = saveUndo(c.Dir, Undo{N: n, At: undoTime(), Turn: to.turn}, kept)
	}
	if err != nil {
		err = errors.Join(err, dropBackup(ctx, c.Dir, name))
	}
	return n, err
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
	project := projectFolder(c)
	if err := e.mayRestoreFiles(project, files); err != nil {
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
	i := slices.IndexFunc(list, func(b backup) bool { return !b.files })
	if whole, err := e.wholeCheckout(ctx, c.Repo); i < 0 || err != nil || !whole {
		return snapshot.Moves{}, nil // It is made anew.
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
	r, err := snapshot.Open(ctx, c.Repo, filepath.Join(c.Dir, "turns.git"), "refs/snapshots/"+b.name, turn.Excludes)
	return r, turn, err
}

// mayRestoreFiles finds out before any file is written that all may be, and makes the folders that are gone.
func (e *Engine) mayRestoreFiles(project string, files map[string]turnFile) error {
	var paths []string
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if _, err := os.Stat(filepath.Dir(path)); files[path].Missing && absent(err) {
			delete(files, path) // It is gone with its folder.
			continue
		}
		if err := makeFolder(project, displayPath(project, path)); err != nil {
			return err
		}
		paths = append(paths, path)
	}
	return e.checkRestore(project, paths...)
}
