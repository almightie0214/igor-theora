package theora

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

type archivedEntry struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Project    string `json:"project"` // empty without one
	Kind       string `json:"kind"`
	ArchivedAt string `json:"archived_at"`
	Changes    int    `json:"changes,omitempty"` // files that were not committed, which go with it
}

// itemLock orders the operations on one conversation or Task: reads that only look
// share it, everything that writes or moves the item holds it alone.
type itemLock struct {
	sync.RWMutex
	users int // holders and waiters; the entry goes when the last one leaves
}

// Wait only for operations on the same item. The entry lives as long as its users.
func (a *consoleAPI) lockItem(id string) func() { return a.holdItem(id, false) }

func (a *consoleAPI) holdItem(id string, shared bool) func() {
	a.mu.Lock()
	l := a.retaining[id]
	if l == nil {
		l = &itemLock{}
		a.retaining[id] = l
	}
	l.users++
	a.mu.Unlock()
	lock, unlock := l.Lock, l.Unlock
	if shared {
		lock, unlock = l.RLock, l.RUnlock
	}
	lock()
	return func() {
		unlock()
		a.mu.Lock()
		if l.users--; l.users == 0 {
			delete(a.retaining, id)
		}
		a.mu.Unlock()
	}
}

// holdInTurn shares an item with a turn that reads it. It does not outwait the turn, for what holds the item may be waiting
// for that very turn to end.
func (a *consoleAPI) holdInTurn(ctx context.Context, id string) (func(), error) {
	held := make(chan func(), 1)
	a.wg.Go(func() { held <- a.holdItem(id, true) })
	select {
	case release := <-held:
		return release, nil
	case <-ctx.Done():
		a.wg.Go(func() { (<-held)() })
		return nil, ctx.Err()
	}
}

func (a *consoleAPI) archiveRoutes(mux *http.ServeMux) {
	for route, fn := range map[string]endpoint{
		"POST /api/tasks/{id}/archive":         a.whenReady(a.archiveRequest),
		"POST /api/conversations/{id}/archive": a.whenReady(a.archiveRequest),
		"GET /api/archives":                    a.archives,
		"POST /api/archives": a.whenReady(a.changeArchives(func(ctx context.Context, item store.ArchiveItem) (int, error) {
			return a.archiveItem(ctx, item, false)
		}, a.packLater)),
		"POST /api/archives/restore": a.changeArchives(func(ctx context.Context, item store.ArchiveItem) (int, error) {
			return 0, a.restoreItem(ctx, item)
		}, nil),
		"POST /api/archives/delete": a.deleteArchives,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// changeArchives archives or restores several items and says which ones it did, and how many questions on the side went.
// One at work or waiting for an answer stays as it is, and a failure of one does not keep the others from going. then hears
// which ones it did.
func (a *consoleAPI) changeArchives(change func(context.Context, store.ArchiveItem) (int, error), then func(ids ...string)) endpoint {
	one := func(id string) (int, error) {
		a.stopPacking(id)
		defer a.lockItem(id)()
		item, err := a.db.ArchiveItem(id)
		if err != nil {
			return 0, err
		}
		return change(a.ctx, item) // The screen shows them gone or back already, and the person may close it.
	}
	return func(r *http.Request) (any, error) {
		var body itemList
		if err := decode(r, &body, 1<<20); err != nil {
			return nil, err
		}
		var failed lang.List
		done, sides := []string{}, 0
		for _, id := range body.IDs {
			if gone, err := one(id); err == nil {
				done, sides = append(done, id), sides+gone
			} else if !inUse(err) {
				failed = append(failed, err)
			}
		}
		if then != nil {
			then(done...)
		}
		a.settingsChanged()
		result := map[string]any{"done": done, "sides": sides}
		if len(failed) > 0 {
			result["error"] = failed.Error()
		}
		return result, nil
	}
}

func (a *consoleAPI) archives(r *http.Request) (any, error) {
	rows, err := a.db.RetentionItems()
	if err != nil {
		return nil, err
	}
	items := []archivedEntry{}
	for _, row := range rows {
		if row.ArchivedAt == "" {
			continue
		}
		if config.IsPlayground(a.profile, row.Repo) {
			row.Repo = ""
		}
		items = append(items, archivedEntry{row.ID, row.Title, row.Repo, archiveKind(row.ID), row.ArchivedAt, row.Changes})
	}
	return items, nil
}

func (a *consoleAPI) archiveRequest(r *http.Request) (any, error) {
	unlock := a.lockItem(r.PathValue("id"))
	defer unlock()
	item, err := a.db.ArchiveItem(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(r.URL.Path, "/api/tasks/") != (archiveKind(item.ID) == "task") {
		return nil, sql.ErrNoRows
	}
	sides, err := a.archiveItem(a.ctx, item, false) // The screen does not show it any more, and the person may close it.
	if err == nil {
		a.packLater(item.ID)
	}
	a.settingsChanged()
	if _, ok := errors.AsType[*apiError](err); ok {
		return nil, err
	}
	if errors.Is(err, errActive) {
		return nil, &apiError{409, err}
	}
	return map[string]int{"sides": sides}, clientError(err)
}

// Called with the item locked through the subsequent detail read or message write.
func (a *consoleAPI) openItem(r *http.Request) error {
	item, err := a.db.ArchiveItem(r.PathValue("id"))
	if err != nil {
		return err
	}
	if strings.HasPrefix(r.URL.Path, "/api/tasks/") != (archiveKind(item.ID) == "task") {
		return sql.ErrNoRows
	}
	if item.ArchivedAt == "" {
		a.takenUp(item.ID)
		return nil
	}
	err = a.restoreItem(r.Context(), item)
	if err == nil {
		a.settingsChanged()
	}
	return err
}

func (a *consoleAPI) restoreItem(ctx context.Context, item store.ArchiveItem) error {
	if item.ArchivedAt == "" {
		return nil
	}
	p, err := itemPaths(a.home, item)
	if err != nil {
		return err
	}
	if err = p.restore(ctx, a.db, item.PackHash); err != nil {
		return lang.Errorf("%s 되살리기 실패: %w", item.ID, err)
	}
	a.attended(a.conversations.Restored(item.ID))
	return nil
}

// look serves a read of a live item's files beside other reads. An archived item is
// not restored for it: opening the item does that first.
func (a *consoleAPI) look(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		unlock := a.holdItem(r.PathValue("id"), true)
		defer unlock()
		if err := a.checkLive(r); err != nil {
			return nil, err
		}
		return fn(r)
	}
}

func (a *consoleAPI) checkLive(r *http.Request) error {
	item, err := a.db.ArchiveItem(r.PathValue("id"))
	if err != nil {
		return err
	}
	if strings.HasPrefix(r.URL.Path, "/api/tasks/") != (archiveKind(item.ID) == "task") {
		return sql.ErrNoRows
	}
	if item.ArchivedAt != "" {
		return errArchived
	}
	return nil
}

var errArchived = &apiError{409, lang.Errorf("보관된 항목")}

// visit serves an item that a person opens. One in the archive is restored for them, but a live one is only read: it opens
// while a pull goes on. The page asks with refresh to keep up with what it shows already.
func (a *consoleAPI) visit(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		if r.URL.Query().Get("refresh") == "1" {
			return a.look(fn)(r)
		}
		seen, err := a.look(func(r *http.Request) (any, error) {
			if err := a.db.TouchItem(r.PathValue("id")); err != nil {
				return nil, err
			}
			a.takenUp(r.PathValue("id"))
			return fn(r)
		})(r)
		if errors.Is(err, errArchived) {
			return a.open(fn)(r)
		}
		return seen, err
	}
}

func (a *consoleAPI) open(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		a.stopPacking(r.PathValue("id"))
		unlock := a.lockItem(r.PathValue("id"))
		defer unlock()
		if err := a.openItem(r); err != nil {
			return nil, err
		}
		return fn(r)
	}
}

