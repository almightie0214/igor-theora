package lang

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

func languageDirectories(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	want := []Language{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(entry.Name(), "name.txt"))
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, Language{Code: entry.Name(), Name: strings.TrimSpace(string(data))})
	}
	sort.Slice(want, func(i, j int) bool {
		if want[i].Code == "ko" || want[j].Code == "ko" {
			return want[i].Code == "ko"
		}
		return want[i].Code < want[j].Code
	})
	if len(want) == 0 || want[0].Code != "ko" || !reflect.DeepEqual(Languages(), want) {
		t.Fatalf("Languages = %v; directories = %v", Languages(), want)
	}
	for _, language := range want {
		if language.Name == "" || Name(language.Code) != language.Name {
			t.Fatalf("Name(%q) = %q; want %q", language.Code, Name(language.Code), language.Name)
		}
	}
}

func languageAddedDirectory(t *testing.T) {
	fsys := fstest.MapFS{
		"ko/name.txt":  {Data: []byte("한국어\n")},
		"en/name.txt":  {Data: []byte("English\n")},
		"en/test.json": {Data: []byte(`{"안녕":"Hello"}`)},
	}
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".theora"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".theora", "language.json"), []byte(`{"language":"de"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if read(home, fsys) != "ko" || !reflect.DeepEqual(all(fsys, "안녕"), []string{"안녕", "Hello"}) {
		t.Fatal("absent directory must not be supported")
	}
	fsys["de/name.txt"] = &fstest.MapFile{Data: []byte("Deutsch\n")}
	fsys["de/test.json"] = &fstest.MapFile{Data: []byte(`{"안녕":"Hallo"}`)}
	fsys["de/notes.txt"] = &fstest.MapFile{Data: []byte("not a JSON table")}
	want := []Language{{Code: "ko", Name: "한국어"}, {Code: "de", Name: "Deutsch"}, {Code: "en", Name: "English"}}
	if got := languages(fsys); !reflect.DeepEqual(got, want) {
		t.Fatalf("languages after addition = %v; want %v", got, want)
	}
	if got := read(home, fsys); got != "de" {
		t.Fatalf("Read after addition = %q; want de", got)
	}
	if got := all(fsys, "안녕"); !reflect.DeepEqual(got, []string{"안녕", "Hallo", "Hello"}) {
		t.Fatalf("All after addition = %v", got)
	}
	for _, language := range languages(fsys)[1:] {
		if got := table(fsys, language.Code)["안녕"]; got == "" {
			t.Fatalf("%s missing translation after addition", language.Code)
		}
	}
}

func TestLanguageSetting(t *testing.T) {
	t.Run("judge_notices", func(t *testing.T) {
		for _, language := range Languages() {
			for _, purpose := range []string{"lessons", "relevant_files", "memory", "assistant_review", "assistant_detect", "uicheck"} {
				id := "judge.unused." + purpose
				if text := Text(language.Code, id); text == "" || text == id {
					t.Fatalf("%s: missing judge notice %s", language.Code, purpose)
				}
			}
		}
	})
	t.Run("directories", languageDirectories)
	t.Run("added_directory", languageAddedDirectory)
	t.Run("read", func(t *testing.T) {
		for _, test := range []struct {
			name string
			data string
		}{
			{"empty", ""},
			{"broken", `{"language":`},
			{"unknown", `{"language":"not-a-language"}`},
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
		for _, language := range Languages() {
			code := language.Code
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
