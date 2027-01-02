package speech

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/sandbox"
)

// Install stages and checks the entire set before retiring an older installation.
func (e *Engine) Install() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.startable(); err != nil {
		return err
	}
	if !regularFile(e.program) {
		return lang.Errorf("이 운영체제에서는 자동 음성 설치를 지원하지 않습니다")
	}
	var total int64
	for _, f := range models {
		total += f.compressed
	}
	e.start(total, e.installFiles)
	return nil
}

func (e *Engine) installFiles(ctx context.Context) error {
	dir := filepath.Join(e.root, "tmp", "tinyasr")
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	for _, f := range models {
		compressed := filepath.Join(e.root, "tmp", f.name+".gz")
		if err := e.download(ctx, modelURL+f.name+".gz", compressed, "model"); err != nil {
			return err
		}
		if err := expandModel(compressed, filepath.Join(dir, f.name), f.size); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
		if err := os.Remove(compressed); err != nil {
			return err
		}
	}
	e.mu.Lock()
	e.progress.Stage = "check"
	e.mu.Unlock()
	if err := e.checkModels(ctx, dir); err != nil {
		return err
	}
	return e.commitInstall(ctx, dir)
}

func expandModel(src, dest string, size int64) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer r.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(r, size+1))
	if n != size {
		err = errors.Join(err, fmt.Errorf("expected %d bytes, got %d", size, n))
	}
	return errors.Join(err, out.Close())
}

// Open each model with the shipped reader, one at a time, including on upgrades.
func (e *Engine) checkModels(ctx context.Context, dir string) error {
	cmd := exec.Command(e.program, "check")
	var tail outputTail
	cmd.Dir, cmd.Stderr = dir, &tail
	exit, err := sandbox.StartManaged(ctx, cmd, engineStall, nil, 3*time.Second)
	if err != nil {
		return err
	}
	end := <-exit
	if err := errors.Join(end.Err, end.Cleanup); err != nil {
		return fmt.Errorf("%w: %s", err, tail.String())
	}
	return nil
}

func (e *Engine) commitInstall(ctx context.Context, dir string) error {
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
	if err := ctx.Err(); err != nil {
		return err
	}
	i := installation{engineVersion, time.Now().UTC()}
	if err := e.replace(dir, "tinyasr", i); err != nil {
		return err
	}
	e.installed, e.state.LastError = i, ""
	// Only the old managed engine used these folders. Keep them through download,
	// verification and publication of the new installation record.
	return errors.Join(os.RemoveAll(filepath.Join(e.root, "bin")), os.RemoveAll(filepath.Join(e.root, "models")))
}

func (i *installer) record(installed any) error {
	data, err := json.Marshal(installed)
	if err != nil {
		return err
	}
	return fileio.WriteFile(filepath.Join(i.root, "install.json"), data, 0600)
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
