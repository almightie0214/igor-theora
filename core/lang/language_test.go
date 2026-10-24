package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLanguageSetting(t *testing.T) {
	t.Run("read", func(t *testing.T) {
		for _, test := range []struct {
			name string
			data string
		}{
			{"empty", ""},
			{"broken", `{"language":`},
			{"unknown", `{"language":"fr"}`},
			{"missing_key", `{}`},
			{"null", `null`},
			{"wrong_type", `{"language":3}`},
		} {
			t.Run(test.name, func(t *testing.T) {
				home := t.TempDir()
				if err := os.Mkdir(filepath.Join(home, ".theora"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(home, ".theora", "language.json"), []byte(test.data), 0600); err != nil {
					t.Fatal(err)
				}
				if got := Read(home); got != "ko" {
					t.Fatalf("Read = %q; want ko", got)
				}
			})
		}
		if got := Read(t.TempDir()); got != "ko" {
			t.Fatalf("missing Read = %q; want ko", got)
		}
	})
	t.Run("save_and_current", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		if got := Current(); got != "ko" {
			t.Fatalf("missing Current = %q", got)
		}
		for _, code := range []string{"en", "ja", "zh-Hans", "zh-Hant", "ko"} {
			if err := Save(home, code); err != nil {
				t.Fatal(err)
			}
			if got := Current(); got != code {
				t.Fatalf("Current = %q; want %q", got, code)
			}
		}
		path := filepath.Join(home, ".theora", "language.json")
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := Save(home, "EN"); err == nil {
			t.Fatal("invalid language accepted")
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("invalid save changed file: %q, %v", after, err)
		}
		previous := filepath.Join(home, "previous-language.json")
		if err := os.Link(path, previous); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".theora", "language-stale.json"), []byte("unfinished"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Save(home, "ja"); err != nil || Current() != "ja" {
			t.Fatalf("stale temporary file blocked save: %v", err)
		}
		old, err := os.ReadFile(previous)
		if err != nil || !bytes.Equal(old, before) {
			t.Fatalf("save overwrote the published file instead of replacing it: %q, %v", old, err)
		}
	})
	t.Run("publish_error", func(t *testing.T) {
		home := t.TempDir()
		path := filepath.Join(home, ".theora", "language.json")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := Save(home, "en"); err == nil {
			t.Fatal("publish over directory succeeded")
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(entries) != 1 || entries[0].Name() != "language.json" {
			t.Fatalf("failed save left temporary files: %v, %v", entries, err)
		}
	})
}
