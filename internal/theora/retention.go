package theora

import (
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
		"PUT /api/archives/settings":           a.archiveSettings,
		"POST /api/archives": a.whenReady(a.changeArchives(func(ctx context.Context, item store.ArchiveItem) (int, error) {
			return a.archiveItem(ctx, item, false)
		})),
		"POST /api/archives/restore": a.changeArchives(func(ctx context.Context, item store.ArchiveItem) (int, error) {
			return 0, a.restoreItem(ctx, item)
		}),
		"POST /api/archives/delete": a.deleteArchives,
	} {
		mux.HandleFunc(route, a.jsonHandler(fn))
	}
}

// changeArchives archives or restores several items and says which ones it did, and how many questions on the side went.
// One at work or waiting for an answer stays as it is, and a failure of one does not keep the others from going.
func (a *consoleAPI) changeArchives(change func(context.Context, store.ArchiveItem) (int, error)) endpoint {
	one := func(ctx context.Context, id string) (int, error) {
		defer a.lockItem(id)()
		item, err := a.db.ArchiveItem(id)
		if err != nil {
			return 0, err
		}
		return change(ctx, item)
	}
	return func(r *http.Request) (any, error) {
		var body itemList
		if err := decode(r, &body, 1<<20); err != nil {
			return nil, err
		}
		var failed lang.List
		done, sides := []string{}, 0
		for _, id := range body.IDs {
			if gone, err := one(r.Context(), id); err == nil {
				done, sides = append(done, id), sides+gone
			} else if !errors.Is(err, errActive) {
				failed = append(failed, err)
			}
		}
		a.settingsChanged()
		result := map[string]any{"done": done, "sides": sides}
		if len(failed) > 0 {
			result["error"] = a.language().Error(failed)
		}
		return result, nil
	}
}

func (a *consoleAPI) archives(r *http.Request) (any, error) {
	days, err := a.db.ArchiveDays()
	if err != nil {
		return nil, err
	}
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
		items = append(items, archivedEntry{row.ID, row.Title, row.Repo, archiveKind(row.ID), row.ArchivedAt})
	}
	return map[string]any{"items": items, "days": days}, nil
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
	sides, err := a.archiveItem(r.Context(), item, false)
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
	refresh := r.URL.Query().Get("refresh") == "1"
	if item.ArchivedAt == "" {
		if refresh || r.Method != http.MethodGet {
			return nil
		}
		return a.db.TouchItem(item.ID)
	}
	if refresh {
		return &apiError{409, lang.Errorf("보관된 항목")}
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
		return &apiError{409, lang.Errorf("보관된 항목")}
	}
	return nil
}

func (a *consoleAPI) open(fn endpoint) endpoint {
	return func(r *http.Request) (any, error) {
		unlock := a.lockItem(r.PathValue("id"))
		defer unlock()
		if err := a.openItem(r); err != nil {
			return nil, err
		}
		return fn(r)
	}
}
func (a *consoleAPI) archiveSettings(r *http.Request) (any, error) {
	var body struct {
		Days *int `json:"days"`
	}
	if err := decode(r, &body, 1024); err != nil {
		return nil, err
	}
	if body.Days == nil || *body.Days < 0 {
		return nil, &apiError{400, lang.Errorf("0 이상의 보관 일수가 필요합니다")}
	}
	a.archivePolicyMu.Lock()
	err := a.db.SetArchiveDays(*body.Days)
	a.archivePolicyMu.Unlock()
	if err != nil {
		return nil, err
	}
	defer a.settingsChanged()
	return okResult(a.sweepItems(r.Context(), false))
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
	return a.discard(p, item)
}

// SQLite chooses the authoritative side of an interrupted publish, restore or deletion.
func (p archivePaths) reconcile(ctx context.Context, item store.ArchiveItem, deferPrune bool) error {
	if err := fileio.RemoveAll(p.stage); err != nil {
		return err
	}
	if item.ArchivedAt == "" {
		return errors.Join(removeFile(p.pack), removeFile(p.pack+".cleanup"))
	}
	if _, err := os.Stat(p.pack + ".delete"); err == nil {
		if err = fileio.Rename(p.pack+".delete", p.pack); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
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
		return a.expire(p, item)
	}
	opened, err := time.Parse(time.RFC3339Nano, item.OpenedAt)
	if err != nil {
		return err
	}
	// What still waits for the person stays, however long ago it was opened, and so does what the person put off.
	now := a.conversations.Attentions()[item.ID]
	if after > 0 && time.Since(opened) >= time.Duration(after)*24*time.Hour && now.State != "wait" && now.Until == "" {
		_, err = a.archiveItem(ctx, item, true)
		if errors.Is(err, errActive) {
			return nil
		}
		return err
	}
	return nil
}
func (a *consoleAPI) expire(p archivePaths, item store.ArchiveItem) error {
	at := item.ArchivedAt
	a.archivePolicyMu.Lock()
	defer a.archivePolicyMu.Unlock()
	days, err := a.db.ArchiveDays()
	if err != nil {
		return err
	}
	if days == 0 {
		return nil
	}
	archived, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return err
	}
	if int(time.Since(archived)/(24*time.Hour)) >= days {
		return a.discard(p, item)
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
		var console config.Console
		if console, err = config.ReadConsole(a.home); err != nil {
			errs = append(errs, err)
		} else {
			after = console.ArchiveAfter
		}
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !sweep && item.ArchivedAt == "" {
			continue
		}
		if err := a.sweepOne(ctx, item.ID, sweep, after); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", item.ID, err))
		}
	}
	if sweep {
		errs = append(errs, a.sweepDeleted(), snapshot.PrunePending(ctx, filepath.Join(a.home, "projects")), a.db.Checkpoint())
	}
	return errors.Join(errs...)
}
func (a *consoleAPI) sweepDeleted() error {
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
			id, ok := strings.CutSuffix(entry.Name(), ".tar.gz.delete")
			if !ok || !itemID.MatchString(id) {
				continue
			}
			_, err := a.db.ArchiveItem(id)
			if errors.Is(err, sql.ErrNoRows) {
				err = removeFile(filepath.Join(dir, entry.Name()))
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
