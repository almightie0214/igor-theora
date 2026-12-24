package gitops

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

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

// routeKey matches the settings that send Git's requests, with the passwords the person's Git keeps, over another server or
// to one that it does not check, or have it write what a server sends over any file.
var routeKey = regexp.MustCompile(`^http\.(.*\.)?(cookiefile|curloptresolve|proxy|savecookies|schannelusesslcainfo|ssl(cainfo|capath|verify))$|^remote\..*\.proxy$`)

// programWord is in every text that sets a key that checkSettings refuses: Git takes the names of sections and settings
// only as they are.
var (
	programWord = regexp.MustCompile(`(?i)filter|hook|askpass|fsmonitor|proxy|external|protocol|tool|lfs|command|cmd|program|helper|driver|textconv|vcs|pack|include|resolve|ssl|cookie|worktree`)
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

// ReceivePack gives the option for a push from a folder to an address, empty for none. To a repository on this PC Git
// starts the receiving side itself and tells it none of the settings of the command. What may run there is up to the
// repository that receives, by the same rule.
func ReceivePack(ctx context.Context, repo, address string) (string, error) {
	path, ok := localAddress(repo, address)
	if !ok {
		return "", nil
	}
	p, err := findReceiver(path)
	if err == nil && p != nil {
		err = p.checkSettings(ctx)
	}
	if err != nil {
		return "", err
	}
	if p != nil {
		if _, own := p.hooks(ctx); own {
			return "", nil
		}
	}
	exe, err := Executable()
	return otherSide("receive-pack", exe, noHooks), err
}

// SkippedHooks names the folders of hooks that Theora does not run by itself when it lands on a repository and pushes to an
// address, empty for none.
func SkippedHooks(ctx context.Context, repo, address string) ([]string, error) {
	var skipped []string
	p, err := findPlaces(repo)
	if err == nil {
		skipped, err = p.skipped(ctx, skipped)
	}
	if path, ok := localAddress(repo, address); ok && err == nil {
		if p, err = findReceiver(path); p != nil && err == nil {
			skipped, err = p.skipped(ctx, skipped)
		}
	}
	return skipped, err
}

func (p *places) skipped(ctx context.Context, folders []string) ([]string, error) {
	hooks, own := p.hooks(ctx)
	entries, err := os.ReadDir(hooks)
	if own || errors.Is(err, fs.ErrNotExist) {
		return folders, nil
	}
	if !slices.Contains(folders, hooks) && slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return entry.Type().IsRegular() && filepath.Ext(entry.Name()) != ".sample"
	}) {
		folders = append(folders, hooks)
	}
	return folders, err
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

// checkSettings refuses a repository in which a model may have set what Git runs, where it sends to, or that the checkout
// lies elsewhere. It starts Git to read the settings only when it must.
func (p *places) checkSettings(ctx context.Context) error {
	if doubt, err := p.doubtful(); err != nil || !doubt {
		return err
	}
	settings, err := p.list(ctx)
	if err != nil {
		return err
	}
	for _, s := range settings {
		if s.own || !s.personal() {
			continue
		}
		if s.key == "core.worktree" { // Git sets it itself in a submodule.
			top, err := p.git(ctx, "rev-parse", "--path-format=absolute", "--show-toplevel")
			if err != nil {
				return err
			}
			if top, err = PhysicalPath(strings.TrimSpace(top)); err == nil && top == p.top {
				continue
			}
		}
		return lang.Errorf("이 저장소의 Git 설정 `%s`이 모델이 쓸 수 있던 파일(%s)에 적혀 있습니다. 프로그램을 실행하거나, 보내는 길이나 파일을 쓰는 자리를 바꾸는 설정이라 이 저장소에서는 그 설정이 듣는 일을 하지 않습니다. 내용을 살펴보고 그 파일에서 지우세요. 직접 정한 프로그램이나 프록시이면 git config --global로 옮기세요", s.key, filepath.Clean(s.file))
	}
	return nil
}
