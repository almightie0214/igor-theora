package conversation

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/permission"
)

type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git,omitzero"`
}

// FolderList is one level of a folder: Parent is empty at a root, and an empty Path lists the roots.
type FolderList struct {
	Path    string   `json:"path"`
	Parent  string   `json:"parent"`
	Folders []Folder `json:"folders"`
}

// Folders lists the subfolders of path for choosing a project, one level per request.
// Files, dot folders and anything the locked rules keep from reading are left out.
func (e *Engine) Folders(path string) (FolderList, error) {
	if path == "" {
		return FolderList{Folders: roots()}, nil
	}
	if !filepath.IsAbs(path) {
		return FolderList{}, lang.Errorf("폴더 절대 경로가 필요함")
	}
	path = filepath.Clean(path)
	e.settings.Lock()
	rules, err := e.loadRules()
	e.settings.Unlock()
	if err != nil {
		return FolderList{}, err
	}
	locked := func(name string) bool {
		d := rules.Decide(permission.Place{}, "auto", "read", name)
		return d.Effect == "deny" && d.Rule != nil && d.Rule.Locked
	}
	if locked(path) {
		return FolderList{}, lang.Errorf("잠긴 폴더")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return FolderList{}, err
	}
	list := FolderList{Path: path, Folders: []Folder{}}
	if parent := filepath.Dir(path); parent != path {
		list.Parent = parent
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") {
			continue
		}
		full := filepath.Join(path, name)
		if !entry.IsDir() {
			// Links and junctions count when they lead to a folder.
			if entry.Type().IsRegular() {
				continue
			}
			if info, err := os.Stat(full); err != nil || !info.IsDir() {
				continue
			}
		}
		if locked(full) {
			continue
		}
		// ponytail: one stat per child for the git mark; a folder with thousands of children pays for it.
		git, _ := gitops.HasGit(full) // One that cannot be read only misses its mark.
		list.Folders = append(list.Folders, Folder{Name: name, Path: full, Git: git})
	}
	slices.SortFunc(list.Folders, func(a, b Folder) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return list, nil
}

func roots() []Folder {
	if runtime.GOOS != "windows" {
		return []Folder{{Name: "/", Path: "/"}}
	}
	var drives []Folder
	for letter := 'A'; letter <= 'Z'; letter++ {
		root := string(letter) + `:\`
		if _, err := os.Stat(root); err == nil {
			drives = append(drives, Folder{Name: root, Path: root})
		}
	}
	return drives
}
