package permission

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func redirectPath(project, dir, target string) (string, bool) {
	if !filepath.IsAbs(dir) {
		dir = project + "/" + dir
	}
	return dir + "/" + target, true
}

func (r *Rules) fileRequest(q request) (request, bool) {
	name := q.target
	switch {
	case name == "~":
		name = r.profile
	case strings.HasPrefix(name, "~/"):
		name = r.profile + name[1:]
	case !filepath.IsAbs(name):
		name = q.project + "/" + name
	}
	q.target = filepath.Clean(name)
	actual, err := resolveLinuxPath(name)
	if err != nil {
		q.actual = q.target
		q.reason = "경로의 실제 위치를 판정할 수 없음"
	} else {
		q.actual = actual
	}
	return q, true
}

// Follow links before processing "..", including links to files a write
// would create. Joining or cleaning the whole path first loses this order.
func resolveLinuxPath(name string) (string, error) {
	actual := "/"
	links := 0
	for name != "" {
		part, rest, _ := strings.Cut(name, "/")
		name = rest
		if part == "" || part == "." {
			continue
		}
		actual = filepath.Join(actual, part)
		info, err := os.Lstat(actual)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		target, err := os.Readlink(actual)
		if err != nil {
			return "", err
		}
		links++
		if links > 40 {
			return "", unix.ELOOP
		}
		actual = filepath.Dir(actual)
		if filepath.IsAbs(target) {
			actual = "/"
		}
		name = target + "/" + rest
	}
	return actual, nil
}
func folded(path string) string { return filepath.Clean(path) }
