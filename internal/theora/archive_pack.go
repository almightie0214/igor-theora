package theora

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
	"github.com/almightie0214/igor-theora/core/store"
)

// packing compresses one archived item, for which nobody waits.
type packing struct {
	ctx  context.Context
	stop context.CancelFunc
}

// packSlots bounds how many items are compressed at once. Each keeps one processor busy, and half of them stay free for
// what the person does meanwhile.
func packSlots() chan struct{} { return make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2)) }

// packLater compresses items that the person just archived.
func (a *consoleAPI) packLater(ids ...string) {
	var wg sync.WaitGroup
	tasks := false
	for _, id := range ids {
		tasks = tasks || archiveKind(id) == "task"
		a.startPacking(a.ctx, &wg, id)
	}
	a.wg.Go(func() {
		wg.Wait()
		if tasks {
			if err := snapshot.PrunePending(a.ctx, filepath.Join(a.home, "projects")); err != nil && a.ctx.Err() == nil {
				a.output.report(lang.Errorf("보관한 Task의 스냅샷을 정리하지 못함"), err)
			}
		}
		a.settingsChanged()
	})
}

// packLeft compresses all that is archived but not compressed yet: what was archived by itself just now, what failed before
// and what a console left that stopped meanwhile.
func (a *consoleAPI) packLeft(ctx context.Context) error {
	items, err := a.db.RetentionItems()
	var wg sync.WaitGroup
	for _, item := range items {
		if item.ArchivedAt != "" && item.PackHash == "" {
			a.startPacking(ctx, &wg, item.ID)
		}
	}
	wg.Wait()
	return err
}

// startPacking compresses an item when its turn comes, unless that goes on already.
func (a *consoleAPI) startPacking(ctx context.Context, wg *sync.WaitGroup, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.packing[id] != nil {
		return
	}
	p := &packing{}
	p.ctx, p.stop = context.WithCancel(ctx)
	a.packing[id] = p
	wg.Go(func() {
		item, err := a.pack(p.ctx, id)
		stopped := p.ctx.Err() != nil
		p.stop()
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.packing[id] == p {
			delete(a.packing, id)
		}
		if err != nil && !stopped { // What was stopped and did not come back is compressed another time.
			a.unpacked[id] = lang.Errorf("보관한 ‘%s’의 파일을 압축하지 못해 그대로 두었습니다. 하루 안에 다시 압축합니다: %w", cmp.Or(item.Title, id), err)
		} else {
			delete(a.unpacked, id)
		}
	})
}

// stopPacking is for who wants the item back or gone, and takes it for themselves right after.
func (a *consoleAPI) stopPacking(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.packing[id]; p != nil {
		p.stop()
		delete(a.packing, id)
	}
	delete(a.unpacked, id)
}

func (a *consoleAPI) isPacking(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.packing[id] != nil
}

func (a *consoleAPI) pack(ctx context.Context, id string) (item store.ArchiveItem, err error) {
	select {
	case a.packSlots <- struct{}{}:
		defer func() { <-a.packSlots }()
	case <-ctx.Done():
		return item, ctx.Err()
	}
	// Screens may ask for it meanwhile, and hear that it is archived.
	defer a.holdItem(id, true)()
	item, err = a.db.ArchiveItem(id)
	if errors.Is(err, sql.ErrNoRows) { // It was deleted.
		return item, nil
	}
	if err != nil || item.ArchivedAt == "" || item.PackHash != "" {
		return item, err
	}
	p, err := itemPaths(a.home, item)
	if err != nil {
		return item, err
	}
	return item, p.compress(ctx, a.db)
}
