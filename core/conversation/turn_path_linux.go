package conversation

import "path/filepath"

func turnEntryPath(parent, name string) (string, error) {
	return filepath.Join(parent, name), nil
}
