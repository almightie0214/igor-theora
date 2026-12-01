package config

import "path/filepath"

// SecretDirs denies outside reads of Theora secrets and sibling credential stores.
func SecretDirs() ([]string, error) {
	dir, err := SecretsDir()
	if err != nil {
		return nil, err
	}
	home := filepath.Dir(filepath.Dir(dir))
	dirs := []string{dir}
	for _, name := range []string{".ssh", ".aws", ".gnupg", ".codex", ".claude"} {
		dirs = append(dirs, filepath.Join(home, name))
	}
	return dirs, nil
}
