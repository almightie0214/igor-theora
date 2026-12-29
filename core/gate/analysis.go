package gate

import (
	"cmp"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/core/snapshot"
)

type Flag struct{ Kind, Path, Detail string }

func flag(kind, path string) Flag {
	f := Flag{Kind: kind, Path: path}
	f.Detail = f.detail(lang.Current())
	return f
}

func (f Flag) detail(l lang.Language) string {
	switch f.Kind {
	case "test_reduction":
		return l.Say("test removed or reduced")
	case "unchecked":
		return l.Say("no check with paths covers this file")
	case "secret":
		return l.Say("added line matches a credential pattern")
	case "dependency":
		return l.Say("manifest or lockfile")
	case "build":
		return l.Say("CI, build or shell script")
	case "gate":
		return l.Say("gate definition, command path or test helper")
	}
	return f.Detail
}

var (
	dependency  = regexp.MustCompile(`^(go\.(mod|sum|work|work\.sum)|package(-lock)?\.json|.*-lock\..+|cargo\..+|pyproject\.toml|requirements.*\.txt|yarn\.lock|pnpm-lock\.yaml|poetry\.lock|uv\.lock|pipfile(\.lock)?|gemfile(\.lock)?|composer\.(json|lock)|pom\.xml|build\.gradle(\.kts)?|gradle\.lockfile)$`)
	buildFile   = regexp.MustCompile(`(^|/)(\.github/workflows/|\.circleci/|\.gitlab-ci\.ya?ml$|\.travis\.yml$|azure-pipelines\.ya?ml$|jenkinsfile$|makefile$|dockerfile(\..*)?$)|\.(sh|ps1|bat|cmd)$`)
	helper      = regexp.MustCompile(`(^|/)(testdata/|testutil/|conftest\.py$|pytest\.ini$|tox\.ini$|(jest|vitest|playwright|karma)\.config\.[^/]+$)`)
	testName    = regexp.MustCompile(`(^|/)(__tests__|tests?)/|(^|/)test_[^/]*$|(_test\.|\.test\.|\.spec\.)[^/]*$`)
	commandWord = regexp.MustCompile(`(?:"[^"]*"|'[^']*'|[^\s"'&|<>()])+|[&|()]+`)
	secret      = regexp.MustCompile(`(AKIA|ASIA)[A-Z0-9]{16}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{25,}|sk-[A-Za-z0-9_-]{16,}|-----BEGIN (?:[A-Z0-9 ]+ )?PRIVATE KEY-----|xox[baprs]-[A-Za-z0-9-]{10,}|AIza[A-Za-z0-9_-]{35}`)
)

func commandPaths(def Definition) []string {
	var paths []string
	for _, cmd := range def.Commands() {
		paths = append(paths, pathsInCommand(cmd)...)
	}
	return paths
}

// Bare program names and tool subcommands (notably "go test ./...") are
// not repository directories. Keep explicit paths and other path operands.
func pathsInCommand(cmd string) []string {
	var paths []string
	first, subcommand := true, false
	for _, word := range commandWord.FindAllString(cmd, -1) {
		if strings.ContainsAny(word[:1], "&|()") {
			first, subcommand = true, false
			continue
		}
		if _, value, ok := strings.Cut(word, "="); ok {
			word = value
		}
		word = strings.ToLower(strings.ReplaceAll(strings.Trim(word, "\"'"), "\\", "/"))
		bare := !strings.ContainsAny(word, "./")
		if first {
			first = false
			switch path.Base(strings.TrimSuffix(word, ".exe")) {
			case "go", "npm", "pnpm", "yarn", "cargo", "dotnet", "git":
				subcommand = true
			}
			if bare {
				continue
			}
		} else if subcommand && !strings.HasPrefix(word, "-") {
			subcommand = false
			if bare {
				continue
			}
		}
		name := path.Clean(strings.TrimSuffix(word, "/..."))
		if name != "." && name != "..." && !strings.HasPrefix(name, "-") {
			paths = append(paths, name)
		}
	}
	return paths
}

func gatePath(name string, paths []string) bool {
	if name == Filename || path.Base(name) == "package.json" || path.Base(name) == "makefile" || helper.MatchString(name) {
		return true
	}
	for _, prefix := range paths {
		if name == prefix || strings.HasPrefix(name, prefix+"/") {
			return true
		}
	}
	return false
}

// Git C-quotes unusual paths, and terminates unquoted names containing spaces
// with a tab. Hunk contents may themselves start with +++ or ---.
func patchPath(header string) string {
	name := strings.TrimSuffix(header, "\t")
	if strings.HasPrefix(name, "\"") {
		if raw, err := strconv.Unquote(name); err == nil {
			name = raw
		}
	}
	if name == "/dev/null" {
		return ""
	}
	_, name, _ = strings.Cut(name, "/")
	return name
}

func walkPatch(patch []byte, line func(name string, added bool, text string)) {
	var before, after string
	var hunk bool
	for s := range strings.SplitSeq(string(patch), "\n") {
		switch {
		case strings.HasPrefix(s, "diff --git "):
			before, after, hunk = "", "", false
		case strings.HasPrefix(s, "@@ "):
			hunk = true
		case hunk && strings.HasPrefix(s, "+"):
			line(after, true, s[1:])
		case hunk && strings.HasPrefix(s, "-"):
			line(before, false, s[1:])
		case !hunk && strings.HasPrefix(s, "--- "):
			before = patchPath(s[4:])
		case !hunk && strings.HasPrefix(s, "+++ "):
			after = patchPath(s[4:])
		}
	}
}

func analyze(diff snapshot.Diff, def Definition) []Flag {
	paths := commandPaths(def)
	counts := make(map[string]struct{ Added, Deleted int })
	secrets := make(map[string]bool)
	walkPatch(diff.Patch, func(name string, added bool, s string) {
		c := counts[name]
		if added {
			c.Added++
			if secret.MatchString(s) {
				secrets[name] = true
			}
		} else {
			c.Deleted++
		}
		counts[name] = c
	})
	var flags []Flag
	for _, change := range diff.Changes {
		flags = append(flags, pathFlags(change.Path, paths)...)
		if change.OldPath != "" {
			flags = append(flags, pathFlags(change.OldPath, paths)...)
		}
		old := cmp.Or(change.OldPath, change.Path)
		lost := change.Status == "D" || !testName.MatchString(strings.ToLower(change.Path)) || counts[change.Path].Added < counts[old].Deleted
		if testName.MatchString(strings.ToLower(old)) && lost {
			flags = append(flags, flag("test_reduction", old))
		}
		if !def.scoped(change.Path) && (change.OldPath == "" || !def.scoped(change.OldPath)) {
			flags = append(flags, flag("unchecked", change.Path))
		}
		if secrets[change.Path] {
			flags = append(flags, flag("secret", change.Path))
		}
	}
	return flags
}

func pathFlags(name string, refs []string) []Flag {
	var flags []Flag
	lower := strings.ToLower(name)
	if dependency.MatchString(path.Base(lower)) {
		flags = append(flags, flag("dependency", name))
	}
	if buildFile.MatchString(lower) {
		flags = append(flags, flag("build", name))
	}
	if gatePath(lower, refs) {
		flags = append(flags, flag("gate", name))
	}
	return flags
}
