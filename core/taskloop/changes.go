package taskloop

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/snapshot"
)

// changeSummary is what model inputs carry of a change list: counts and the
// folders touched. Its size follows the repository's top two folder levels,
// not the number of files, so a piece that writes thousands of files cannot
// push a handoff past the model's window. Reviews see the full patch.
type changeSummary struct {
	Files    int            `json:"files"`
	Statuses map[string]int `json:"statuses,omitempty"` // A, M, D, R
	Folders  []folderCount  `json:"folders,omitempty"`
}

type folderCount struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
}

func summarize(changes []snapshot.Change) changeSummary {
	s := changeSummary{Files: len(changes)}
	if len(changes) == 0 {
		return s
	}
	s.Statuses = map[string]int{}
	counts := map[string]int{}
	for _, c := range changes {
		s.Statuses[c.Status]++
		counts[folderOf(c.Path)]++
	}
	for p, n := range counts {
		s.Folders = append(s.Folders, folderCount{p, n})
	}
	slices.SortFunc(s.Folders, func(a, b folderCount) int { return cmp.Compare(a.Path, b.Path) })
	return s
}

// folderOf keeps at most the first two folders of a file's path; a file at
// the root is ".".
func folderOf(name string) string {
	dir := path.Dir(name)
	if dir == "." {
		return dir
	}
	parts := strings.SplitN(dir, "/", 3)
	return strings.Join(parts[:min(len(parts), 2)], "/")
}
