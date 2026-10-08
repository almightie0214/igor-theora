package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestAccountKeySyntax(t *testing.T) {
	t.Parallel()
	cases := []struct {
		file, suffix, key string
		number            int
		ok                bool
	}{
		{"codex-auth.json", ".json", "codex", 1, true}, {"codex-auth-2.json", ".json", "codex-2", 2, true},
		{"codex-auth-0.json", ".json", "", 0, false}, {"codex-auth-1.json", ".json", "", 0, false},
		{"codex-auth-02.json", ".json", "", 0, false}, {"codex-auth-2/else.json", ".json", "", 0, false}, {"dir/codex-auth-2.json", ".json", "", 0, false}, {`dir\\codex-auth-2.json`, ".json", "", 0, false},
		{"-2.json", ".json", "", 0, false}, {".json", ".json", "", 0, false},
		{"codex-auth-2.used", ".used", "codex-2", 2, true}, {"codex-auth-02.used", ".used", "", 0, false},
	}
	for _, tc := range cases {
		key, n, ok := accountNumberFromFile("codex", tc.file, tc.suffix)
		if key != tc.key || n != tc.number || ok != tc.ok {
			t.Errorf("%s: got %q %d %v", tc.file, key, n, ok)
		}
	}
	for _, key := range []string{"codex-0", "codex-1", "codex-02", "codex/2", "other-2"} {
		if _, _, ok := accountNumberFromKey("codex", key); ok {
			t.Errorf("accepted key %q", key)
		}
	}
}

func TestAccountOrderFromFileAndSlots(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeAuth(t, dir, "codex-auth.json")
	makeAuth(t, dir, "codex-auth-2.json")
	makeAuth(t, dir, "codex-auth-4.json")
	makeAuth(t, dir, "other-auth-2.json")
	makeAuth(t, dir, "-3.json")
	want := []string{"codex", "codex-2", "codex-4"}
	if got := readAccountOrder(dir, "codex", nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("no order file: %v", got)
	}
	writeOrder(t, dir, `{"codex":["codex-4","codex-3","codex"]}`)
	if got := readAccountOrder(dir, "codex", nil); !reflect.DeepEqual(got, []string{"codex-4", "codex", "codex-2"}) {
		t.Fatalf("missing listed file: %v", got)
	}
	checkOrderWarnings(t)
	checkAccountCache(t)
}

func checkOrderWarnings(t *testing.T) {
	dir := t.TempDir()
	makeAuth(t, dir, "codex-auth.json")
	makeAuth(t, dir, "codex-auth-2.json")
	want := []string{"codex", "codex-2"}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	for _, doc := range []string{`{`, `{"codex":["codex","codex"]}`, `{"codex":["claude"]}`, `{"codex":"codex"}`} {
		writeOrder(t, dir, doc)
		logs.Reset()
		if got := readAccountOrder(dir, "codex", logger); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v", doc, got)
		}
		if !bytes.Contains(logs.Bytes(), []byte("WARN")) {
			t.Errorf("no warning for %s", doc)
		}
	}
}

func checkAccountCache(t *testing.T) {
	dir := t.TempDir()
	writeOrder(t, dir, `{"codex":["codex-4","codex-3","codex"]}`)
	makeAuth(t, dir, "codex-auth.json")
	makeAuth(t, dir, "codex-auth-2.json")
	makeAuth(t, dir, "codex-auth-4.json")
	var cache accountOrderCache
	want := []string{"codex-4", "codex", "codex-2"}
	if got := readAccountOrderIfChanged(dir, "codex", &cache, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("initial: %v", got)
	}
	stamp := cache.stamp
	makeAuth(t, dir, "codex-auth-3.json")
	want = []string{"codex-4", "codex-3", "codex", "codex-2"}
	if got := readAccountOrderIfChanged(dir, "codex", &cache, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("listed file appeared: %v", got)
	}
	if !cache.stamp.Equal(stamp) {
		t.Fatal("reparsed order on auth change")
	}
	if err := os.Remove(filepath.Join(dir, "codex-auth-2.json")); err != nil {
		t.Fatal(err)
	}
	want = []string{"codex-4", "codex-3", "codex"}
	if got := readAccountOrderIfChanged(dir, "codex", &cache, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("file removed: %v", got)
	}
	makeAuth(t, dir, "codex-auth-5.json")
	writeOrder(t, dir, `{"claude":["claude"]}`)
	setOrderTime(t, dir, 1)
	want = []string{"codex", "codex-3", "codex-4", "codex-5"}
	if got := readAccountOrderIfChanged(dir, "codex", &cache, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("provider absent: %v", got)
	}
	makeAuth(t, dir, "codex-auth-6.json")
	writeOrder(t, dir, `{}`)
	setOrderTime(t, dir, 2)
	want = []string{"codex", "codex-3", "codex-4", "codex-5", "codex-6"}
	if got := readAccountOrderIfChanged(dir, "codex", &cache, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("empty order: %v", got)
	}
}

func makeAuth(t *testing.T, dir, name string) {
	if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
}
func writeOrder(t *testing.T, dir, value string) {
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
func setOrderTime(t *testing.T, dir string, seconds time.Duration) {
	stamp := time.Now().Add(seconds * time.Second)
	if err := os.Chtimes(filepath.Join(dir, "accounts.json"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
}
