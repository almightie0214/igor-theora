package gate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunCommandLowIntegrity(t *testing.T) {
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		result, err := RunCommand(context.Background(), dir, childArgs("mark", "never", "x", "0"), Options{LowIntegrity: true})
		if err == nil || !strings.Contains(err.Error(), "low integrity requires Windows") || result.ExitCode != -1 {
			t.Fatalf("result=%+v, error=%v", result, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "never")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("command ran: %v", err)
		}
		return
	}
	a, b, c := labelDirectory(t), labelDirectory(t), labelDirectory(t)
	for _, dir := range []string{a, c} {
		if err := LabelLow(dir); err != nil {
			t.Fatal(err)
		}
	}
	// C is not a configured folder: MIC allows any Low-labelled location.
	for _, dir := range []string{a, c} {
		checkLowWrite(t, dir, "f.txt", true, true)
	}
	checkLowWrite(t, b, "f.txt", true, false)
	checkLowWrite(t, b, "f.txt", false, true)
	result, err := RunCommand(context.Background(), b, []string{"cmd", "/c", "type f.txt"}, Options{LowIntegrity: true})
	if err != nil || result.ExitCode != 0 || strings.TrimSpace(string(result.Stdout)) != "x" {
		t.Fatalf("Medium file read: result=%+v, error=%v", result, err)
	}
}

func TestLabelLowIdempotent(t *testing.T) {
	dir := labelDirectory(t)
	for range 2 {
		if err := LabelLow(dir); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			labelAccess(t, dir, "M") // A repeated label must not need WRITE_OWNER.
		}
	}
	if runtime.GOOS == "windows" {
		checkLowWrite(t, dir, "before.txt", true, true)
		labelAccess(t, dir, "F")
	}
	for range 2 {
		if err := UnlabelLow(dir); err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			labelAccess(t, dir, "M")
		}
	}
	if runtime.GOOS == "windows" {
		checkLowWrite(t, dir, "after.txt", true, false)
	}
}

func TestLabelLowInheritance(t *testing.T) {
	if runtime.GOOS != "windows" {
		return
	}
	dir := labelDirectory(t)
	before, after := filepath.Join(dir, "before"), filepath.Join(dir, "after")
	if err := os.Mkdir(before, 0700); err != nil {
		t.Fatal(err)
	}
	if err := LabelLow(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(after, 0700); err != nil {
		t.Fatal(err)
	}
	for _, child := range []string{before, after} {
		checkLowWrite(t, child, "f.txt", true, true)
	}
	if err := UnlabelLow(dir); err != nil {
		t.Fatal(err)
	}
	for _, child := range []string{before, after} {
		checkLowWrite(t, child, "blocked.txt", true, false)
	}
}

func TestLabelMissingDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent")
	for _, label := range []func(string) error{LabelLow, UnlabelLow} {
		err := label(path)
		if (runtime.GOOS == "windows") != (err != nil) {
			t.Fatalf("label missing directory: %v", err)
		}
	}
}

func TestIsLowLabeled(t *testing.T) {
	dir := labelDirectory(t)
	if low, err := IsLowLabeled(dir); err != nil || low {
		t.Fatalf("initial label: %t %v", low, err)
	}
	if err := LabelLow(dir); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		low, err := IsLowLabeled(dir)
		if err != nil || low != (runtime.GOOS == "windows") {
			t.Fatalf("Low label: %t %v", low, err)
		}
	}
	if runtime.GOOS == "windows" {
		checkLowWrite(t, dir, "unchanged.txt", true, true)
	}
	if err := UnlabelLow(dir); err != nil {
		t.Fatal(err)
	}
	if low, err := IsLowLabeled(dir); err != nil || low {
		t.Fatalf("removed label: %t %v", low, err)
	}
	low, err := IsLowLabeled(filepath.Join(dir, "absent"))
	if low || (err != nil) != (runtime.GOOS == "windows") {
		t.Fatalf("missing directory: %t %v", low, err)
	}
}

func labelDirectory(t *testing.T) string {
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		// Inherited Modify access need not include WRITE_OWNER, which setting
		// a mandatory label requires. Give the fixture owner Full Control.
		labelAccess(t, dir, "F")
	}
	return dir
}

func labelAccess(t *testing.T, dir, rights string) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("icacls", dir, "/grant:r", "*"+account.Uid+":(OI)(CI)"+rights).CombinedOutput()
	if err != nil {
		t.Fatalf("grant fixture access: %s: %v", output, err)
	}
}

func checkLowWrite(t *testing.T, dir, name string, low, allowed bool) {
	path := filepath.Join(dir, name)
	result, err := RunCommand(context.Background(), dir, []string{"cmd", "/c", "echo x> " + name}, Options{LowIntegrity: low})
	if allowed {
		data, readErr := os.ReadFile(path)
		if err != nil || result.ExitCode != 0 || readErr != nil || strings.TrimSpace(string(data)) != "x" {
			t.Fatalf("write %q: result=%+v, error=%v, data=%q, read error=%v", path, result, err, data, readErr)
		}
		return
	}
	if err == nil || result.ExitCode <= 0 {
		t.Fatalf("write should be denied by MIC: result=%+v, error=%v", result, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("denied write created %q: %v", path, err)
	}
}
