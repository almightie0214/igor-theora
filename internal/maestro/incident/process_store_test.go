package incident

import (
	"context"
	"testing"
)

func TestProcessStoreExclusiveLeaseAndReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	first, err := OpenProcessStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := OpenProcessStore(ctx, dir); err == nil {
		second.Close()
		first.Close()
		t.Fatal("duplicate Maestro writer")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := OpenProcessStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}
