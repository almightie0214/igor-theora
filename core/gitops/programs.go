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
		if hooks, own := places.trusted(ctx); own {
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
