package conversation

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// A model-only turn uses neither workers nor reader transcripts. Claim their
// shared directories only at first use, after any preceding sweep has left.
func (x *executor) claimFolders(ctx context.Context) error {
	if err := x.l.WaitForFolders(ctx); err != nil {
		return err
	}
	x.folders.Do(func() {
		x.releaseFolders = x.l.reserveFolders()
		x.l.leftover(fileio.RemoveAll(filepath.Join(x.l.c.Dir, "readers")))
	})
	return nil
}

// Local MCP servers may start concurrently. A canceled wait must not
// prevent a later turn of this session from opening the host worker.
// Once it runs, only shutdown closes it: a session that ends stops its background commands through it first.
func (x *executor) ensureHost(ctx context.Context) error {
	if err := x.claimFolders(ctx); err != nil {
		return err
	}
	x.hostMu.Lock()
	defer x.hostMu.Unlock()
	if x.host != nil {
		return nil
	}
	l := x.l
	dir := filepath.Join(l.c.Dir, "workers", time.Now().UTC().Format("20060102T150405.000000000"))
	life, cancel := context.WithCancel(context.WithoutCancel(x.life))
	end := context.AfterFunc(x.life, cancel)
	worker, err := sandbox.StartHost(life, l.Worker, l.c.Folder, dir, x.stall)
	end()
	if err != nil {
		cancel()
		drop := fileio.RemoveAll(dir)
		l.leftover(drop)
		return errors.Join(err, drop)
	}
	x.host, x.hostDir, x.endHost = worker, dir, cancel
	x.watchJobs(worker)
	return nil
}

func (x *executor) Spawn(argv []string, env map[string]string, logName string, stderr func([]byte)) (io.ReadWriteCloser, string, error) {
	if err := x.ensureHost(x.life); err != nil {
		return nil, "", err
	}
	return x.host.Spawn(argv, env, logName, stderr)
}

func (x *executor) ReadFile(path string, limit int64) ([]byte, error) {
	if err := x.ensureHost(x.callCtx); err != nil {
		return nil, err
	}
	return x.host.ReadFile(path, limit)
}

func (x *executor) FormatOutput(data []byte) ([]byte, error) {
	if err := x.ensureHost(x.callCtx); err != nil {
		return nil, err
	}
	return x.host.FormatOutput(data)
}

func (x *executor) ReadPages(path string, first, last int, limit int64) (sandbox.PDFPages, error) {
	if err := x.ensureHost(x.callCtx); err != nil {
		return sandbox.PDFPages{}, err
	}
	return x.host.ReadPages(path, first, last, limit)
}

func (x *executor) ReadLines(path string, first, last int) (string, bool, error) {
	if err := x.ensureHost(x.callCtx); err != nil {
		return "", false, err
	}
	return x.host.ReadLines(path, first, last)
}

func (x *executor) Search(path, pattern, glob string, around int) (*sandbox.SearchResult, error) {
	l, ctx := x.l, x.callCtx
	return search(ctx, l.c.Folder, l.Profile, pattern, path, glob, around, 0, func(path string) (bool, error) {
		p := Pending{ID: rand.Text(), Action: "read", Tool: "search", Target: path, Summary: path}
		out, err := l.authorize(ctx, p)
		return out == "", err
	})
}
