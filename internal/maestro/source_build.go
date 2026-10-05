package maestro

import (
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/internal/nativeprocess"
)

// SourceRoot opts in to rebuilding Bridge from the original clean main checkout.
// The running executable's Go build metadata is the comparison basis.
func sourceRevision(ctx context.Context, root string) (string, error) {
	top, err := sourceGit(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Clean(top), filepath.Clean(canonical)) {
		return "", errors.New("source must be the original checkout root")
	}
	branch, err := sourceGit(ctx, root, "symbolic-ref", "--quiet", "HEAD")
	if err != nil || branch != "refs/heads/main" {
		return "", errors.New("source must be checked out on main")
	}
	status, err := sourceGit(ctx, root, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return "", err
	}
	if status != "" {
		return "", errors.New("source checkout is dirty")
	}
	return sourceGit(ctx, root, "rev-parse", "HEAD")
}

func sourceGit(ctx context.Context, root string, args ...string) (string, error) {
	command := nativeprocess.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("source git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(output)), nil
}

func binaryRevision(path string) (string, error) {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return "", err
	}
	revision := ""
	for _, setting := range info.Settings {
		if setting.Key == "vcs.modified" && setting.Value == "true" {
			return "", errors.New("binary was built from modified source")
		}
		if setting.Key == "vcs.revision" {
			revision = setting.Value
		}
	}
	if revision == "" {
		return "", errors.New("binary has no source revision")
	}
	return revision, nil
}

func sourceNeedsBuild(ctx context.Context, root, running, head string) bool {
	if running == head {
		return false
	}
	if running == "" {
		return true
	}
	command := nativeprocess.CommandContext(ctx, "git", "-C", root, "diff", "--quiet", running, head, "--", "cmd/bridge", "internal", "web", "go.mod", "go.sum")
	return command.Run() != nil
}

func buildSource(ctx context.Context, root, head string) (string, error) {
	directory := filepath.Join(root, ".theora", "runtime")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(directory, "bridge-"+head[:12]+"-*"+executableSuffix())
	if err != nil {
		return "", err
	}
	path := file.Name()
	if err = file.Close(); err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(path)
		}
	}()
	command := nativeprocess.CommandContext(ctx, "go", "build", "-buildvcs=true", "-o", path, "./cmd/bridge")
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build Bridge: %w: %.4096s", err, output)
	}
	after, err := sourceRevision(ctx, root)
	if err != nil {
		return "", err
	}
	if after != head {
		return "", errors.New("main changed during build")
	}
	built, err := binaryRevision(path)
	if err != nil {
		return "", err
	}
	if built != head {
		return "", errors.New("built binary does not match main")
	}
	keep = true
	return path, nil
}
