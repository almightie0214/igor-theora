package config

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestSecretDirs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dirs, err := SecretDirs()
	if err != nil {
		t.Fatal(err)
	}
	secret, err := SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".theora", "secrets")
	wantDirs := []string{want}
	for _, name := range []string{".ssh", ".aws", ".gnupg", ".codex", ".claude"} {
		wantDirs = append(wantDirs, filepath.Join(home, name))
	}
	if !slices.Equal(dirs, wantDirs) || secret != want {
		t.Fatalf("SecretDirs = %v, SecretsDir = %q, want %v", dirs, secret, wantDirs)
	}
	settings, err := SettingsDir()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(dirs, settings) || slices.Contains(dirs, filepath.Join(home, ".theora", "keys")) {
		t.Fatalf("non-secret directories denied: %v", dirs)
	}
}
