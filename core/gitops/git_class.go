package gitops

import (
	"context"
	"strings"
	"sync"
)

type repoLock struct {
	mu                      sync.Mutex
	readers, waitingWriters int
	writer                  bool
	changed                 chan struct{}
}

func (l *repoLock) signal() {
	if l.changed != nil {
		close(l.changed)
	}
	l.changed = make(chan struct{})
}

func (l *repoLock) Lock(ctx context.Context, write bool) (func(), error) {
	l.mu.Lock()
	if l.changed == nil {
		l.changed = make(chan struct{})
	}
	if write {
		l.waitingWriters++
		l.signal()
	}
	for {
		if err := ctx.Err(); err != nil {
			if write {
				l.waitingWriters--
				l.signal()
			}
			l.mu.Unlock()
			return nil, err
		}
		available := !l.writer && l.waitingWriters == 0
		if write {
			available = !l.writer && l.readers == 0
		}
		if available {
			break
		}
		changed := l.changed
		l.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-changed:
		}
		l.mu.Lock()
	}
	if write {
		l.waitingWriters--
		l.writer = true
	} else {
		l.readers++
	}
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		if write {
			l.writer = false
		} else {
			l.readers--
		}
		l.signal()
		l.mu.Unlock()
	}, nil
}

type gitClass int

const (
	gitRead gitClass = iota
	gitWrite
	gitNetwork
	readCommands    = "|rev-parse|show|log|cat-file|ls-tree|for-each-ref|merge-base|rev-list|check-ref-format|--version|"
	writeCommands   = "|worktree|branch|update-ref|commit|merge|reset|checkout|read-tree|add|tag|notes|stash|clean|apply|am|cherry-pick|revert|rm|mv|restore|switch|prune|gc|pack-refs|repack|maintenance|status|"
	networkCommands = "|fetch|push|ls-remote|clone|"
)

func gitSubcommand(args []string) int {
	i := 0
	for i < len(args) {
		if args[i] == "--literal-pathspecs" {
			i++
			continue
		}
		if args[i] != "-c" || i+1 == len(args) {
			break
		}
		key, _, assigned := strings.Cut(args[i+1], "=")
		if !assigned || (key != "user.name" && key != "user.email") {
			break
		}
		i += 2
	}
	return i
}

func classifyGit(args []string) gitClass {
	i := gitSubcommand(args)
	if i == len(args) {
		return gitWrite
	}
	name, tail := args[i], args[i+1:]
	if strings.Contains(networkCommands, "|"+name+"|") {
		return gitNetwork
	}
	for _, arg := range tail {
		if arg == "--" {
			break
		}
		key, _, _ := strings.Cut(arg, "=")
		if key == "--textconv" || key == "--ext-diff" || key == "--filters" {
			return gitWrite
		}
	}
	switch name {
	case "archive":
		return archiveClass(tail)
	case "config":
		return configClass(tail)
	case "diff":
		return diffClass(tail)
	case "ls-files":
		return filesClass(tail)
	}
	if strings.Contains(readCommands, "|"+name+"|") {
		return gitRead
	}
	// Unknown commands, including aliases, must not bypass exclusive admission.
	if strings.Contains(writeCommands, "|"+name+"|") {
		return gitWrite
	}
	return gitWrite
}

func archiveClass(args []string) gitClass {
	class := gitRead
	for _, arg := range args {
		if arg == "--" {
			break
		}
		key, _, _ := strings.Cut(arg, "=")
		switch key {
		case "--remote":
			return gitNetwork
		case "-o", "--output", "--exec":
			class = gitWrite
		case "--format":
		default:
			if strings.HasPrefix(arg, "-") {
				class = gitWrite
			}
		}
	}
	return class
}

func configClass(args []string) gitClass {
	read := false
	for _, arg := range args {
		key, _, _ := strings.Cut(arg, "=")
		switch key {
		case "--get", "--get-all", "--list", "--get-regexp":
			read = true
		case "--local", "--global", "--system", "--includes", "--no-includes", "--show-origin", "--show-scope", "--null", "-z", "--bool", "--int", "--bool-or-int", "--path", "--type":
		default:
			if strings.HasPrefix(arg, "-") {
				return gitWrite
			}
		}
	}
	if read {
		return gitRead
	}
	return gitWrite
}

