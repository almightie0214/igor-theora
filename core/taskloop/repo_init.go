package taskloop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
	"github.com/almightie0214/igor-theora/core/lang"
)

type RepoInit struct {
	Folder   string   `json:"folder"`
	Files    int      `json:"files"`
	Bytes    int64    `json:"bytes"`
	Steps    []string `json:"steps"`
	commands []repoInitCommand
}

type repoInitCommand struct {
	args  []string
	input []byte
}

func (g Task) PlanRepoInit(ctx context.Context) (*RepoInit, error) {
	p := &RepoInit{Folder: g.Repo}
	ignored, paths, err := p.scan(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := userIdentity(ctx, g.Repo); err != nil {
		return nil, lang.Errorf("첫 커밋의 Git 사용자 이름·메일 확인 실패: %w\n설정: git config --global user.name \"이름\" / git config --global user.email \"메일\"", err)
	}
	include := ".gitignore가 없어 전부 담음"
	if ignored {
		include = ".gitignore가 빼는 파일은 담지 않음"
	}
	if junctions := len(paths) - 1; junctions > 0 {
		include += fmt.Sprintf(" · 정션 %d개는 담지 않음", junctions)
	}
	p.Steps = append(p.Steps, "이 폴더에 git 저장소를 만듦 (git init, 브랜치 "+g.Base+")")
	p.commands = append(p.commands, repoInitCommand{args: []string{"init", "--template=", "--initial-branch=" + g.Base}})
	p.Steps = append(p.Steps, "폴더의 파일을 첫 커밋으로 담음 · "+include)
	p.commands = append(p.commands,
		repoInitCommand{args: []string{"add", "--all", "--pathspec-from-file=-", "--pathspec-file-nul"}, input: []byte(strings.Join(paths, "\x00") + "\x00")},
		repoInitCommand{args: []string{"-c", "maintenance.auto=false", "-c", "user.useConfigOnly=true", "commit", "--allow-empty", "--no-gpg-sign", "-m", "첫 커밋"}},
	)
	p.Steps = append(p.Steps, "원격은 만들지 않음 · push하지 않음")
	return p, nil
}

func (p *RepoInit) scan(ctx context.Context) (ignored bool, paths []string, err error) {
	paths = []string{"."}
	for dirs := []string{"."}; len(dirs) != 0; dirs = dirs[1:] {
		if err := ctx.Err(); err != nil {
			return false, nil, err
		}
		dir := dirs[0]
		parent := filepath.Join(p.Folder, dir)
		entries, err := os.ReadDir(parent)
		if err = errors.Join(err, p.nested(dir)); err != nil {
			return false, nil, err
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == ".git" {
				continue // An open sandbox's placeholder.
			}
			junction, err := fileio.IsJunction(parent, entry)
			if err != nil {
				return false, nil, err
			}
			switch {
			case junction:
				paths = append(paths, ":(exclude,literal)"+filepath.ToSlash(filepath.Join(dir, name)))
			case entry.IsDir():
				dirs = append(dirs, filepath.Join(dir, name))
			case entry.Type().IsRegular() || entry.Type()&os.ModeSymlink != 0:
				if err := p.count(entry); err != nil {
					return false, nil, err
				}
				ignored = ignored || dir == "." && name == ".gitignore" && entry.Type().IsRegular()
			}
		}
	}
	return ignored, paths, nil
}

func (p *RepoInit) count(file os.DirEntry) error {
	info, err := file.Info()
	if err != nil {
		return err
	}
	p.Files++
	p.Bytes += info.Size()
	return nil
}

// nested refuses a folder with a repository of its own.
func (p *RepoInit) nested(dir string) error {
	git, err := gitops.HasGit(filepath.Join(p.Folder, dir))
	if git {
		err = lang.Errorf("안에 git 저장소가 있어 여기에 저장소를 만들 수 없음 (예: %s)", dir)
	}
	return err
}

func (p *RepoInit) Create(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Claim the path before Git runs so cleanup owns only this directory. An open sandbox keeps it with a placeholder.
	dir := filepath.Join(p.Folder, ".git")
	made := os.Mkdir(dir, 0755)
	if made != nil {
		if git, err := gitops.HasGit(p.Folder); err != nil || git {
			return made
		}
	}
	opts := []string{"--git-dir=.git", "--work-tree=.", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}
	for _, cmd := range p.commands {
		if _, err := userGit(ctx, p.Folder, nil, cmd.input, append(opts, cmd.args...)...); err != nil {
			if cleanup := clearFolder(dir, made == nil); cleanup != nil {
				return errors.Join(err, lang.Errorf("남은 Git 폴더 %s 정리 실패: %w", dir, cleanup))
			}
			return err
		}
	}
	return nil
}

// clearFolder empties a folder, and with whole removes it too.
func clearFolder(dir string, whole bool) error {
	entries, err := os.ReadDir(dir)
	errs := []error{err}
	for _, entry := range entries {
		errs = append(errs, os.RemoveAll(filepath.Join(dir, entry.Name())))
	}
	if err := errors.Join(errs...); err != nil || !whole {
		return err
	}
	return os.Remove(dir)
}
