package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func invoke(t *testing.T, dir string, args ...string) (int, string, string) {
	var out, stderr bytes.Buffer
	code := execute(context.Background(), args, dir, &out, &stderr)
	return code, out.String(), stderr.String()
}

func TestInitRefusesExistingConfig(t *testing.T) {
	dir := t.TempDir()
	code, _, stderr := invoke(t, dir, "init")
	if code != 0 {
		t.Fatalf("init: %d %s", code, stderr)
	}
	path := filepath.Join(dir, ".theora", "config", "theora.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	code, _, stderr = invoke(t, dir, "init", "--branch", "different")
	after, err := os.ReadFile(path)
	if code != 1 || !strings.Contains(stderr, "already exists") || err != nil || !bytes.Equal(before, after) {
		t.Fatalf("second init: %d %s; changed=%v, %v", code, stderr, !bytes.Equal(before, after), err)
	}
}

func TestArgumentsAndVersion(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"run", "extra"}, {"ui", "extra"}, {"ui", "--branch", "main"}, {"ui", "--raw"}, {"ui", "--attempt", "1"}, {"ui", "--run", "1"}, {"status", "--raw"}, {"usage", "g", "extra"}, {"usage", "--branch", "main"}, {"usage", "--raw"}, {"usage", "--attempt", "1"}, {"usage", "--run", "1"}, {"log", "g/t", "--attempt", "0"}, {"init", "--project"}} {
		code, _, stderr := invoke(t, t.TempDir(), args...)
		if code != 2 || stderr == "" {
			t.Fatalf("%q: %d %s", args, code, stderr)
		}
	}
	code, out, stderr := invoke(t, t.TempDir(), "version")
	if code != 0 || !strings.HasPrefix(out, "theora ") || stderr != "" {
		t.Fatalf("version: %d %q %q", code, out, stderr)
	}
}

func TestInitRejectsBlankFlags(t *testing.T) {
	for _, flag := range []string{"--branch", "--project"} {
		for _, value := range []string{"", " \t\n"} {
			t.Run(flag+"="+value, func(t *testing.T) {
				dir := t.TempDir()
				code, _, stderr := invoke(t, dir, "init", flag, value)
				if code != 2 || !strings.Contains(stderr, flag+" must not be blank") {
					t.Errorf("blank flag: %d %s", code, stderr)
				}
				if _, err := os.Stat(filepath.Join(dir, ".theora")); !os.IsNotExist(err) {
					t.Errorf("invalid arguments created project state: %v", err)
				}
			})
		}
	}
}
