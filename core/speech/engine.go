package speech

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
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
	Progress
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
	Mode              string  `json:"mode"`
}

// Engine owns only the managed speech files and child process for one console.
type Engine struct {
	installer
	hardware  hardware
	installed installation
	state     Status
	process   *runningProcess
	lastUse   time.Time
}

// NewEngine reads what is installed and starts nothing.
func NewEngine(ctx context.Context, home string, transport http.RoundTripper, changed func()) *Engine {
	e := &Engine{}
	e.open(ctx, filepath.Join(home, "voice"), transport, changed, &e.installed)
	e.hardware = detectHardware(e.ctx)
	go e.idleLoop()
	return e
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
	s.hardware, s.Progress = e.hardware, e.progress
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
