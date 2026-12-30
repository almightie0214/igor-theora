package speech

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Install starts one cancellable installation job, reusing downloaded models.
func (e *Engine) Install(model, accelerator string, cfg config.VoiceSettings, language lang.Language) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state.Installing || e.deleting {
		return lang.Errorf("음성 엔진 설치가 이미 진행 중입니다")
	}
	if err := e.ctx.Err(); err != nil {
		return err
	}
	if model == "" {
		model = recommended(e.hardware, effectiveLanguage(cfg, language))
	}
	if _, ok := modelByID(model); !ok {
		return lang.Errorf("알 수 없는 음성 모델: %s", model)
	}
	if accelerator == "" {
		accelerator = "cpu"
		if e.hardware.HasCUDA {
			accelerator = "cuda"
		}
	}
	if accelerator != "cpu" && accelerator != "cuda" {
		return lang.Errorf("알 수 없는 음성 가속 방식: %s", accelerator)
	}
	if accelerator == "cuda" && (runtime.GOOS != "windows" || runtime.GOARCH != "amd64" || !e.hardware.HasCUDA) {
		return lang.Errorf("이 PC에서는 CUDA 음성 엔진을 사용할 수 없습니다")
	}
	url, err := archiveURL(accelerator)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(e.ctx)
	e.installCancel = cancel
	e.installDone = make(chan struct{})
	e.state.Installing = true
	e.state.Error = ""
	e.state.Stage = "engine"
	e.cleanupError = nil
	go e.runInstall(ctx, model, accelerator, url)
	return nil
}

func (e *Engine) runInstall(ctx context.Context, model, accelerator, url string) {
	err := e.installFiles(ctx, model, accelerator, url)
	e.mu.Lock()
	cleanup := os.RemoveAll(filepath.Join(e.root, "tmp"))
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	err = errors.Join(err, cleanup)
	e.cleanupError = cleanup
	e.state.Installing = false
	e.state.Stage = ""
	e.state.Error = ""
	if err != nil {
		e.state.Error = lang.Errorf("음성 엔진 설치 실패: %w", err).Error()
	}
	e.installCancel = nil
	close(e.installDone)
	e.mu.Unlock()
	e.notify()
}

func (e *Engine) installFiles(ctx context.Context, model, accelerator, url string) error {
	if err := e.safeDirectories(); err != nil {
		return err
	}
	for _, dir := range []string{"tmp", "models"} {
		if err := os.MkdirAll(filepath.Join(e.root, dir), 0700); err != nil {
			return err
		}
	}
	e.mu.Lock()
	reuse := e.installed.Version == engineVersion && e.installed.Accelerator == accelerator && regularFile(filepath.Join(e.root, "bin", serverName()))
	e.mu.Unlock()
	if !reuse {
		if err := e.downloadEngine(ctx, url); err != nil {
			return err
		}
	}
	if err := e.downloadModel(ctx, vadName, vadURL, "vad"); err != nil {
		return err
	}
	if err := e.downloadModel(ctx, modelFile(model), modelURL(model), "model"); err != nil {
		return err
	}
	return e.commitInstall(ctx, model, accelerator, !reuse)
}

func (e *Engine) downloadEngine(ctx context.Context, url string) error {
	ext := ".tar.gz"
	if strings.HasSuffix(url, ".zip") {
		ext = ".zip"
	}
	archive := filepath.Join(e.root, "tmp", "engine.part"+ext)
	if err := e.download(ctx, url, archive, "engine"); err != nil {
		return err
	}
	e.mu.Lock()
	e.state.Stage = "extract"
	e.mu.Unlock()
	dir := filepath.Join(e.root, "tmp", "bin")
	if err := extractArchive(ctx, archive, dir); err != nil {
		return err
	}
	if !regularFile(filepath.Join(dir, serverName())) {
		return lang.Errorf("다운로드한 압축 파일에 음성 서버가 없습니다")
	}
	return nil
}

func (e *Engine) commitInstall(ctx context.Context, model, accelerator string, replace bool) error {
	e.op.Lock()
	defer e.op.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := e.stopLocked(); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	rollback, err := e.replaceBinary(replace)
	if err != nil {
		return err
	}
	i := installation{engineVersion, accelerator, model, time.Now().UTC()}
	data, err := json.Marshal(i)
	if err == nil {
		err = fileio.WriteFile(filepath.Join(e.root, "install.json"), data, 0600)
	}
	if err != nil {
		return errors.Join(err, rollback())
	}
	e.installed = i
	return nil
}

func (e *Engine) replaceBinary(replace bool) (func() error, error) {
	noop := func() error { return nil }
	if !replace {
		return noop, nil
	}
	dest := filepath.Join(e.root, "bin")
	backup := filepath.Join(e.root, "tmp", "old-bin")
	hadOld := false
	if _, err := os.Lstat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			return noop, err
		}
		hadOld = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return noop, err
	}
	restore := func() error {
		if err := os.RemoveAll(dest); err != nil {
			return err
		}
		if hadOld {
			return os.Rename(backup, dest)
		}
		return nil
	}
	if err := os.Rename(filepath.Join(e.root, "tmp", "bin"), dest); err != nil {
		return noop, errors.Join(err, restore())
	}
	return restore, nil
}

func (e *Engine) safeDirectories() error {
	for _, dir := range []string{e.root, filepath.Join(e.root, "tmp"), filepath.Join(e.root, "bin"), filepath.Join(e.root, "models")} {
		i, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe speech directory: %s", dir)
		}
	}
	return nil
}
