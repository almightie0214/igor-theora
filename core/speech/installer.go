package speech

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/lang"
)

// Progress is how far the files of an engine have come.
type Progress struct {
	Installing      bool   `json:"installing"`
	Stage           string `json:"stage"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	TotalBytes      int64  `json:"total_bytes"`
	Error           string `json:"error"`
}

// installer brings the files of one engine into a folder of its own, one cancellable job at a time. What a job
// leaves half done goes with it.
type installer struct {
	mu        sync.Mutex // guards what the engine keeps as well
	op        sync.Mutex // one start, stop or replacement of its process at a time; taken before mu
	ctx       context.Context
	cancel    context.CancelFunc
	root      string
	transport http.RoundTripper
	changed   func()
	progress  Progress
	whole     bool // the progress counts all files of the job and not each of them
	stop      context.CancelFunc
	done      chan struct{}
	cleanup   error
	deleting  bool
}

// open reads what is installed and cleans incomplete downloads, without creating storage on first use. What it cannot do
// shows where the engine is set up: the console starts all the same.
func (i *installer) open(ctx context.Context, root string, transport http.RoundTripper, changed func(), installed any) {
	i.ctx, i.cancel = context.WithCancel(ctx)
	i.root, i.transport, i.changed = root, transport, changed
	err := i.safeDirectories()
	if err == nil {
		err = errors.Join(i.recorded(installed), os.RemoveAll(filepath.Join(root, "tmp")))
	}
	if err != nil {
		i.progress.Error = err.Error()
	}
}

func (i *installer) notify() {
	if i.changed != nil {
		i.changed()
	}
}

// startable tells under the lock why no job can start.
func (i *installer) startable() error {
	if i.progress.Installing || i.deleting {
		return lang.Errorf("음성 엔진 설치가 이미 진행 중입니다")
	}
	return i.ctx.Err()
}

// start runs a job under the lock the caller holds. total is known where the progress counts all files.
func (i *installer) start(total int64, job func(context.Context) error) {
	ctx, cancel := context.WithCancel(i.ctx)
	i.stop, i.done, i.cleanup = cancel, make(chan struct{}), nil
	i.whole = total > 0
	i.progress = Progress{Installing: true, Stage: "engine", TotalBytes: total}
	go i.run(ctx, job)
}

func (i *installer) run(ctx context.Context, job func(context.Context) error) {
	err := i.safeDirectories()
	if err == nil {
		err = os.MkdirAll(filepath.Join(i.root, "tmp"), 0700)
	}
	if err == nil {
		err = job(ctx)
	}
	i.mu.Lock()
	cleanup := os.RemoveAll(filepath.Join(i.root, "tmp"))
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	err = errors.Join(err, cleanup)
	i.cleanup = cleanup
	i.progress.Installing, i.progress.Stage, i.progress.Error = false, "", ""
	if err != nil {
		i.progress.Error = lang.Errorf("음성 엔진 설치 실패: %w", err).Error()
	}
	i.stop = nil
	close(i.done)
	i.mu.Unlock()
	i.notify()
}

// Cancel waits until the job has removed its temporary downloads.
func (i *installer) Cancel() error {
	i.mu.Lock()
	stop, done := i.stop, i.done
	i.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.cleanup
}

// remove deletes the folder once the job has ended and stopLocked has ended the process that runs in it.
func (i *installer) remove(stopLocked func() error) error {
	i.mu.Lock()
	if i.deleting {
		i.mu.Unlock()
		return lang.Errorf("음성 엔진 설치가 이미 진행 중입니다")
	}
	i.deleting = true
	i.mu.Unlock()
	defer func() { i.mu.Lock(); i.deleting = false; i.mu.Unlock() }()
	_ = i.Cancel()
	i.op.Lock()
	defer i.op.Unlock()
	if err := i.safeDirectories(); err != nil {
		return err
	}
	if err := stopLocked(); err != nil {
		return err
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := os.RemoveAll(i.root); err != nil {
		return err
	}
	i.progress, i.cleanup = Progress{}, nil
	return nil
}

// unpack downloads an archive and takes the files an engine runs with out of it, into the temporary bin.
func (i *installer) unpack(ctx context.Context, url, needed string) error {
	ext := ".tar.gz"
	for _, other := range []string{".zip", ".tar.bz2"} {
		if strings.HasSuffix(url, other) {
			ext = other
		}
	}
	archive := filepath.Join(i.root, "tmp", "engine.part"+ext)
	if err := i.download(ctx, url, archive, "engine"); err != nil {
		return err
	}
	i.mu.Lock()
	i.progress.Stage = "extract"
	i.mu.Unlock()
	dir := filepath.Join(i.root, "tmp", "bin")
	if err := extractArchive(ctx, archive, dir, needed); err != nil {
		return err
	}
	if !regularFile(filepath.Join(dir, needed)) {
		return lang.Errorf("내려받은 압축 파일에 필요한 파일이 없습니다: %s", needed)
	}
	return nil
}

// replace publishes a checked directory together with its installation record.
func (i *installer) replace(dir, name string, installed any) error {
	dest := filepath.Join(i.root, name)
	backup := filepath.Join(i.root, "tmp", "old-"+name)
	hadOld := false
	if _, err := os.Lstat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			return err
		}
		hadOld = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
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
	if err := os.Rename(dir, dest); err != nil {
		return errors.Join(err, restore())
	}
	if err := i.record(installed); err != nil {
		return errors.Join(err, restore())
	}
	return nil
}

func (i *installer) safeDirectories() error {
	for _, name := range []string{"", "tmp", "bin", "models", "tinyasr"} {
		dir := filepath.Join(i.root, name)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe speech directory: %s", dir)
		}
	}
	return nil
}

func (i *installer) diskBytes() (total int64) {
	_ = filepath.WalkDir(i.root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func regularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}