func diffClass(args []string) gitClass {
	cached := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--no-index" {
			return gitWrite
		}
		if arg == "--cached" || arg == "--staged" {
			cached = true
		}
	}
	if cached {
		return gitRead
	}
	revisions := 0
	for _, arg := range args {
		if arg == "--" {
			break
		}
		switch arg {
		case "--name-only", "--name-status", "--stat", "--numstat", "--shortstat", "--binary", "--no-renames", "--no-textconv", "--no-ext-diff", "-z", "--exit-code", "--quiet", "-p", "--patch":
		default:
			if strings.HasPrefix(arg, "-") {
				return gitWrite
			}
			revisions++
			if strings.Contains(arg, "..") {
				revisions++
			}
		}
	}
	if revisions >= 2 {
		return gitRead
	}
	return gitWrite
}

func filesClass(args []string) gitClass {
	for _, arg := range args {
		if arg == "--" {
			break
		}
		key, _, _ := strings.Cut(arg, "=")
		switch key {
		case "-z", "--stage", "-s", "--cached", "-c", "--debug", "--full-name", "--deduplicate", "-t", "-v", "-f", "--unmerged", "-u", "--resolve-undo", "--sparse", "--abbrev", "--format", "--with-tree", "--error-unmatch":
		default:
			if strings.HasPrefix(arg, "-") {
				return gitWrite
			}
		}
	}
	return gitRead
}

func gitArguments(dir, hooks string, args []string, class gitClass) []string {
	argv := []string{"-C", dir, "-c", "core.hooksPath=" + hooks, "-c", "commit.gpgsign=false", "-c", "advice.detachedHead=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "core.fsmonitor=false"}
	if class == gitNetwork {
		argv = append(argv, "-c", "fetch.writeCommitGraph=false", "-c", "fetch.bundleURI=", "-c", "fetch.recurseSubmodules=false")
	}
	i := gitSubcommand(args)
	argv = append(argv, args[:i+1]...)
	if class == gitRead && (args[i] == "diff" || args[i] == "show" || args[i] == "log") {
		argv = append(argv, "--no-textconv", "--no-ext-diff")
	}
	argv = append(argv, args[i+1:]...)
	if class == gitRead && args[i] == "diff" && !hasGitSeparator(args[i+1:]) {
		// A pair of filenames must not run worktree filters under reader admission.
		argv = append(argv, "--")
	}
	return argv
}

func hasGitSeparator(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return true
		}
	}
	return false
}

func authDiagnostic(diag string) bool {
	return strings.Contains(diag, "Authentication failed") || strings.Contains(diag, "could not read Username") ||
		strings.Contains(diag, "could not read Password") || strings.Contains(diag, "Permission denied (publickey)") ||
		strings.Contains(diag, "terminal prompts disabled")
}

// Git inserts the address between "repository" and the failure phrase.
func absentRepositoryDiagnostic(diag string) bool {
	lower := strings.ToLower(diag)
	if strings.Contains(lower, "does not appear to be a git repository") {
		return true
	}
	if !strings.Contains(lower, "repository") {
		return false
	}
	return strings.Contains(lower, "not found") || strings.Contains(lower, "does not exist")
}

func unreachableDiagnostic(diag string) bool {
	return strings.Contains(diag, "Could not resolve host") || strings.Contains(diag, "Failed to connect") ||
		strings.Contains(diag, "Connection refused") || strings.Contains(diag, "Connection timed out")
}

func gitCause(diag string) string {
	switch {
	case strings.Contains(diag, "unable to access") && strings.Contains(diag, "config"), strings.Contains(diag, "unknown error occurred while reading the configuration files"):
		return "config_unreadable"
	case authDiagnostic(diag):
		return "auth_failed"
	case absentRepositoryDiagnostic(diag):
		return "repository_not_found"
	case unreachableDiagnostic(diag):
		return "network_unreachable"
	case strings.Contains(diag, "Permission denied"):
		return "permission_denied"
	case strings.Contains(diag, "commondir"), strings.Contains(diag, "gitdir"):
		return "worktree_incomplete"
	case strings.Contains(diag, ".lock': File exists"), strings.Contains(diag, "cannot lock ref"):
		return "lock_held"
	case strings.Contains(diag, "bad object"), strings.Contains(diag, "not a valid object name"), strings.Contains(diag, "unknown revision"):
		return "object_missing"
	case strings.Contains(diag, "not a git repository"):
		return "not_repository"
	default:
		return "unknown"
	}
}
