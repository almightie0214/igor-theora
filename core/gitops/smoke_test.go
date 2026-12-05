package gitops

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func gitRun(dir string, args ...string) (string, error) {
	name, err := gitExecutable()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(name, append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@local", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func gitTest(t *testing.T, dir string, args ...string) string {
	out, err := gitRun(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
