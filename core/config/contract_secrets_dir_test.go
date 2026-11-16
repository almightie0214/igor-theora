package config

import (
	"path/filepath"
	"testing"
)

func TestSecretsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	got, err := SecretsDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".theora", "secrets"); got != want {
		t.Fatalf("SecretsDir = %q, want %q", got, want)
	}
	settings, err := SettingsDir()
	if err != nil {
		t.Fatal(err)
	}
	if settings != filepath.Join(home, ".theora", "config") || settings == got {
		t.Fatalf("settings and secrets are not separated: %q, %q", settings, got)
	}
	theoraHome, err := HomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if got != SecretsIn(theoraHome) {
		t.Fatalf("SecretsDir = %q, SecretsIn(HomeDir()) = %q", got, SecretsIn(theoraHome))
	}
	other := t.TempDir()
	if got, want := SecretsIn(other), filepath.Join(other, "secrets"); got != want {
		t.Fatalf("SecretsIn = %q, want %q", got, want)
	}
}
