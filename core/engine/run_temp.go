package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (e *Engine) runTemp(runID int64, kind string) string {
	if runID == 0 {
		return ""
	}
	return filepath.Join(e.deps.ProjectPath, ".theora", "tmp", fmt.Sprintf("run-%d-%s", runID, kind))
}

func (e *Engine) removeRunTemp(path string) {
	if err := os.RemoveAll(path); err != nil {
		e.deps.Logger.Warn("remove run temp", "path", path, "error", err)
	}
}

func (e *Engine) resetRunTemp() {
	dir := filepath.Join(e.deps.ProjectPath, ".theora", "tmp")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		e.deps.Logger.Warn("read run temp", "error", err)
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "run-") {
			e.removeRunTemp(filepath.Join(dir, entry.Name()))
		}
	}
}
