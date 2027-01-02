package config

import (
	"os"
	"path/filepath"
	"strings"
)

// RefreshPath rereads the folders that the system keeps in PATH and adds the ones that the running process does not
// have after those it already has. An installer that ran while Theora was open changed the system, not this process.
// Other operating systems look again in the PATH they have.
func RefreshPath() error {
	return refreshPath(installedPaths())
}

func refreshPath(values []string) error {
	current := os.Getenv("PATH")
	dirs := filepath.SplitList(current)
	for _, value := range values {
		for _, dir := range filepath.SplitList(value) {
			if dir == "" || pathListed(dirs, dir) {
				continue
			}
			dirs = append(dirs, dir)
			if current != "" {
				current += string(os.PathListSeparator)
			}
			current += dir
		}
	}
	if current == os.Getenv("PATH") {
		return nil
	}
	return os.Setenv("PATH", current)
}

func pathListed(dirs []string, dir string) bool {
	for _, existing := range dirs {
		if strings.EqualFold(filepath.Clean(existing), filepath.Clean(dir)) {
			return true
		}
	}
	return false
}
