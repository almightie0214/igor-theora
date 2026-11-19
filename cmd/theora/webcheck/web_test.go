package webcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebCheck(t *testing.T) {
	web, err := filepath.Abs(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if err := readWebInputs(web); err != nil {
		t.Fatal(err)
	}
	ensureWebDependencies(t, web)
	runNPM(t, web, "run", "check")
}

// Go's test cache does not observe npm's reads. ReadDir records directory
// membership (including new files); opens record the individual input metadata.
func readWebInputs(web string) error {
	entries, err := os.ReadDir(web)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if _, err := os.ReadFile(filepath.Join(web, entry.Name())); err != nil {
			return err
		}
	}
	for _, dir := range []string{"src", "e2e", "node_modules"} {
		if err := readInputTree(filepath.Join(web, dir)); err != nil {
			return err
		}
	}
	return nil
}

func readInputTree(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) && path == root {
			return nil
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		_, err = os.ReadFile(path)
		return err
	})
}

func ensureWebDependencies(t *testing.T, web string) {
	t.Helper()
	host := readNodePlatform(t)
	uncertain, err := checkWebDependencies(web, host)
	if err == nil && !uncertain {
		return
	}
	t.Logf("refresh npm installation: %v (platform uncertain: %v)", err, uncertain)
	runNPM(t, web, "ci", "--offline", "--include=dev", "--include=optional", "--no-audit", "--no-fund")
	if _, err := checkWebDependencies(web, host); err != nil {
		t.Fatalf("npm ci did not install the locked packages: %v", err)
	}
	if err := readWebInputs(web); err != nil {
		t.Fatal(err)
	}
}

type packageIdentity struct {
	Version   string `json:"version"`
	Resolved  string `json:"resolved"`
	Integrity string `json:"integrity"`
}

