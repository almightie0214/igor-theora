package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func checkConfigRunIdleTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	for _, tc := range []struct {
		data string
		want time.Duration
	}{
		{`{}`, 30 * time.Minute},
		{`{"tools":{"run_idle_timeout":"1ns"}}`, time.Nanosecond},
		{`{"tools":{"run_idle_timeout":"45m"}}`, 45 * time.Minute},
	} {
		cfg, err := Parse(path, []byte(tc.data))
		if err != nil || time.Duration(cfg.Tools.RunIdleTimeout) != tc.want {
			t.Fatalf("%s: tools=%+v err=%v", tc.data, cfg.Tools, err)
		}
	}
}

// An unknown setting key is a load error, not a warning, wherever it appears.
func checkConfigUnknownKeysRejected(t *testing.T) {
	shared := configHome(t)
	project := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	writeSettingsFile(t, project, `{"project":{"branch":"main"}}`)
	for _, tc := range []struct {
		name, data, field string
	}{
		{"top level", `{"typo":1}`, "typo"},
		{"nested", `{"limits":{"no_progress_window":7,"typo":1}}`, "typo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSettingsFile(t, shared, tc.data)
			if cfg, err := Load(project); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: load=%+v err=%v", tc.data, cfg, err)
			}
			if cfg, err := Parse(project, []byte(tc.data)); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: parse=%+v err=%v", tc.data, cfg, err)
			}
		})
	}
	// A project file carries the project member alone; the shared file stays valid here.
	writeSettingsFile(t, shared, `{}`)
	for _, tc := range []struct{ name, data, field string }{
		{"project file top level key", `{"limits":{"no_progress_window":7}}`, "limits"},
		{"project file nested key", `{"project":{"branch":"main","landing":"pr"}}`, "landing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSettingsFile(t, project, tc.data)
			if cfg, err := Load(project); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: load=%+v err=%v", tc.data, cfg, err)
			}
			if cfg, err := ParseWith(project, []byte(tc.data), nil); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("%s: parse=%+v err=%v", tc.data, cfg, err)
			}
		})
	}
}
