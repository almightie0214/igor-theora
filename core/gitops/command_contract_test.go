package gitops

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func checkGitEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", "private-repository")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	env := gitEnvironment([]string{"GIT_INDEX_FILE=owned-index"}, false)
	for _, entry := range env {
		if strings.HasPrefix(entry, "GIT_DIR=") || strings.HasPrefix(entry, "GIT_CONFIG_COUNT=") {
			t.Fatal("inherited Git override", env)
		}
	}
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_INDEX_FILE=owned-index"} {
		if !slices.Contains(env, want) {
			t.Fatal("missing", want)
		}
	}
	// Git for Windows may keep network credentials in the system settings.
	network := gitEnvironment(nil, true)
	if !slices.Contains(network, "GIT_CONFIG_NOSYSTEM=0") || slices.Contains(network, "GIT_CONFIG_NOSYSTEM=1") {
		t.Fatal("network command hid the system settings", network)
	}
	local := gitEnvironment(nil, false)
	if !slices.Contains(local, "GIT_CONFIG_NOSYSTEM=1") || slices.Contains(local, "GIT_CONFIG_NOSYSTEM=0") {
		t.Fatal("local command read the system settings", local)
	}
	cause := errors.New("exit status 128")
	err := gitCommandError("git show", cause, "secret/path: Permission denied token=private")
	if !errors.Is(err, cause) || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	checkGitCauses(t)
}

func checkGitCauses(t *testing.T) {
	cause := errors.New("exit status 128")
	for _, tc := range []struct{ diagnostic, reason string }{
		{"fatal: Authentication failed for 'https://host/r.git/'", "auth_failed"},
		{"fatal: could not read Username for 'https://host': terminal prompts disabled", "auth_failed"},
		{"git@host: Permission denied (publickey).", "auth_failed"},
		{"remote: Repository not found.\nfatal: repository 'https://host/r.git/' not found", "repository_not_found"},
		{"fatal: repository 'https://host/r.git/' not found", "repository_not_found"},
		{"fatal: repository '/srv/absent.git' does not exist", "repository_not_found"},
		{"fatal: '/srv/absent.git' does not appear to be a git repository", "repository_not_found"},
		{"fatal: unable to access 'https://host/r.git/': Failed to connect to host port 443: Connection refused", "network_unreachable"},
		{"fatal: unable to access 'https://host/r.git/': Could not resolve host: host", "network_unreachable"},
	} {
		err := gitCommandError("git clone", cause, tc.diagnostic)
		if !strings.Contains(err.Error(), "cause: "+tc.reason) || strings.Contains(err.Error(), tc.diagnostic) {
			t.Fatalf("%q classified as %v, want %s", tc.diagnostic, err, tc.reason)
		}
	}
}

func TestGitArguments(t *testing.T) {
	checkGitEnvironment(t)
	for _, tc := range []struct {
		args  []string
		class gitClass
	}{
		{[]string{"show", "HEAD"}, gitRead}, {[]string{"diff", "aaa", "bbb"}, gitRead}, {[]string{"diff", "--cached"}, gitRead},
		{[]string{"diff", "--", "a", "b"}, gitWrite}, {[]string{"show", "--textconv", "HEAD"}, gitWrite},
		{[]string{"config", "--get", "key"}, gitRead}, {[]string{"config", "key", "value"}, gitWrite},
		{[]string{"worktree", "list", "--porcelain", "-z"}, gitWrite}, {[]string{"alias"}, gitWrite},
		{[]string{"push", "--", "remote", "main"}, gitNetwork}, {[]string{"fetch", "--", "remote", "main"}, gitNetwork},
		{[]string{"clone", "--", "address", "target"}, gitNetwork},
	} {
		if got := classifyGit(tc.args); got != tc.class {
			t.Fatalf("class %q=%v want=%v", tc.args, got, tc.class)
		}
		argv := gitArguments("project", "empty-hooks", tc.args, tc.class)
		for _, setting := range []string{"core.hooksPath=empty-hooks", "commit.gpgsign=false", "core.fsmonitor=false", "gc.auto=0", "maintenance.auto=false"} {
			if !slices.Contains(argv, setting) {
				t.Fatalf("missing %s: %q", setting, argv)
			}
		}
		if tc.class == gitRead && (tc.args[0] == "show" || tc.args[0] == "diff") {
			if !slices.Contains(argv, "--no-textconv") || !slices.Contains(argv, "--no-ext-diff") {
				t.Fatal(argv)
			}
		}
		if tc.class == gitNetwork && !slices.Contains(argv, "fetch.writeCommitGraph=false") {
			t.Fatal(argv)
		}
	}
}
