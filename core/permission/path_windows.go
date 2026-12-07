package permission

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func remoteVolume(name string) bool {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(name) + "\\")
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_REMOTE
}

func redirectPath(project, dir, target string) (string, bool) {
	dir, _ = uncName(dir)
	if !normalPath(dir) || !normalPath(target) {
		return "", false
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(project, dir)
	}
	return filepath.Join(dir, target), true
}

// UNC names are checked lexically, without opening a network share for a decision.
func uncName(name string) (string, bool) {
	p := filepath.ToSlash(name)
	switch {
	case strings.HasPrefix(strings.ToLower(p), "//?/unc/"), strings.HasPrefix(strings.ToLower(p), "//./unc/"):
		return filepath.FromSlash("//" + p[8:]), true
	case strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "//?/") && !strings.HasPrefix(p, "//./"):
		return name, true
	}
	return name, false
}

func (r *Rules) fileRequest(q request) (request, bool) {
	name, unc := uncName(q.target)
	if !normalPath(name) {
		return q, false
	}
	q.target = absolute(q.project, r.profile, name)
	q.actual = q.target
	if !unc {
		var err error
		q.actual, err = physical(q.target)
		if err != nil {
			return q, false
		}
		_, unc = uncName(q.actual)
	}
	if unc || remoteVolume(q.actual) {
		q.reason = "UNC 경로"
	}
	return q, true
}

// Device names, streams and drive-relative paths have a meaning outside the
// normal Win32 file namespace, where glob and containment rules apply.
func normalPath(name string) bool {
	p := filepath.ToSlash(name)
	if strings.HasPrefix(p, "//?") || strings.HasPrefix(p, "//.") {
		return false
	}
	if strings.HasPrefix(p, "/") && !filepath.IsAbs(name) {
		return false
	}
	if filepath.VolumeName(name) != "" && !filepath.IsAbs(name) {
		return false
	}
	rest := strings.TrimPrefix(filepath.Clean(name), filepath.VolumeName(filepath.Clean(name)))
	if strings.ContainsRune(rest, ':') {
		return false
	}
	for part := range strings.SplitSeq(filepath.ToSlash(rest), "/") {
		if part != "" && part != ".." && part != "." && (!filepath.IsLocal(part) || strings.TrimRight(part, " .") != part) {
			return false
		}
	}
	return true
}

func folded(p string) string { return strings.ToLower(filepath.ToSlash(filepath.Clean(p))) }
