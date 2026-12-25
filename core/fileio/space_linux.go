package fileio

import "golang.org/x/sys/unix"

// FreeSpace gives how many bytes the user can still write on the disk that holds dir.
func FreeSpace(dir string) (uint64, error) {
	var s unix.Statfs_t
	if err := unix.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return s.Bavail * uint64(s.Bsize), nil
}
