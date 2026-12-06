package config_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestCompactionPercent(t *testing.T) {
	home := testdir.Home(t)
	if err := os.Mkdir(filepath.Join(home, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		doc  string
		want int
	}{{"", 80}, {"{}", 80}, {`{"compaction_percent":63}`, 63}, {`{"compaction_percent":0}`, 0}, {`{"compaction_percent":101}`, 0}} {
		if tc.doc != "" {
			if err := os.WriteFile(filepath.Join(home, "config", "theora.json"), []byte(tc.doc), 0600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := config.CompactionPercent(home)
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Fatalf("%q: %d %v", tc.doc, got, err)
		}
	}
}

func TestNoProgressLimit(t *testing.T) {
	home := testdir.Home(t)
	if err := os.Mkdir(filepath.Join(home, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		doc  string
		want time.Duration
	}{{"", 20 * time.Minute}, {`{"roles":{}}`, 20 * time.Minute}, {`{"no_progress_minutes":0}`, 20 * time.Minute}, {`{"no_progress_minutes":3}`, 3 * time.Minute}, {`{"no_progress_minutes":-1}`, 0}, {`{"no_progress_minutes":9223372036854775807}`, 0}} {
		if tc.doc != "" {
			if err := os.WriteFile(filepath.Join(home, "config", "theora.json"), []byte(tc.doc), 0600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := config.NoProgressLimit(home, 20*time.Minute)
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Fatalf("%q: %s, %v", tc.doc, got, err)
		}
	}
}

func TestHomeDir(t *testing.T) {
	home := testdir.Home(t)
	if got, err := config.HomeDir(); err != nil || got != home {
		t.Fatal(got, err)
	}
	for _, value := range []string{"relative", ""} {
		t.Setenv("THEORA_HOME", value)
		if _, err := config.HomeDir(); err == nil || !strings.Contains(err.Error(), "THEORA_HOME") {
			t.Fatal(value, err)
		}
	}
	if err := os.Unsetenv("THEORA_HOME"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.HomeDir(); err == nil || !strings.Contains(err.Error(), "THEORA_HOME") || !strings.Contains(err.Error(), "bin") {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "BiN")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(home, "probe.go")
	const source = `package main
import ("fmt"; "github.com/almightie0214/igor-theora/core/config")
func main(){home,err:=config.HomeDir();if err!=nil{panic(err)};fmt.Print(home)}
`
	if err := os.WriteFile(main, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOTMPDIR", home)
	exe := filepath.Join(bin, "probe.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", exe, main).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if out, err := exec.CommandContext(t.Context(), exe).CombinedOutput(); err != nil || string(out) != home {
		t.Fatalf("%s: %v", out, err)
	}
}
func TestLanguageInHome(t *testing.T) {
	home := testdir.Home(t)
	dir := filepath.Join(home, "config")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "language.json"), []byte("{\"language\":\"en\"}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := lang.Current(); got != "en" {
		t.Fatal(got)
	}
}
