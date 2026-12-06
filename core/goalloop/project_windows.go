package goalloop

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProjectKey identifies a repository by its Windows path without resolving links.
func ProjectKey(repo string) (string, error) {
	abs, err := filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	path := normalizedPath(abs)
	name := strings.Map(func(c rune) rune {
		if c < 32 || strings.ContainsRune("<>:\"/\\|?*", c) {
			return '_'
		}
		return c
	}, filepath.Base(path))
	hash := sha256.Sum256([]byte(path))
	return fmt.Sprintf("%s-%x", name, hash[:6]), nil
}

func projectDir(home, key string) (string, error) {
	projects := filepath.Join(home, "projects")
	root, err := os.OpenRoot(projects)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Join(key, "runs"), 0700); err != nil {
		return "", err
	}
	return filepath.Join(projects, key), nil
}
func normalizedPath(abs string) string {
	return strings.TrimRight(strings.ToLower(filepath.FromSlash(filepath.Clean(abs))), "\\")
}
