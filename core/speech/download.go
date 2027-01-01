package speech

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/lang"
)

const downloadIdle = 30 * time.Second

type progressWriter struct {
	installer *installer
	writer    io.Writer
	timer     *time.Timer
}

func (p progressWriter) Write(b []byte) (int, error) {
	n, err := p.writer.Write(b)
	if n > 0 {
		p.timer.Reset(downloadIdle)
	}
	p.installer.mu.Lock()
	p.installer.progress.DownloadedBytes += int64(n)
	p.installer.mu.Unlock()
	return n, err
}

func (i *installer) download(ctx context.Context, address, dest, stage string) error {
	i.mu.Lock()
	i.progress.Stage = stage
	if !i.whole {
		i.progress.DownloadedBytes, i.progress.TotalBytes = 0, 0
	}
	i.mu.Unlock()

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(downloadIdle, func() { cancel(lang.Errorf("웹 응답이 30초 동안 진행되지 않음")) })
	defer timer.Stop()
	client := http.Client{Transport: i.transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return lang.Errorf("리다이렉트가 너무 많음")
		}
		if req.URL.Scheme != "https" || req.URL.User != nil {
			return lang.Errorf("음성 설치 파일은 인증 정보가 없는 HTTPS 주소에서만 내려받을 수 있습니다")
		}
		req.Header.Del("Referer")
		timer.Reset(downloadIdle)
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		// A redirected URL can contain a signed download token.
		if op, ok := errors.AsType[*url.Error](err); ok {
			err = op.Err
		}
		return fmt.Errorf("%s: %w", address, err)
	}
	defer resp.Body.Close()
	timer.Reset(downloadIdle)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", address, resp.StatusCode)
	}
	i.mu.Lock()
	if !i.whole {
		i.progress.TotalBytes = resp.ContentLength
	}
	i.mu.Unlock()
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := io.Copy(progressWriter{i, f, timer}, io.LimitReader(resp.Body, 3<<30))
	if err != nil {
		return err
	}
	if n == 0 || n >= 3<<30 || (resp.ContentLength >= 0 && n != resp.ContentLength) {
		return fmt.Errorf("incomplete download: %s", address)
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}

func (i *installer) downloadModel(ctx context.Context, name, url, stage string) error {
	dest := filepath.Join(i.root, "models", name)
	if regularFile(dest) {
		return nil
	}
	temp := filepath.Join(i.root, "tmp", name+".part")
	if err := i.download(ctx, url, temp, stage); err != nil {
		return err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return os.Rename(temp, dest)
}
