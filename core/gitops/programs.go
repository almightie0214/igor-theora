package gitops

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/lang"
)

// A repository names programs that Git runs: hooks, and the filters and commands in its settings. The person's own Git
// runs them because the person chose them. Theora's Git runs outside the sandbox on folders that a model writes, so it
// runs only those that no model could have written. ProjectCommand is the one place that decides it, by the Git
// command alone.
var (
	// inert commands run no program of a repository once its hooks and file system monitor are off and a partial clone
	// fetches nothing it lacks.
	inert = []string{"branch", "check-ignore", "check-ref-format", "clone", "config", "for-each-ref", "init", "log", "ls-files", "ls-tree", "merge-base", "remote", "rev-parse", "show-ref", "var", "worktree"}
	// pressed commands run for a person who asked for just that, with every hook the repository has, as in their own
	// terminal.
	pressed = []string{"commit", "switch"}
	// hooked commands run by themselves with the repository's hooks, unless a model could have written these. All others
	// run without hooks.
	hooked = []string{"apply", "fetch", "hook", "push", "read-tree", "symbolic-ref", "update-ref"}
)

// programKey matches the settings, as git config --list prints their names, that make a command Theora uses run a
// program. It opens no editor or pager, and runs no merge driver but Git's own.
var programKey = regexp.MustCompile(`^(filter|hook)\.|^core\.(askpass|fsmonitor|gitproxy)$|^diff\.external$|^protocol\.(.*\.)?allow$|^(diff|guitool|merge)tool\..*\.path$|^lfs\.(.*\.)?(extension|customtransfer|standalonetransferagent)(\.|$)|(command|cmd|program|hook|helper|driver|textconv|vcs|uploadpack|receivepack)$`)

// programWord is in every text that sets a programKey: Git takes the names of sections and settings only as they are.
var (
	programWord = regexp.MustCompile(`(?i)filter|hook|askpass|fsmonitor|proxy|external|protocol|tool|lfs|command|cmd|program|helper|driver|textconv|vcs|pack|include`)
	includeWord = regexp.MustCompile(`(?i)include`)
)

const noHooks = "core.hooksPath=" + os.DevNull

// policy gives the options and variables that keep a command from running what a model may have written, and refuses the
// command when the repository's settings name such a program.
func policy(ctx context.Context, repo string, args []string) (options, env []string, err error) {
	// A folder that a model filled like a bare repository is none.
	options = []string{"-c", "safe.bareRepository=explicit"}
	name := subcommand(args)
	places, err := findPlaces(repo)
	if err == nil {
		err = places.checkSettings(ctx)
	}
	switch {
	case slices.Contains(inert, name):
		options = append(options, "-c", "core.fsmonitor=false", "-c", noHooks)
		if err != nil {
			env = []string{"GIT_NO_LAZY_FETCH=1"}
		}
		return options, env, nil
	case err != nil || slices.Contains(pressed, name):
		return options, nil, err
	case slices.Contains(hooked, name):
		if hooks, own := places.hooks(ctx); own {
			return append(options, "-c", "core.hooksPath="+filepath.ToSlash(hooks)), nil, nil
		}
	}
	return append(options, "-c", noHooks), nil, nil
}

// CheckPrograms refuses a repository whose settings name a program that a model may have written.
func CheckPrograms(ctx context.Context, repo string) error {
	places, err := findPlaces(repo)
	if err != nil {
		return err
	}
	return places.checkSettings(ctx)
}

// SkippedHooks names the folder of the repository's hooks when Theora runs none of them by itself, empty otherwise.
func SkippedHooks(ctx context.Context, repo string) (string, error) {
	places, err := findPlaces(repo)
	if err != nil {
		return "", err
	}
	hooks, own := places.hooks(ctx)
	entries, err := os.ReadDir(hooks)
	if own || errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if !slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return entry.Type().IsRegular() && filepath.Ext(entry.Name()) != ".sample"
	}) {
		hooks = ""
	}
	return hooks, err
}

// place is one checkout Git may find for a folder, and what Git reads for it, by its physical path.
type place struct {
	top      string
	settings []string
	hooks    string
	// linked tells that a file a model can write leads to the Git folder.
	linked bool
}

type places struct {
	repo string
	kept keptFiles
	all  []place
	top  string // the checkout that Git takes, going no further up
}

// findPlaces lists the checkouts from a folder up. Git may turn down one that a model made, so all count.
func findPlaces(repo string) (*places, error) {
	kept, err := readKept()
	if err != nil {
		return nil, err
	}
	dir, err := PhysicalPath(repo)
	if err != nil {
		return nil, err
	}
	p := &places{repo: repo, kept: kept}
	for ; ; dir = filepath.Dir(dir) {
		found, err := p.place(dir)
		if err != nil {
			return nil, err
		}
		if found != nil {
			p.all = append(p.all, *found)
		}
		if filepath.Dir(dir) == dir {
			return p, nil
		}
	}
}

