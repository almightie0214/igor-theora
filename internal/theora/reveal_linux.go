package theora

import (
	"os/exec"
	"path/filepath"
)

func (a *consoleAPI) openFileManager(path string) (error, error) {
	cmd := exec.Command("xdg-open", filepath.Dir(path))
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go cmd.Wait()
	return nil, nil
}
