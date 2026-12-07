package config_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestSaveRoles(t *testing.T) {
	home := testdir.Home(t)
	if _, err := config.ReadRoles(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	targets := []config.Target{{Provider: "codex", Model: "model", Effort: "high"}}
	roles := config.Roles{Orchestrator: targets, Implementer: targets, Reviewer: targets}
	if err := config.SaveRoles(home, roles); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "config", "theora.json")
	const unknown = `{ "threshold": 9007199254740993, "text": "<keep>" }`
	if err := os.WriteFile(path, []byte(`{"unknown":`+unknown+`,"no_progress_minutes":23,"roles":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveRoles(home, roles); err != nil {
		t.Fatal(err)
	}
	got, err := config.ReadRoles(home)
	if err != nil || !reflect.DeepEqual(got, roles) {
		t.Fatalf("roles %+v, err %v", got, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte(`"threshold": 9007199254740993`)) || !bytes.Contains(data, []byte(`"<keep>"`)) || bytes.Contains(data, []byte("service_tier")) {
		t.Fatalf("saved settings %s, err %v", data, err)
	}
	if settings, err := config.ReadSettings(home, 0); err != nil || settings.Stall.Minutes() != 23 {
		t.Fatal(settings, err)
	}
}
