package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

func DesktopID(home string) string {
	digest := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(home))))
	return fmt.Sprintf("Theora.Desktop.%x", digest[:8])
}

// Set once at process entry, before starting workers or resolving Git.
var Tools ToolPaths

type ToolPaths struct {
	Node string `json:"node"`
	Git  string `json:"git"`
	SRT  string `json:"srt"`
}

func ConfigureTools(home string) error {
	path := filepath.Join(home, "config", "tools.json")
	_, err := fileio.ReadJSON(path, &Tools, true)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	dirs := []string{}
	for _, tool := range []struct{ path, name string }{{Tools.Node, "node.exe"}, {Tools.Git, "git.exe"}, {Tools.SRT, "theora-srt.cmd"}} {
		if tool.path == "" {
			continue
		}
		if !filepath.IsAbs(tool.path) || !strings.EqualFold(filepath.Base(tool.path), tool.name) || strings.ContainsAny(tool.path, ";\r\n\"") {
			return fmt.Errorf("%s · %s 절대 경로가 필요합니다", path, tool.name)
		}
		dirs = append(dirs, filepath.Dir(tool.path))
	}
	if len(dirs) == 0 {
		return nil
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !containsPath(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return os.Setenv("PATH", strings.Join(dirs, ";"))
}

func containsPath(dirs []string, dir string) bool {
	for _, d := range dirs {
		if strings.EqualFold(d, dir) {
			return true
		}
	}
	return false
}
