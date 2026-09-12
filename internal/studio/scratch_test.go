package studio

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestScratchAllocationRequiresExactReservation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	path, err := PlanScratch(root, "work")
	if err != nil {
		t.Fatal(err)
	}
	denied := errors.New("not reserved")
	if _, err = AllocateScratch(ctx, root, "work", func(context.Context, string) error { return denied }); !errors.Is(err, denied) {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("allocation preceded reservation")
	}
	got, err := AllocateScratch(ctx, root, "work", func(_ context.Context, p string) error {
		if p != path {
			t.Fatal("changed planned path")
		}
		return nil
	})
	if err != nil || got != path {
		t.Fatal(got, err)
	}
	if _, err = AllocateScratch(ctx, root, "work", func(context.Context, string) error { return nil }); err == nil {
		t.Fatal("existing scratch reused without reconciliation")
	}
}
