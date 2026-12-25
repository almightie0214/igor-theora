package gitops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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

const noHooks = "core.hooksPath=" + os.DevNull

// policy completes a command so that it runs nothing that a model may have written, and refuses it when the repository's
// settings allow no such thing. err is why it was not found out what these are.
func (p *places) policy(ctx context.Context, err error, args []string) (full, env []string, refused error) {
	// A folder that a model filled like a bare repository is none.
	options := []string{"-c", "submodule.recurse=false", "-c", "safe.bareRepository=explicit"}
	name := subcommand(args)
	if err == nil {
		err = p.checkSettings(ctx)
	}
	switch {
	case slices.Contains(inert, name):
		options = append(options, "-c", "core.fsmonitor=false", "-c", noHooks)
		if err != nil {
			env = []string{"GIT_NO_LAZY_FETCH=1"}
		}
		return append(options, args...), env, nil
	case err != nil:
		return nil, nil, err
	case slices.Contains(pressed, name):
		return p.withHooks(args, ""), nil, nil
	case slices.Contains(hooked, name):
		if hooks, own := p.trusted(ctx); own {
			return p.withHooks(args, hooks), nil, nil
		}
	}
	return append(append(options, "-c", noHooks), args...), nil, nil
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