func (p *places) place(top string) (*place, error) {
	dot := filepath.Join(top, ".git")
	info, err := os.Stat(dot)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	folder := dot
	found := &place{top: top}
	if !info.IsDir() {
		if folder, err = p.follow(found, dot, top); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "HEAD")); err == nil && p.top == "" {
		p.top = top
	}
	common, err := p.follow(found, filepath.Join(folder, "commondir"), folder)
	if errors.Is(err, fs.ErrNotExist) {
		common, err = folder, nil
	}
	if err != nil {
		return nil, err
	}
	for _, name := range []string{filepath.Join(common, "config"), filepath.Join(common, "config.worktree"), filepath.Join(folder, "config.worktree")} {
		if physical, err := PhysicalPath(name); err == nil {
			found.settings = append(found.settings, physical)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	if found.hooks, err = PhysicalPath(filepath.Join(common, "hooks")); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return found, err
}

// follow reads the folder that a .git or commondir file names, relative to base.
func (p *places) follow(found *place, file, base string) (string, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	if physical, err := PhysicalPath(file); err != nil || !p.kept.own(physical) {
		found.linked = true
	}
	to := strings.TrimSpace(strings.TrimPrefix(string(text), "gitdir:"))
	if !filepath.IsAbs(to) {
		to = filepath.Join(base, to)
	}
	return to, nil
}

// own tells whether a file or hooks folder, by its physical path, is one that no model could have written. In a
// checkout that is only what its Git folder holds for Git: the rest came there with commits, tools and Tasks too.
func (p *places) own(file string) bool {
	for _, found := range p.all {
		if slices.Contains(found.settings, file) || file == found.hooks {
			// Behind a link that a model may have turned, only what the sandbox kept from it will do.
			return p.kept.own(file) && (!found.linked || p.kept.somewhere(file))
		}
	}
	for _, found := range p.all {
		if within(found.top, file) {
			return false
		}
		if found.top == p.top {
			break
		}
	}
	return p.kept.own(file)
}

// doubtful tells whether the text of the settings names what may be a program from elsewhere.
func (p *places) doubtful() (bool, error) {
	for _, found := range p.all {
		for _, file := range found.settings {
			text, err := os.ReadFile(file)
			word := programWord
			if p.own(file) {
				word = includeWord
			}
			if err != nil || word.Match(text) {
				return true, err
			}
		}
	}
	return false, nil
}

// checkSettings starts Git to read the settings only when it must.
func (p *places) checkSettings(ctx context.Context) error {
	if doubt, err := p.doubtful(); err != nil || !doubt {
		return err
	}
	out, err := p.git(ctx, "config", "--list", "-z", "--show-scope", "--show-origin")
	if err != nil {
		return err
	}
	fields := strings.Split(out, "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		key, value, _ := strings.Cut(fields[i+2], "\n")
		if fields[i] != "local" && fields[i] != "worktree" || !programKey.MatchString(key) || key == "core.fsmonitor" && (value == "true" || value == "false") {
			continue
		}
		file := strings.TrimPrefix(fields[i+1], "file:")
		if !filepath.IsAbs(file) {
			file = filepath.Join(p.top, file)
		}
		if physical, err := PhysicalPath(file); err != nil || !p.own(physical) {
			return lang.Errorf("이 저장소의 Git 설정 `%s`이 프로그램을 실행합니다. 모델이 쓸 수 있던 파일(%s)에 적혀 있어 이 저장소에서는 그 프로그램이 필요한 일을 하지 않습니다. 내용을 살펴보고, 직접 정한 것이면 그 파일에서 지우고 git config --global로 옮기세요", key, filepath.Clean(file))
		}
	}
	return nil
}

// hooks finds the folder Git takes the repository's hooks from and whether no model could have written it. Git names
// it, as the person's own settings may move it.
func (p *places) hooks(ctx context.Context) (dir string, own bool) {
	if len(p.all) == 0 {
		return "", false
	}
	out, err := p.git(ctx, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return "", false // The command that asks fails on this repository too, and says why.
	}
	dir, err = PhysicalPath(strings.TrimSpace(out))
	return dir, err == nil && p.own(dir)
}

func (p *places) git(ctx context.Context, args ...string) (string, error) {
	cmd, err := projectCommand(ctx, p.repo, append([]string{"-c", "safe.bareRepository=explicit"}, args...)...)
	if err != nil {
		return "", err
	}
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		err = CommandError(args, err, exit.Stderr)
	}
	return string(out), err
}

// keptFiles are, for each folder that a sandbox let a model write, the Git files in it that every such sandbox kept
// from the model.
type keptFiles map[string][]string

func keptPath() (string, error) {
	home, err := config.HomeDir()
	return filepath.Join(home, "data", "sandbox-folders.json"), err
}

func readKept() (kept keptFiles, err error) {
	path, err := keptPath()
	if err != nil {
		return nil, err
	}
	if _, err = fileio.ReadJSON(path, &kept, true); errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return kept, err
}

// OpenToModel records, before a sandbox starts, the folders it lets a model write and the Git files that it keeps from
// the model. Folders that are gone leave the record. One caller at a time writes it.
func OpenToModel(folders []string, files []string) error {
	kept, err := readKept()
	if err != nil {
		return err
	}
	if kept == nil {
		kept = keptFiles{}
	}
	for folder := range kept {
		if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
			delete(kept, folder)
		}
	}
	for _, folder := range folders {
		folder = fileio.NormalizedPath(folder)
		before, known := kept[folder]
		now := []string{}
		for _, file := range files {
			file = fileio.NormalizedPath(file)
			if within(folder, file) && !slices.Contains(now, file) && (!known || slices.Contains(before, file)) {
				now = append(now, file)
			}
		}
		kept[folder] = now
	}
	path, err := keptPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	return fileio.WriteFile(path, data, 0600)
}

func (k keptFiles) own(file string) bool {
	file = fileio.NormalizedPath(file)
	for folder, files := range k {
		if within(folder, file) && !slices.Contains(files, file) {
			return false
		}
	}
	return true
}

func (k keptFiles) somewhere(file string) bool {
	file = fileio.NormalizedPath(file)
	for _, files := range k {
		if slices.Contains(files, file) {
			return true
		}
	}
	return false
}

func within(folder, file string) bool {
	rel, err := filepath.Rel(folder, file)
	return err == nil && filepath.IsLocal(rel)
}
