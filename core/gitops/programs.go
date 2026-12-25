package gitops

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A repository names programs that Git runs: hooks, and the filters and commands in its settings. The person's own Git
// runs them because the person chose them. Theora's Git runs outside the sandbox on folders that a model writes, so it
// runs only those that no model could have written. ProjectCommand is the one place that decides it, by the Git
// command alone. Only a push may be either: one that a person asked for says so (see Push).
var (
	// inert commands run no program of a repository once its hooks and file system monitor are off and a partial clone
	// fetches nothing it lacks. They run whatever its settings are.
	inert = []string{"branch", "check-ignore", "check-ref-format", "clone", "config", "for-each-ref", "init", "log", "ls-files", "ls-tree", "merge-base", "remote", "rev-parse", "show-ref", "var", "worktree"}
	// pressed commands run for a person who asked for just that, with every hook the repository has, as in their own
	// terminal.
	pressed = []string{"commit", "merge", "switch"}
	// hooked commands run by themselves with the repository's hooks, unless a model could have written these. All others
	// run without hooks.
	hooked = []string{"apply", "fetch", "hook", "push", "read-tree", "symbolic-ref", "update-ref"}

	// blind commands do not look for other repositories in the folder. Of ls-files only a call with --stage does not.
	blind = []string{"apply", "branch", "cat-file", "check-ignore", "check-ref-format", "checkout-index", "clone", "commit-tree", "config", "for-each-ref", "grep", "hash-object", "hook", "init", "log", "ls-remote", "ls-tree", "merge-base", "remote", "rev-list", "rev-parse", "show-ref", "symbolic-ref", "update-ref", "var", "worktree", "write-tree"}
	// looking commands find those in the folder, but do not start Git in the submodules when their call says so. One that is
	// in neither list is taken to start it there, as commit does to tell why it has nothing to commit.
	looking = map[string][]string{
		"diff":         {"--ignore-submodules=dirty", "--submodule=short"},
		"diff-index":   {"--cached"},
		"fetch":        {"--no-recurse-submodules"},
		"ls-files":     nil,
		"push":         {"--recurse-submodules=no"},
		"read-tree":    nil,
		"reset":        {"--quiet"},
		"status":       {"--ignore-submodules=dirty"},
		"switch":       {"--quiet"},
		"update-index": nil,
	}
)

const noHooks = "core.hooksPath=" + os.DevNull

// policy completes a command so that it runs nothing that a model may have written, and refuses it when the repository's
// settings allow no such thing.
func (p *places) policy(ctx context.Context, asked bool, args []string) (full, env []string, refused error) {
	// A folder that a model filled like a bare repository is none.
	options := []string{"-c", "submodule.recurse=false", "-c", "safe.bareRepository=explicit"}
	name := subcommand(args)
	err := p.checkCommand(ctx, name, args)
	if _, is := errors.AsType[barred](err); is {
		return nil, nil, err
	}
	// Git would fetch what a repository lacks from the address that its settings name, whatever the command.
	if name != "fetch" && name != "push" && (err != nil || p.theirs) {
		env = []string{"GIT_NO_LAZY_FETCH=1"}
	}
	switch {
	case slices.Contains(inert, name):
		return append(append(options, "-c", "core.fsmonitor=false", "-c", noHooks), args...), env, nil
	case err != nil:
		return nil, nil, err
	case asked || slices.Contains(pressed, name):
		return p.withHooks(args, ""), env, nil
	case slices.Contains(hooked, name):
		if hooks, own := p.trusted(ctx); own {
			return p.withHooks(args, hooks), env, nil
		}
	}
	return append(append(options, "-c", noHooks), args...), env, nil
}

// checkCommand looks at all that Git goes to by itself for a command.
func (p *places) checkCommand(ctx context.Context, name string, args []string) error {
	errs := []error{p.checkSettings(ctx)}
	says, listed := looking[name]
	looks := !slices.Contains(blind, name) && !(name == "ls-files" && slices.Contains(args, "--stage"))
	if looks {
		errs = append(errs, p.checkFolder(ctx))
	}
	if name == "worktree" || name == "fetch" || looks && !listed { // A fetch and a commit may tidy up.
		errs = append(errs, p.checkLinked())
	}
	if err := errors.Join(errs...); err != nil || !looks || listed && !slices.ContainsFunc(says, func(s string) bool { return !slices.Contains(args, s) }) {
		return err
	}
	if err := p.checkModules(ctx, map[string]bool{}); err != nil {
		return barred{err}
	}
	return nil
}

// checkModules looks at the settings of the submodules too, and at those of theirs: Git starts itself in there, and heeds
// none of the options of the command. A commit of some files goes by those of the last commit, whatever is staged.
func (p *places) checkModules(ctx context.Context, seen map[string]bool) error {
	top := cmp.Or(p.work, p.top)
	seen[top] = true
	staged, err := p.git(ctx, "-C", top, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	last, _ := p.git(ctx, "-C", top, "ls-tree", "-r", "-z", "HEAD") // It fails when there is none.
	for line := range strings.SplitSeq(staged+last, "\x00") {
		facts, name, _ := strings.Cut(line, "\t")
		if !strings.HasPrefix(facts, "160000 ") {
			continue
		}
		dir, err := p.kept.follow(&place{}, top, name)
		if errors.Is(err, fs.ErrNotExist) || err == nil && seen[dir] {
			continue
		}
		if err != nil {
			return err
		}
		if git, err := HasGit(dir); err != nil {
			return err
		} else if !git { // It is not fetched.
			continue
		}
		sub, err := findPlaces(dir)
		if err == nil {
			err = sub.checkSettings(ctx)
		}
		if err == nil && sub.top == dir {
			err = sub.checkModules(ctx, seen)
		}
		if err != nil {
			return err
		}
		p.theirs = p.theirs || sub.theirs
	}
	return nil
}

// withHooks completes a command that runs the person's hooks. Git hands what -c sets on to all that it starts, so the Git
// in a hook, which may work on other repositories, would heed it too. So it says by other means what the options of the
// other commands do, where it can.
func (p *places) withHooks(args []string, hooks string) (full []string) {
	if at, err := realPath(p.repo); err != nil || at != p.top { // There Git finds the repository before it looks for a bare one.
		full = append(full, "-c", "safe.bareRepository=explicit")
	}
	if doubt, err := p.doubtful(); hooks != "" && (doubt || err != nil) { // A model may name others until Git runs them.
		full = append(full, "-c", "core.hooksPath="+filepath.ToSlash(hooks))
	}
	full = append(full, args...)
	if name := subcommand(args); name == "switch" || name == "read-tree" {
		full = slices.Insert(full, slices.Index(full, name)+1, "--no-recurse-submodules")
	}
	return full
}

// CheckPrograms refuses a repository whose settings name a program that a model may have written.
func CheckPrograms(ctx context.Context, repo string) error {
	places, err := findPlaces(repo)
	if err != nil {
		return err
	}
	return places.checkSettings(ctx)
}
