package engine

import (
	"github.com/almightie0214/igor-theora/core/store"
	"path/filepath"
	"testing"
)

func reopenDesignQueue(t *testing.T, f *fixture) {
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	var err error
	f.db, err = store.Open(filepath.Join(f.dir, ".theora", "data", "core.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	f.deps.Store = f.db
	f.e = New(f.deps)
	if err = f.e.resetDesigner(f.ctx); err != nil {
		t.Fatal(err)
	}
}
