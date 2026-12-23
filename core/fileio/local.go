package fileio

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
)

func ReadLocalDir(source *os.File, dir string) ([]fs.DirEntry, error) {
	if dir == "." {
		return source.ReadDir(-1)
	}
	f, err := OpenLocal(source, dir, true)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// ErrNotRegular marks a path that is not a regular file: a folder, device, FIFO or socket.
var ErrNotRegular = lang.Errorf("일반 파일이 아님")

// NetworkPath reports a UNC share or a device namespace path (\\host\share, \\?\, \\.\).
// Touching one, even to read its attributes, can reach another machine.
func NetworkPath(path string) bool {
	v := filepath.VolumeName(path)
	return strings.HasPrefix(v, `\\`) || strings.HasPrefix(v, "//")
}

// maxLinks caps the links one path may pass through, as Linux does.
const maxLinks = 40

// ErrNetworkPath marks a path, or a link target on the way, that names a network share or device.
var ErrNetworkPath = lang.Errorf("네트워크·장치 경로는 열지 않음")

func networkError(path string) error { return fmt.Errorf("%w: %s", ErrNetworkPath, path) }

// ResolveLinks returns path with every symbolic link and junction in it replaced by its
// target. Each link's target is read as text and refused if it names a network share
// or device before anything looks at the target, so no step can reach another machine.
func ResolveLinks(path string) (string, error) {
	if NetworkPath(path) {
		return "", networkError(path)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	volume := filepath.VolumeName(path)
	root := volume + string(filepath.Separator)
	todo, current := pathParts(path[len(volume):]), root
	for links := 0; len(todo) > 0; {
		name := todo[0]
		todo = todo[1:]
		if name == ".." {
			current = filepath.Dir(current)
			continue
		}
		next := filepath.Join(current, name)
		info, err := os.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0 {
			current = next
			continue
		}
		if links++; links > maxLinks {
			return "", lang.Errorf("링크를 %d번 넘게 따라감: %s", maxLinks, path)
		}
		target, err := os.Readlink(next) // a junction reads here too; another reparse point fails
		if err != nil {
			return "", fmt.Errorf("%w: %s", ErrNotRegular, next)
		}
		if target, err = localTarget(target); err != nil {
			return "", err
		}
		// A relative target continues from the folder that holds the link.
		v := filepath.VolumeName(target)
		switch {
		case filepath.IsAbs(target):
			current = v + string(filepath.Separator)
		case v != "":
			return "", lang.Errorf("드라이브 기준 상대 링크는 따라가지 않음: %s → %s", next, target)
		case target != "" && os.IsPathSeparator(target[0]):
			current = root
		}
		todo = append(pathParts(target[len(v):]), todo...)
	}
	return current, nil
}

// volumeGUID is the local name the mount manager gives a volume: it cannot name an SMB host.
var volumeGUID = regexp.MustCompile(`^(?i)\\\\\?\\Volume\{[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\}\\`)

// localTarget accepts a link target that stays on this machine: a plain path, a
// volume GUID path, or \\?\C:\ (as C:\). Every other \\ form is refused.
func localTarget(target string) (string, error) {
	if !NetworkPath(target) || volumeGUID.MatchString(target) {
		return target, nil
	}
	if rest, ok := strings.CutPrefix(target, `\\?\`); ok && len(rest) >= 3 && rest[1] == ':' && rest[2] == '\\' &&
		(rest[0]|0x20) >= 'a' && (rest[0]|0x20) <= 'z' {
		return rest, nil
	}
	return "", networkError(target)
}

func pathParts(path string) []string {
	return slices.DeleteFunc(strings.FieldsFunc(path, func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) }),
		func(s string) bool { return s == "." })
}

// OpenRegular opens a local regular file for reading. Links are resolved first by
// ResolveLinks; the link-free path is then opened from its volume root without
// following any link, so one swapped in meanwhile makes the open fail rather than
// lead elsewhere. It opens without waiting, so a FIFO cannot block the caller.
func OpenRegular(path string) (*os.File, fs.FileInfo, error) {
	real, err := ResolveLinks(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(real)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotRegular, path)
	}
	volume := filepath.VolumeName(real)
	root, err := os.Open(volume + string(filepath.Separator))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	f, err := OpenLocal(root, strings.TrimLeft(real[len(volume):], string(filepath.Separator)), false)
	if err != nil {
		return nil, nil, err
	}
	opened, err := f.Stat()
	if err == nil && (!opened.Mode().IsRegular() || !os.SameFile(info, opened)) {
		err = lang.Errorf("%w: 여는 사이에 바뀜: %s", ErrNotRegular, path)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, opened, nil
}
