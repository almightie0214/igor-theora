package speech

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Install starts one cancellable installation job, reusing downloaded models.
func (e *Engine) Install(model, accelerator string, cfg config.VoiceSettings, language lang.Language) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.startable(); err != nil {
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
	e.start(0, func(ctx context.Context) error { return e.installFiles(ctx, model, accelerator, url) })
	return nil
}

func (e *Engine) installFiles(ctx context.Context, model, accelerator, url string) error {
	if err := os.MkdirAll(filepath.Join(e.root, "models"), 0700); err != nil {
		return err
	}
	e.mu.Lock()
	reuse := e.installed.Version == engineVersion && e.installed.Accelerator == accelerator && regularFile(filepath.Join(e.root, "bin", serverName()))
	e.mu.Unlock()
	if !reuse {
		if err := e.unpack(ctx, url, serverName()); err != nil {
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
	i := installation{engineVersion, accelerator, model, time.Now().UTC()}
	if err := e.record(i, replace); err != nil {
		return err
	}
	e.installed = i
	return nil
}

// record makes an installation the one there is, under the lock: its bin if that is new, and the note of what it is.
func (i *installer) record(installed any, replace bool) error {
	rollback := func() error { return nil }
	if replace {
		back, err := i.replaceBin()
		if err != nil {
			return err
		}
		rollback = back
	}
	data, err := json.Marshal(installed)
	if err == nil {
		err = fileio.WriteFile(filepath.Join(i.root, "install.json"), data, 0600)
	}
	if err != nil {
		return errors.Join(err, rollback())
	}
	return nil
}

// recorded reads the note of what is installed, if anything is.
func (i *installer) recorded(installed any) error {
	data, err := os.ReadFile(filepath.Join(i.root, "install.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, installed)
}