type packageDependencies struct {
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

type lockedPackage struct {
	packageIdentity
	packageDependencies
	Optional bool            `json:"optional"`
	OS       npmPlatformList `json:"os"`
	CPU      npmPlatformList `json:"cpu"`
	Libc     npmPlatformList `json:"libc"`
}

type npmPlatform struct {
	OS   string `json:"os"`
	CPU  string `json:"cpu"`
	Libc string `json:"libc"`
}

func (host npmPlatform) requires(pkg lockedPackage) (required, uncertain bool) {
	if !pkg.Optional {
		return true, false
	}
	if !pkg.OS.matches(host.OS) || !pkg.CPU.matches(host.CPU) {
		return false, false
	}
	if len(pkg.Libc) != 0 && host.Libc == "" {
		return false, host.OS == "linux"
	}
	// Unrestricted optional entries can belong to an excluded native package.
	constrained := len(pkg.OS)+len(pkg.CPU)+len(pkg.Libc) != 0
	return constrained && pkg.Libc.matches(host.Libc), false
}

type npmPlatformList []string

func (list *npmPlatformList) UnmarshalJSON(data []byte) error {
	if len(data) != 0 && data[0] == '"' {
		var value string
		if err := json.Unmarshal(data, &value); err != nil {
			return err
		}
		*list = npmPlatformList{value}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(list))
}

func (list npmPlatformList) matches(current string) bool {
	if len(list) == 1 && list[0] == "any" {
		return true
	}
	requiresMatch, matched := false, false
	for _, entry := range list {
		if excluded, ok := strings.CutPrefix(entry, "!"); ok {
			if current == excluded {
				return false
			}
		} else {
			requiresMatch = true
			matched = matched || current == entry
		}
	}
	return !requiresMatch || matched
}

type npmLock struct {
	Version  int                      `json:"lockfileVersion"`
	Packages map[string]lockedPackage `json:"packages"`
}

func checkWebDependencies(web string, host npmPlatform) (uncertain bool, err error) {
	var manifest packageDependencies
	var lock, installed npmLock
	if err := readJSON(filepath.Join(web, "package.json"), &manifest); err != nil {
		return false, err
	}
	if err := readJSON(filepath.Join(web, "package-lock.json"), &lock); err != nil {
		return false, err
	}
	if err := readJSON(filepath.Join(web, "node_modules", ".package-lock.json"), &installed); err != nil {
		return false, err
	}
	root, ok := lock.Packages[""]
	if !ok || lock.Version != 3 || installed.Version != 3 || len(installed.Packages) == 0 {
		return false, fmt.Errorf("missing npm v3 lock or installed inventory")
	}
	if !maps.Equal(manifest.Dependencies, root.Dependencies) ||
		!maps.Equal(manifest.DevDependencies, root.DevDependencies) ||
		!maps.Equal(manifest.OptionalDependencies, root.OptionalDependencies) {
		return false, fmt.Errorf("package.json dependencies differ from package-lock.json")
	}
	if err := checkInstalledPackages(web, lock.Packages, installed.Packages); err != nil {
		return false, err
	}
	return checkRequiredPackages(host, lock.Packages, installed.Packages)
}

func checkRequiredPackages(host npmPlatform, lock, installed map[string]lockedPackage) (uncertain bool, err error) {
	for path, want := range lock {
		if _, ok := installed[path]; path == "" || ok {
			continue
		}
		required, unknown := host.requires(want)
		if required {
			return false, fmt.Errorf("locked npm package %s is not installed", path)
		}
		uncertain = uncertain || unknown
	}
	return uncertain, nil
}

func checkInstalledPackages(web string, lock, installed map[string]lockedPackage) error {
	for path, got := range installed {
		want, ok := lock[path]
		if !ok || got.packageIdentity != want.packageIdentity {
			return fmt.Errorf("installed npm package %s differs from package-lock.json", path)
		}
		localPath, err := filepath.Localize(path)
		if err != nil || !strings.HasPrefix(path, "node_modules/") {
			return fmt.Errorf("invalid npm package path: %q", path)
		}
		var actual packageIdentity
		name := filepath.Join(web, localPath, "package.json")
		if err := readJSON(name, &actual); err != nil {
			return err
		}
		if actual.Version == "" || actual.Version != want.Version {
			return fmt.Errorf("%s: installed version %q, want %q", name, actual.Version, want.Version)
		}
	}
	return nil
}

func readJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// Node may have a different architecture from the Go binary. Unknown libc
// delegates selection of optional bindings to npm instead of assuming glibc.
const nodePlatformProbe = `
const { platform: os, arch: cpu, report } = process;
let libc = '';
if (os === 'linux') {
  report.excludeNetwork = true;
  const { header, sharedObjects } = report.getReport();
  if (header.glibcVersionRuntime) libc = 'glibc';
  else if (sharedObjects.some(file => /libc\.musl-|ld-musl-/.test(file))) libc = 'musl';
}
JSON.stringify({ os, cpu, libc });`

func readNodePlatform(t *testing.T) npmPlatform {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "node", "-p", nodePlatformProbe).Output()
	if err != nil {
		t.Fatalf("probe Node platform: %v", err)
	}
	var host npmPlatform
	if err := json.Unmarshal(out, &host); err != nil {
		t.Fatalf("decode Node platform: %v", err)
	}
	if host.OS == "" || host.CPU == "" {
		t.Fatal("Node did not report its OS and architecture")
	}
	return host
}

func runNPM(t *testing.T, web string, args ...string) {
	t.Helper()
	ctx := t.Context()
	var cleanup time.Duration
	if deadline, ok := t.Deadline(); ok {
		cleanup = time.Until(deadline) / 20
		child, cancel := context.WithDeadline(ctx, deadline.Add(-2*cleanup))
		defer cancel()
		ctx = child
	}
	cmd := exec.CommandContext(ctx, "npm", args...)
	cmd.Dir = web
	cmd.WaitDelay = cleanup
	output, err := cmd.CombinedOutput()
	t.Logf("npm %s\n%s", strings.Join(args, " "), output)
	if err != nil {
		t.Fatalf("npm %s: %v", strings.Join(args, " "), err)
	}
}
