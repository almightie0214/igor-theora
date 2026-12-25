package snapshot

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// Restore writes only to the saved metadata directory. Ref and object
// directories must not redirect those writes through a link planted during a turn.
// It tells whether it made the repository anew.
func (r *Repo) repairGitDir(ctx context.Context, t Turn) (remade bool, err error) {
	for _, dir := range []string{t.GitDir, t.CommonDir} {
		resolved, err := resolveDestination(dir)
		if err != nil {
			return false, err
		}
		if fileio.NormalizedPath(dir) != fileio.NormalizedPath(resolved) {
			return false, lang.Errorf("Git 폴더의 실제 경로가 바뀜: %s", dir)
		}
	}
	if err := checkGitEntries(t.CommonDir); err != nil {
		return false, err
	}
	if fileio.NormalizedPath(t.CommonDir) != fileio.NormalizedPath(t.GitDir) {
		if err := checkGitEntries(t.GitDir); err != nil {
			return false, err
		}
		// The linked checkout's common repository also belongs to other worktrees.
		return false, nil
	}
	for _, entry := range []string{"HEAD", "objects", "refs"} {
		_, err := os.Lstat(filepath.Join(t.GitDir, entry))
		if errors.Is(err, os.ErrNotExist) {
			return true, r.projectGit(ctx, t, "init", "--template=", "--object-format="+t.Format, "--initial-branch=main")
		}
		if err != nil {
			return false, err
		}
	}
	return false, nil
}

func checkGitEntries(dir string) error {
	return filepath.WalkDir(dir, func(name string, d fs.DirEntry, err error) error {
		if name == dir && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return lang.Errorf("Git 복원 경로에 연결이 있음: %s", name)
		}
		if d.IsDir() && filepath.Dir(name) == dir && (d.Name() == "hooks" || d.Name() == "modules") {
			return filepath.SkipDir
		}
		return nil
	})
}
