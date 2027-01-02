package speech

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

type installation struct {
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
}

// Status is a snapshot of local installation, runtime and download progress.
type Status struct {
	Progress
	Supported         bool   `json:"supported"`
	EffectiveLanguage string `json:"effective_language"`
	Installed         bool   `json:"installed"`
	Previous          bool   `json:"previous"`
	SizeBytes         int64  `json:"size_bytes"`
	DiskBytes         int64  `json:"disk_bytes"`
	LanguageMismatch  bool   `json:"language_mismatch"`
	Running           bool   `json:"running"`
	Starting          bool   `json:"starting"`
	LastError         string `json:"last_error"`
	Mode              string `json:"mode"`
}

// Engine owns only the managed speech files and child process for one console.
type Engine struct {
	installer
	program   string
	installed installation
	state     Status
	process   *runningProcess
	lastUse   time.Time
}

// NewEngine reads what is installed and starts nothing.
func NewEngine(ctx context.Context, home, executable string, transport http.RoundTripper, changed func()) *Engine {
	name := "theora-asr"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	e := &Engine{program: filepath.Join(filepath.Dir(executable), name)}
	e.open(ctx, filepath.Join(home, "voice"), transport, changed, &e.installed)
	go e.idleLoop()
	return e
}
func (e *Engine) installedLocked() bool {
	if e.installed.Version != engineVersion {
		return false
	}
	for _, f := range models {
		info, err := os.Lstat(filepath.Join(e.root, "tinyasr", f.name))
		if err != nil || !info.Mode().IsRegular() || info.Size() != f.size {
			return false
		}
	}
	return true
}

// Status reports effective mode without starting or downloading anything.
func (e *Engine) Status(cfg config.VoiceSettings, language lang.Language) Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.state
	s.Supported, s.Progress = regularFile(e.program), e.progress
	s.EffectiveLanguage = effectiveLanguage(cfg, language)
	s.LanguageMismatch = localCode(s.EffectiveLanguage) == ""
	s.Installed = e.installedLocked() && s.Supported
	s.Previous = e.installed.Version != "" && e.installed.Version != engineVersion
	for _, f := range models {
		s.SizeBytes += f.compressed
	}
	s.Mode = "none"
	if cfg.Source == "custom" || (cfg.Source == "" && cfg.URL != "") {
		if strings.TrimSpace(cfg.URL) != "" {
			s.Mode = "custom"
		}
	} else if s.Installed {
		s.Mode = "managed"
	}
	s.DiskBytes = e.diskBytes()
	return s
}

// Close cancels downloads and stops only the child owned by this engine.
func (e *Engine) Close() error {
	e.cancel()
	return errors.Join(e.Cancel(), e.Stop())
}

func (e *Engine) idleLoop() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-e.ctx.Done():
			_ = e.Stop()
			return
		case <-tick.C:
			e.op.Lock()
			e.mu.Lock()
			idle := e.process != nil && time.Since(e.lastUse) >= 15*time.Minute
			e.mu.Unlock()
			if idle {
				_ = e.stopLocked()
			}
			e.op.Unlock()
		}
	}
}

// Uninstall removes managed files after stopping downloads and the child.
func (e *Engine) Uninstall() error {
	if err := e.remove(e.stopLocked); err != nil {
		return err
	}
	e.mu.Lock()
	e.installed, e.state = installation{}, Status{}
	e.mu.Unlock()
	e.notify()
	return nil
}
