package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// FileEffect records filesystem changes separately from semantic Tool success.
// A failed create may have made parents, and an interrupted syscall is unknown.
type FileEffect struct {
	State       string
	Directories []string
}

type fileEffectKey struct{}
type fileEffectTrace struct {
	effect FileEffect
	record func(string, string) error
}

func fileTrace(ctx context.Context) *fileEffectTrace {
	t, _ := ctx.Value(fileEffectKey{}).(*fileEffectTrace)
	return t
}

func fileBoundary(ctx context.Context, phase, path string) error {
	if t := fileTrace(ctx); t != nil && t.record != nil {
		return t.record(phase, path)
	}
	return nil
}

func fileChanged(ctx context.Context, state, directory string) {
	if t := fileTrace(ctx); t != nil {
		if t.effect.State != "unknown" && (state != "directories" || t.effect.State != "files") {
			t.effect.State = state
		}
		if directory != "" {
			t.effect.Directories = append(t.effect.Directories, directory)
		}
	}
}

var errFileUnknown = errors.New("file effect unknown")

// Preflight validates all existing components before creating any parent.
// Root confinement and create-only open retain the single trusted writer contract.
func createWorkspaceParents(ctx context.Context, root *os.Root, name string) error {
	if err := patchPath(root, name, true); err != nil {
		return err
	}
	prefix := ""
	parts := strings.Split(name, "/")
	for _, part := range parts[:len(parts)-1] {
		prefix = filepath.Join(prefix, part)
		if err := createWorkspaceParent(ctx, root, prefix); err != nil {
			return err
		}
	}
	return nil
}

func createWorkspaceParent(ctx context.Context, root *os.Root, path string) error {
	info, err := root.Lstat(path)
	if err == nil {
		if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return errors.New("parent must be an unlinked directory")
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = fileBoundary(ctx, "mkdir_started", path); err != nil {
		return err
	}
	if err = root.Mkdir(path, 0700); err != nil {
		return err
	}
	fileChanged(ctx, "directories", path)
	if err = fileBoundary(ctx, "directory_created", path); err != nil {
		return errors.Join(errFileUnknown, err)
	}
	return nil
}
