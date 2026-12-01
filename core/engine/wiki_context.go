package engine

import "path/filepath"

// Wiki packets can still read already recorded Goal context.
func (e *Engine) lessonsDir() string {
	return filepath.Join(e.deps.ProjectPath, ".theora", "lessons")
}
