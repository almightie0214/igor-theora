package speech

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
)

type installation struct {
	Version     string    `json:"version"`
	Accelerator string    `json:"accelerator"`
	Model       string    `json:"model"`
	InstalledAt time.Time `json:"installed_at"`
}

// Status is a snapshot of local installation, runtime and download progress.
type Status struct {
	hardware
	EffectiveLanguage string  `json:"effective_language"`
	RecommendedModel  string  `json:"recommended_model"`
	Models            []Model `json:"models"`
	Installed         bool    `json:"installed"`
	Accelerator       string  `json:"accelerator"`
	Model             string  `json:"model"`
	DiskBytes         int64   `json:"disk_bytes"`
	LanguageMismatch  bool    `json:"language_mismatch"`
	Running           bool    `json:"running"`
	Starting          bool    `json:"starting"`
	Port              int     `json:"port"`
	LastError         string  `json:"last_error"`
	Installing        bool    `json:"installing"`
	Stage             string  `json:"stage"`
	DownloadedBytes   int64   `json:"downloaded_bytes"`
	TotalBytes        int64   `json:"total_bytes"`
	Error             string  `json:"error"`
	Mode              string  `json:"mode"`
}

// Engine owns only the managed speech files and child process for one console.
type Engine struct {
	mu            sync.Mutex
	op            sync.Mutex
	ctx           context.Context
	cancel        context.CancelFunc
	root          string
	client        *http.Client
	changed       func()
	hardware      hardware
	installed     installation
	state         Status
	installCancel context.CancelFunc
	installDone   chan struct{}
	cleanupError  error
	deleting      bool
	process       *runningProcess
	lastUse       time.Time
}

// NewEngine cleans incomplete downloads without creating storage on first use.
func NewEngine(ctx context.Context, home string, client *http.Client, changed func()) (*Engine, error) {
	ctx, cancel := context.WithCancel(ctx)
	e := &Engine{ctx: ctx, cancel: cancel, root: filepath.Join(home, "voice"), client: client, changed: changed}
	if client == nil {
		e.client = http.DefaultClient
	}
	if err := e.safeDirectories(); err != nil {
		cancel()
		return nil, err
	}
	if err := os.RemoveAll(filepath.Join(e.root, "tmp")); err != nil {
		cancel()
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(e.root, "install.json"))
	if err == nil {
		err = json.Unmarshal(data, &e.installed)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		cancel()
		return nil, err
	}
	e.hardware = detectHardware(ctx)
	go e.idleLoop()
	return e, nil
}

func regularFile(path string) bool {
	i, err := os.Lstat(path)
	return err == nil && i.Mode().IsRegular() && i.Size() > 0
}
func (e *Engine) installedLocked() bool {
	_, ok := modelByID(e.installed.Model)
	return ok && e.installed.Version == engineVersion && regularFile(filepath.Join(e.root, "bin", serverName())) && regularFile(filepath.Join(e.root, "models", vadName)) && regularFile(e.modelPath(e.installed.Model))
}

// Status reports effective mode without starting or downloading anything.
func (e *Engine) Status(cfg config.VoiceSettings, language lang.Language) Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.state
	s.hardware = e.hardware
	s.EffectiveLanguage = effectiveLanguage(cfg, language)
	s.RecommendedModel = recommended(e.hardware, s.EffectiveLanguage)
	s.Installed = e.installedLocked()
	s.Model, s.Accelerator = e.installed.Model, e.installed.Accelerator
	s.Models = append([]Model{}, models...)
	for i := range s.Models {
		s.Models[i].Downloaded = regularFile(e.modelPath(s.Models[i].ID))
	}
	selected := s.Model
	if cfg.ManagedModel != "" {
		selected = cfg.ManagedModel
	}
	m, _ := modelByID(selected)
	s.LanguageMismatch = m.EnglishOnly && !english(s.EffectiveLanguage)
	s.Mode = "none"
	if cfg.Source == "custom" || (cfg.Source == "" && cfg.URL != "") {
		if strings.TrimSpace(cfg.URL) != "" {
			s.Mode = "custom"
		}
	} else if s.Installed {
		s.Mode = "managed"
	}
	_ = filepath.WalkDir(e.root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, err := d.Info(); err == nil {
				s.DiskBytes += i.Size()
			}
		}
		return nil
	})
	return s
}

func (e *Engine) notify() {
	if e.changed != nil {
		e.changed()
	}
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

// Cancel waits until the installer has removed its temporary downloads.
func (e *Engine) Cancel() error {
	e.mu.Lock()
	cancel, done := e.installCancel, e.installDone
	e.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cleanupError
}

// Uninstall removes managed files after stopping downloads and the child.
func (e *Engine) Uninstall() error {
	e.mu.Lock()
	if e.deleting {
		e.mu.Unlock()
		return lang.Errorf("음성 엔진 설치가 이미 진행 중입니다")
	}
	e.deleting = true
	e.mu.Unlock()
	defer func() { e.mu.Lock(); e.deleting = false; e.mu.Unlock() }()
	_ = e.Cancel()
	e.op.Lock()
	defer e.op.Unlock()
	if err := e.safeDirectories(); err != nil {
		return err
	}
	if err := e.stopLocked(); err != nil {
		return err
	}
	e.mu.Lock()
	if err := os.RemoveAll(e.root); err != nil {
		e.mu.Unlock()
		return err
	}
	e.installed = installation{}
	e.state = Status{}
	e.cleanupError = nil
	e.mu.Unlock()
	e.notify()
	return nil
}
