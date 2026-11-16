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
	if !slices.Equal(dirs, []string{want}) || secret != want {
		t.Fatalf("SecretDirs = %v, SecretsDir = %q, want [%q]", dirs, secret, want)
	}
	settings, err := SettingsDir()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(dirs, settings) || slices.Contains(dirs, filepath.Join(home, ".theora", "keys")) {
		t.Fatalf("non-secret directories denied: %v", dirs)
	}
}
