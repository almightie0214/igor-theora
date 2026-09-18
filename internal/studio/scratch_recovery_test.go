package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestScratchReopenRetainsOriginalFilesAndAuthority(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	allow := func(context.Context, string) error { return nil }
	path, err := AllocateScratch(ctx, root, "work", allow)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(path, "partial-output")
	if err = os.WriteFile(file, []byte("retained work"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReopenScratch(ctx, root, "work", allow)
	if err != nil || got != path {
		t.Fatal(got, err)
	}
	content, err := os.ReadFile(file)
	if err != nil || string(content) != "retained work" {
		t.Fatal(string(content), err)
	}
	denied := errors.New("current claim revoked")
	if _, err = ReopenScratch(ctx, root, "work", func(context.Context, string) error { return denied }); !errors.Is(err, denied) {
		t.Fatal("receipt became execution authority", err)
	}
}

func TestScratchReopenRejectsReplacedDirectory(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	allow := func(context.Context, string) error { return nil }
	path, err := AllocateScratch(ctx, root, "work", allow)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(path, ".studio-scratch.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, path+"-original"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, ".studio-scratch.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = ReopenScratch(ctx, root, "work", allow); !errors.Is(err, ErrConflict) {
		t.Fatal("copied receipt authorized a different directory", err)
	}
}

func TestScratchReopenRejectsUnsealedAllocation(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	path, err := PlanScratch(root, "work")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = ReopenScratch(ctx, root, "work", func(context.Context, string) error { return nil }); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unproven allocation adopted", err)
	}
}

func TestScratchReopenRechecksIdentityAfterAuthorization(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	allow := func(context.Context, string) error { return nil }
	path, err := AllocateScratch(ctx, root, "work", allow)
	if err != nil {
		t.Fatal(err)
	}
	swap := func(context.Context, string) error {
		if err := os.Rename(path, path+"-retained"); err != nil {
			return err
		}
		return os.Mkdir(path, 0700)
	}
	if _, err = ReopenScratch(ctx, root, "work", swap); !errors.Is(err, ErrConflict) {
		t.Fatal("directory replacement during authorization was adopted", err)
	}
	if _, err = os.Stat(filepath.Join(path+"-retained", ".studio-scratch.json")); err != nil {
		t.Fatal("original receipt was removed", err)
	}
}

func TestScratchSealFailureCannotAuthorizeReopen(t *testing.T) {
	ctx, root := t.Context(), t.TempDir()
	denied, calls := errors.New("lease revoked before receipt"), 0
	authorize := func(context.Context, string) error {
		calls++
		if calls > 1 {
			return denied
		}
		return nil
	}
	if _, err := AllocateScratch(ctx, root, "work", authorize); !errors.Is(err, denied) {
		t.Fatal("scratch sealed after revocation", err)
	}
	path, err := PlanScratch(root, "work")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("unsettled allocation was removed", err)
	}
	if _, err = ReopenScratch(ctx, root, "work", func(context.Context, string) error { return nil }); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unsealed directory became an owner receipt", err)
	}
}
