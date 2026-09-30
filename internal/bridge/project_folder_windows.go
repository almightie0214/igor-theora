package bridge

import "golang.org/x/sys/windows"

func projectFolderRoots() []string {
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return []string{}
	}
	roots := []string{}
	for i := range 26 {
		if drives&(1<<i) != 0 {
			roots = append(roots, string(rune('A'+i))+`:\`)
		}
	}
	return roots
}
