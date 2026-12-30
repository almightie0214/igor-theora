package speech

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

type progressWriter struct {
	engine *Engine
	writer io.Writer
}

func (p progressWriter) Write(b []byte) (int, error) {
	n, err := p.writer.Write(b)
	p.engine.mu.Lock()
	p.engine.state.DownloadedBytes += int64(n)
	p.engine.mu.Unlock()
	return n, err
}
func (e *Engine) download(ctx context.Context, url, dest, stage string) error {
	e.mu.Lock()
	e.state.Stage = stage
	e.state.DownloadedBytes = 0
	e.state.TotalBytes = 0
	e.mu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	e.mu.Lock()
	e.state.TotalBytes = resp.ContentLength
	e.mu.Unlock()
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(progressWriter{e, f}, io.LimitReader(resp.Body, 3<<30))
	if err != nil {
		return err
	}
	if n == 0 || n >= 3<<30 || (resp.ContentLength >= 0 && n != resp.ContentLength) {
		return fmt.Errorf("incomplete download: %s", url)
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}
func (e *Engine) downloadModel(ctx context.Context, name, url, stage string) error {
	dest := filepath.Join(e.root, "models", name)
	if regularFile(dest) {
		return nil
	}
	temp := filepath.Join(e.root, "tmp", name+".part")
	if err := e.download(ctx, url, temp, stage); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return os.Rename(temp, dest)
}
