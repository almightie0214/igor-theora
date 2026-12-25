package gitops

import "os"

// CopyIndex copies an index with its time. Git reads a file again when it is as new as the index, for its size and time
// alone do not tell whether it changed since. A newer copy would have such a change pass for none.
func CopyIndex(from, to string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
