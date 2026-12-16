package testdir

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// IsolateTools clears inherited Git routing and restricts Git and Go to local test resources.
func IsolateTools() error {
	for _, env := range os.Environ() {
		key, _, _ := strings.Cut(env, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			if err := os.Unsetenv(key); err != nil {
				return err
			}
		}
	}
	// Keep Git in both the test process and its children from discovering
	// the source checkout above a plain test directory.
	root, err := baseDir()
	if err != nil {
		return err
	}
	for key, value := range map[string]string{
		"GIT_CEILING_DIRECTORIES": filepath.ToSlash(root),
		"GIT_CONFIG_GLOBAL":       os.DevNull,
		"GIT_CONFIG_NOSYSTEM":     "1",
		"GIT_ALLOW_PROTOCOL":      "file",
		"GOPROXY":                 "off",
		"GOTOOLCHAIN":             "local",
	} {
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}
	return nil
}

// Git runs a command in a test repository with the fixture identity and reports Git's diagnostics.
func Git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@localhost", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// Seed commits the given project files on main in a new directory owned by the caller.
// The repository configures its user identity; a clone must set its own.
func Seed(dir string, files map[string]string) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	if _, err := Git(dir, "init", "--template=", "-b", "main"); err != nil {
		return err
	}
	// The project's own identity, as a user's Git would give for its commits.
	for key, value := range map[string]string{"user.name": "Fixture", "user.email": "fixture@localhost"} {
		if _, err := Git(dir, "config", key, value); err != nil {
			return err
		}
	}
	for name, contents := range files {
		if !filepath.IsLocal(name) {
			return fmt.Errorf("expected a relative fixture path: %q", name)
		}
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			return err
		}
	}
	if _, err := Git(dir, "add", "."); err != nil {
		return err
	}
	_, err := Git(dir, "commit", "-m", "base")
	return err
}
