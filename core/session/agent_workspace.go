package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// A native command is not running in srt. Do not infer safety from the
// agent's title or approve arbitrary command strings based on a prefix.
func safeCommand(command string) bool {
	switch strings.TrimSpace(command) {
	case "pwd", "ls", "ls -la":
		return true
	}
	return false
}

func localPath(root, path string) bool {
	if path == "" {
		return false
	}
	for part := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if part == ".." {
			return false
		}
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return false
		}
		path = rel
	}
	if !filepath.IsLocal(path) || strings.ContainsAny(path, ":\x00") {
		return false
	}
	current := root
	for part := range strings.SplitSeq(filepath.ToSlash(path), "/") {
		if strings.EqualFold(strings.TrimRight(part, " ."), ".git") {
			return false
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func (s *conversation) agentDir(ctx context.Context) (string, func() error, error) {
	if !filepath.IsAbs(s.WorkDir) {
		return "", nil, lang.Errorf("CLI 작업 폴더가 필요합니다")
	}
	switch s.Role {
	case "orchestrator", "reader":
		dir, err := os.MkdirTemp(s.WorkDir, "empty-dir-")
		if err != nil {
			return "", nil, err
		}
		return dir, func() error { return fileio.RemoveAll(dir) }, nil
	case "reviewer":
		// A piece review otherwise shares a live workspace with implementers.
		dir, err := os.MkdirTemp(filepath.Dir(s.WorkDir), "review-")
		if err != nil {
			return "", nil, err
		}
		clean := func() error { return fileio.RemoveAll(dir) }
		if err = os.CopyFS(dir, os.DirFS(s.WorkDir)); err != nil {
			return "", nil, errors.Join(err, clean())
		}
		before, err := fingerprint(ctx, dir)
		if err != nil {
			return "", nil, errors.Join(err, clean())
		}
		return dir, func() error {
			after, err := fingerprint(ctx, dir)
			if err == nil && before != after {
				err = lang.Errorf("검토 모델이 후보 사본을 변경했습니다. 검토 결과를 폐기합니다")
			}
			return errors.Join(err, clean())
		}, nil
	}
	return s.WorkDir, func() error { return nil }, nil
}
func fingerprint(ctx context.Context, root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q:%d:%d:", path, info.Mode(), info.Size())
		if d.IsDir() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			fmt.Fprintf(h, "%q", link)
			return err
		}
		if !info.Mode().IsRegular() {
			return lang.Errorf("리뷰 사본의 특수 파일: %s", path)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(h, f)
		return errors.Join(err, f.Close())
	})
	return string(h.Sum(nil)), err
}
