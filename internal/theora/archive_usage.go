package theora

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Reports and schedules may ask for the same pack at once. Keep file access
// under the same lock as restore/delete, and only for the item being read.
func (a *consoleAPI) indexUsage(ctx context.Context, ids []string) (map[string]string, error) {
	failures := map[string]string{}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := a.indexItemUsage(id); err != nil {
			failures[id] = a.language().Error(err)
		}
	}
	return failures, ctx.Err()
}

func (a *consoleAPI) indexItemUsage(id string) (err error) {
	defer a.lockItem(id)()
	item, err := a.db.UncountedArchive(id)
	if err != nil || item.ID == "" {
		return err
	}
	p, err := itemPaths(a.home, item)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = lang.Errorf("%s: %w", p.pack, err)
		}
	}()
	file, err := p.verified(item.PackHash)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	// The pack digest covers the entire file. The rows come first; no need
	// to extract the worktree, repository or attachments to count calls.
	tr := tar.NewReader(gz)
	h, err := tr.Next()
	if errors.Is(err, io.EOF) || err == nil && (h.Name != "rows.jsonl" || !p.validHeader(h)) {
		return lang.Errorf("%s 보관 파일에 본문 행이 없음", id)
	}
	if err != nil {
		return err
	}
	return a.db.IndexUsage(item, tr)
}
