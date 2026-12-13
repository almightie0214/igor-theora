package conversation

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// leftover shows the conversation what its ended session could not clean up.
func (l *live) leftover(err error) {
	if err == nil {
		return
	}
	line := "세션 정리 실패: " + err.Error()
	l.sandboxNotice(line, err)
}

func (e *Engine) GrantTicket(err error) string {
	denied, ok := errors.AsType[*sandbox.AccessDenied](err)
	if !ok {
		return ""
	}
	ticket := rand.Text()
	e.grants.Store(ticket, denied)
	return ticket
}

// Browsers can redeem a reported failure, never supply an elevation path.
func (e *Engine) GrantAccess(ticket string) error {
	value, ok := e.grants.LoadAndDelete(ticket)
	if !ok {
		return errors.New("이미 처리했거나 만료된 권한 요청")
	}
	if err := value.(*sandbox.AccessDenied).Grant(); err != nil {
		e.grants.Store(ticket, value)
		return err
	}
	return nil
}

func (l *live) sandboxNotice(line string, cause error) {
	if record := l.Store.ConversationEvent(l.c.ID, "notice", "turn", line, map[string]string{"text": line, "grant": l.GrantTicket(cause)}); record != nil {
		fmt.Fprintln(os.Stderr, line, record)
	}
}

// Sweep only releases the exact roots recorded before sandbox startup.
func Sweep(ctx context.Context, home string) error {
	return errors.Join(sweepBoxes(ctx, filepath.Join(home, "sandbox")), sweepWorkers(filepath.Join(home, "projects")))
}

func sweepBoxes(ctx context.Context, boxes string) error {
	entries, err := os.ReadDir(boxes)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		dir := filepath.Join(boxes, entry.Name())
		if !entry.IsDir() {
			err = errors.Join(err, fileio.RemoveAll(dir))
			continue
		}
		err = errors.Join(err, sweepBox(ctx, dir))
	}
	if err != nil {
		return err
	}
	return fileio.RemoveAll(boxes)
}

func sweepBox(ctx context.Context, dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, scopeRecord))
	if errors.Is(err, os.ErrNotExist) {
		return fileio.RemoveAll(dir)
	}
	if err != nil {
		return err
	}
	var scope writeScope
	if err = json.Unmarshal(data, &scope); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	var marks []string
	data, err = os.ReadFile(filepath.Join(dir, placeholderRecord))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(data) > 0 {
		marks = strings.Split(string(data), "\n")
	}
	return removeBox(ctx, dir, scope.paths(), marks, false)
}

func sweepWorkers(root string) error {
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("잘못된 프로젝트 폴더: %s", root)
	}
	// Walk only projects/<project>/conversations/<id>. Glob would suppress
	// permission errors, and a linked intermediate directory must not be followed.
	walk := fs.WalkDir(os.DirFS(root), ".", func(path string, d fs.DirEntry, readErr error) error {
		if readErr != nil {
			if !errors.Is(readErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("%s: %w", root, readErr))
			}
			return nil
		}
		if !d.IsDir() || path == "." {
			return nil
		}
		switch strings.Count(path, "/") {
		case 1:
			if d.Name() != "conversations" {
				return fs.SkipDir
			}
		case 2:
			dir := filepath.Join(root, filepath.FromSlash(path))
			err = errors.Join(err, fileio.RemoveAll(filepath.Join(dir, "workers")), fileio.RemoveAll(filepath.Join(dir, "readers")))
			return fs.SkipDir
		}
		return nil
	})
	return errors.Join(err, walk)
}
