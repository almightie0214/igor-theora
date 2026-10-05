package maestro

import (
	"context"
	"log/slog"

	"runtime"
	"time"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

const sourcePollInterval = 30 * time.Second

// sourceRefresh lives inside the watchdog, not Bridge's child-process group.
// A failed revision is attempted once per Maestro invocation.
type sourceRefresh struct {
	root             string
	running          string
	attempted        string
	pending          string
	pendingRevision  string
	previous         string
	previousRevision string
	requested        bool
	interval         time.Duration
	revision         func(context.Context, string) (string, error)
	needsBuild       func(context.Context, string, string, string) bool
	build            func(context.Context, string, string) (string, error)
}

func newSourceRefresh(config Config, logger *slog.Logger) *sourceRefresh {
	if config.SourceRoot == "" {
		return nil
	}
	revision, err := binaryRevision(config.BridgeBin)
	logger.Info("Bridge source basis", "event", "bridge_source_basis", "binary", config.BridgeBin, "source_root", config.SourceRoot, "revision", revision, "metadata_error", err)
	return &sourceRefresh{root: config.SourceRoot, running: revision, interval: sourcePollInterval, revision: sourceRevision, needsBuild: sourceNeedsBuild, build: buildSource}
}

func executableSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// prepare never stops the live Bridge. Build failure and dirty/off-main source
// remain observations; another revision or a new Maestro invocation can retry.
func (s *sourceRefresh) prepare(ctx context.Context, logger *slog.Logger) {
	head, err := s.revision(ctx, s.root)
	if err != nil {
		logger.Debug("Source refresh deferred", "error", err)
		return
	}
	if s.pending != "" || head == s.attempted || !s.needsBuild(ctx, s.root, s.running, head) {
		return
	}
	s.attempted = head
	logger.Info("Building main", "event", "bridge_source_build", "main_revision", head, "binary_revision", s.running)
	path, err := s.build(ctx, s.root, head)
	if err != nil {
		logger.Error("Bridge build failed; current process retained", "event", "bridge_source_build_failed", "main_revision", head, "error", err)
		return
	}
	s.pending, s.pendingRevision = path, head
}

func (s *sourceRefresh) watch(ctx context.Context, cancel context.CancelFunc, child *childRecord, logger *slog.Logger) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-child.restartReady:
			if s.pending != "" {
				s.requested = true
				cancel()
			}
			return
		case <-ticker.C:
			healthy, _ := child.healthTimes()
			if healthy.IsZero() {
				continue
			}
			if s.previous != "" {
				_, last := child.healthTimes()
				if last.Sub(healthy) < stableWindow {
					continue
				}
				logger.Info("Bridge replacement healthy", "event", "bridge_source_healthy", "revision", s.running)
				s.previous = ""
			}
			s.prepare(ctx, logger)
			if s.pending == "" {
				continue
			}
			head, err := s.revision(ctx, s.root)
			if err != nil {
				continue
			}
			if head != s.pendingRevision {
				s.pending = ""
				continue
			}
			// The private control pipe binds this request to the exact child. Bridge
			// acknowledges only after its owner admission boundary is fenced and idle.
			if err := bridgewire.EncodeCommand(child.stdin, bridgewire.Command{Type: bridgewire.CommandPrepareRestart, SpawnID: child.spawnID, Reason: bridgewire.ReasonMaestroStop}); err != nil {
				return
			}
		}
	}
}

// advance runs only after the generation's health/control readers and native
// child have joined. Planned replacement does not consume the crash budget.
func (s *sourceRefresh) advance(config *Config, child *childRecord, err error, logger *slog.Logger) bool {
	if s == nil {
		return false
	}
	if s.requested {
		s.requested = false
		if err != nil {
			s.pending = ""
			return false
		}
		s.previous, s.previousRevision = config.BridgeBin, s.running
		config.BridgeBin, s.running = s.pending, s.pendingRevision
		s.pending = ""
		logger.Info("Replacing Bridge", "event", "bridge_source_replace", "binary", config.BridgeBin, "revision", s.running)
		return true
	}
	if s.previous == "" {
		return false
	}
	healthy, last := time.Time{}, time.Time{}
	if child != nil {
		healthy, last = child.healthTimes()
	}
	if healthy.IsZero() || last.Sub(healthy) < stableWindow {
		config.BridgeBin, s.running = s.previous, s.previousRevision
		logger.Error("Bridge replacement failed; restoring previous binary", "event", "bridge_source_rollback", "binary", config.BridgeBin, "revision", s.running, "error", err)
		s.previous = ""
		return true
	}
	s.previous = ""
	return false
}

func superviseRefreshGeneration(ctx context.Context, refresh *sourceRefresh, child *childRecord, logger, maestroLogger *slog.Logger, stderr *StderrSink, settings supervisorSettings, clock monotonicClock) error {
	if refresh == nil {
		return superviseGeneration(ctx, child, logger, maestroLogger, stderr, settings, clock)
	}
	generation, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); refresh.watch(generation, cancel, child, maestroLogger) }()
	err := superviseGeneration(generation, child, logger, maestroLogger, stderr, settings, clock)
	cancel()
	<-done
	return err
}
