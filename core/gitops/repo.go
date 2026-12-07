package gitops

import "sync"

// The registry needs a single path spelling to identify each project.
func PhysicalPath(path string) (string, error) {
	return physicalPath(path)
}

var found struct {
	sync.Mutex
	path string
}

// Executable finds Git once per process. A failed lookup is not remembered,
// so Git installed while Theora runs is found on the next call.
func Executable() (string, error) {
	found.Lock()
	defer found.Unlock()
	if found.path == "" {
		path, err := executablePath()
		if err != nil {
			return "", err
		}
		found.path = path
	}
	return found.path, nil
}