func (a *consoleAPI) deleteArchives(r *http.Request) (any, error) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &body, 1<<20); err != nil {
		return nil, err
	}
	if len(body.IDs) == 0 {
		return nil, &apiError{400, lang.Errorf("지울 항목을 지정하세요")}
	}
	items, err := a.db.RetentionItems()
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, item := range items {
		if item.ArchivedAt != "" && slices.Contains(body.IDs, item.ID) {
			errs = append(errs, a.deleteArchive(r.Context(), item))
		}
	}
	a.settingsChanged()
	return okResult(errors.Join(errs...))
}

func (a *consoleAPI) deleteArchive(ctx context.Context, selected store.ArchiveItem) error {
	a.stopPacking(selected.ID)
	unlock := a.lockItem(selected.ID)
	defer unlock()
	item, err := a.db.ArchiveItem(selected.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.ArchivedAt != selected.ArchivedAt {
		return nil
	}
	if err = checkPending(a.db, item.ID); err != nil {
		return err
	}
	p, err := itemPaths(a.home, item)
	if err != nil {
		return err
	}
	if err = p.reconcile(ctx, item, false); err != nil {
		return err
	}
	return a.discard(ctx, p, item)
}

// SQLite chooses the authoritative side of an interrupted publish, restore or deletion.
func (p archivePaths) reconcile(ctx context.Context, item store.ArchiveItem, deferPrune bool) error {
	if err := fileio.RemoveAll(p.stage); err != nil {
		return err
	}
	if item.ArchivedAt == "" {
		return p.clear()
	}
	if err := p.undelete(); err != nil {
		return err
	}
	if item.PackHash == "" { // What a stopped console wrote of the pack.
		return errors.Join(removeFile(p.pack+".cleanup"), removeFile(p.pack))
	}
	if _, err := os.Stat(p.pack + ".cleanup"); err == nil {
		verified, err := p.verified(item.PackHash)
		if err != nil {
			return err
		}
		if err = verified.Close(); err != nil {
			return err
		}
		return p.cleanup(ctx, deferPrune)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
func (a *consoleAPI) sweepOne(ctx context.Context, id string, sweep bool, after int) error {
	unlock := a.lockItem(id)
	defer unlock()
	item, err := a.db.ArchiveItem(id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	p, err := itemPaths(a.home, item)
	if err != nil {
		return err
	}
	if item.LandingPending {
		return checkPending(a.db, item.ID)
	}
	return a.retain(ctx, p, item, sweep, after)
}

// retain archives what was not opened for so many days, and deletes an archive whose time is up. Zero days archive nothing.
func (a *consoleAPI) retain(ctx context.Context, p archivePaths, item store.ArchiveItem, sweep bool, after int) (err error) {
	a.takenUp(item.ID)
	if sweep || item.ArchivedAt != "" {
		if err = p.reconcile(ctx, item, sweep); err != nil {
			return err
		}
	}
	if item.ArchivedAt != "" {
		if sweep && p.isTask() {
			if err := a.db.CleanArchivedTaskLock(item.ID); err != nil {
				return err
			}
		}
		return a.expire(ctx, p, item)
	}
	opened, err := time.Parse(time.RFC3339Nano, item.OpenedAt)
	if err != nil {
		return err
	}
	if after == 0 || time.Since(opened) < time.Duration(after)*24*time.Hour {
		return nil
	}
	_, err = a.archiveItem(ctx, item, true)
	if stays(err) {
		err = nil
	}
	if conversation.Stays(err) {
		a.mu.Lock()
		a.unarchived[item.ID] = lang.Errorf("‘%s’ 대화를 저절로 보관하지 않고 두었습니다: %w", cmp.Or(item.Title, item.ID), err)
		a.mu.Unlock()
		err = nil
	}
	return err
}

// stays tells whether an item was not archived by itself because it is in use.
func stays(err error) bool { return inUse(err) || errors.Is(err, store.ErrPersonLeft) }

// inUse tells whether something is at work on an item for now: a turn, or a commit or push in its worktree.
func inUse(err error) bool { return errors.Is(err, errActive) || conversation.InUse(err) }

// takenUp stops telling why an item was not archived by itself, for the person has it now or it is looked at again.
func (a *consoleAPI) takenUp(id string) {
	a.mu.Lock()
	_, told := a.unarchived[id]
	delete(a.unarchived, id)
	a.mu.Unlock()
	if told {
		a.settingsChanged()
	}
}

// expire deletes nothing while the settings cannot be read, which the settings screen tells.
func (a *consoleAPI) expire(ctx context.Context, p archivePaths, item store.ArchiveItem) error {
	a.consoleSettingsMu.Lock()
	defer a.consoleSettingsMu.Unlock()
	console, err := config.ReadConsole(a.home)
	if err != nil || console.DeleteAfter == 0 {
		return nil
	}
	archived, err := time.Parse(time.RFC3339Nano, item.ArchivedAt)
	if err != nil {
		return err
	}
	if int(time.Since(archived)/(24*time.Hour)) >= console.DeleteAfter {
		return a.discard(ctx, p, item)
	}
	return nil
}
func (a *consoleAPI) sweepItems(ctx context.Context, sweep bool) error {
	items, err := a.db.RetentionItems()
	if err != nil {
		return err
	}
	var errs []error
	after := 0
	if sweep {
		if console, err := config.ReadConsole(a.home); err == nil {
			after = console.ArchiveAfter
		}
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !sweep && item.ArchivedAt == "" || a.isPacking(item.ID) { // One just archived has nothing to be swept.
			continue
		}
		if err := a.sweepOne(ctx, item.ID, sweep, after); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", item.ID, err))
		}
	}
	if sweep {
		errs = append(errs, a.packLeft(ctx), a.sweepRuns(ctx), a.sweepDeleted(ctx), a.conversations.RemoveCleared(ctx), snapshot.PrunePending(ctx, filepath.Join(a.home, "projects")), a.db.Checkpoint())
	}
	return errors.Join(errs...)
}
func (a *consoleAPI) sweepDeleted(ctx context.Context) error {
	root := filepath.Join(a.home, "archive")
	if err := plainDirectories(a.home, root); err != nil {
		return err
	}
	projects, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, project := range projects {
		if !project.IsDir() {
			continue
		}
		dir := filepath.Join(root, project.Name())
		entries, err := os.ReadDir(dir)
		errs = append(errs, err)
		for _, entry := range entries {
			id, _, _ := strings.Cut(entry.Name(), ".")
			if !strings.HasSuffix(entry.Name(), dead) || !itemID.MatchString(id) {
				continue
			}
			_, err := a.db.ArchiveItem(id)
			if errors.Is(err, sql.ErrNoRows) {
				err = pathsOf(a.home, project.Name(), id).bury(ctx)
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
func (a *consoleAPI) daily(ctx context.Context) {
	for ctx.Err() == nil {
		err := a.sweepItems(ctx, true)
		a.mu.Lock()
		a.retentionErr = err
		a.mu.Unlock()
		a.settingsChanged()
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}
