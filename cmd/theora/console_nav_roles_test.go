package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

func TestConsoleRoleInheritanceAfterSave(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"maestro", "briefer", "unchanged"} {
		t.Run(name, func(t *testing.T) {
			dir, _, c, h := writeConsole(t)
			c.models = emptyConsoleModels
			c.wake = ""
			path := filepath.Join(dir, ".theora", "config", "theora.json")
			entry := `{"provider":"xai","model":"grok-4.7","effort":"high","context_tokens":100000}`
			writeTestFile(t, path, `{"roles":{"implementer":`+entry+`,"reviewer":`+entry+`}}`)
			var cached consoleRolesSnapshot
			if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &cached); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(cached.Inherited, map[string]string{"maestro": "implementer", "briefer": "maestro", "designer": "maestro"}) {
				t.Fatal(cached.Inherited)
			}
			if name != "unchanged" {
				cached.Roles[name][0].Model = "other-model"
			}
			// readRoles lets an untouched Briefer follow the edited Maestro.
			if name == "maestro" {
				cached.Roles["briefer"] = append([]config.Role(nil), cached.Roles["maestro"]...)
				cached.Roles["designer"] = append([]config.Role(nil), cached.Roles["maestro"]...)
			}
			saveModelRoles(t, h, &cached)
			// Compare the accepted payload with SaveRoles' omission rule.
			for role, parent := range cached.Inherited {
				childJSON, err := json.Marshal(cached.Roles[role])
				if err != nil {
					t.Fatal(err)
				}
				parentJSON, err := json.Marshal(cached.Roles[parent])
				if err != nil {
					t.Fatal(err)
				}
				if string(childJSON) != string(parentJSON) {
					delete(cached.Inherited, role)
				}
			}
			checkNavRoleFile(t, h, path, cached)
			checkNavRoleSecondSave(t, h, path, cached, name)
		})
	}
}

func checkNavRoleFile(t *testing.T, h http.Handler, path string, cached consoleRolesSnapshot) {
	var stored consoleRolesSnapshot
	if err := json.Unmarshal([]byte(servedConsoleText(t, h, "/api/settings")), &stored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored.Inherited, cached.Inherited) || !reflect.DeepEqual(stored.Roles, cached.Roles) {
		t.Fatalf("cached %+v differs from stored %+v", cached, stored)
	}
	cfg, err := config.Load(path)
	if err != nil || !reflect.DeepEqual(consoleRoleLists(cfg.Roles), cached.Roles) {
		t.Fatalf("durable roles %+v, want %+v: %v", cfg.Roles, cached.Roles, err)
	}
}

func checkNavRoleSecondSave(t *testing.T, h http.Handler, path string, cached consoleRolesSnapshot, edited string) {
	// Simulate repainting from the cache with fresh, unedited role cards. Do
	// not reload settings for the next save: that would bypass the regression.
	cached.Roles["reviewer"][0].Model = "reviewer-model"
	for _, name := range []string{"maestro", "briefer", "designer"} {
		if parent := cached.Inherited[name]; parent != "" {
			cached.Roles[name] = append([]config.Role(nil), cached.Roles[parent]...)
		}
	}
	saveModelRoles(t, h, &cached)
	checkNavRoleFile(t, h, path, cached)
	want := "grok-4.7"
	if edited != "unchanged" {
		want = "other-model"
		if got := cached.Roles[edited][0].Model; got != want {
			t.Fatalf("after tab round trip and reviewer save, %s=%q, want %q", edited, got, want)
		}
	}
	// A still-inherited role must keep following later parent edits; breaking
	// every inheritance link on success would fail this second transition.
	cached.Roles["implementer"][0].Model = "implementer-model"
	for _, name := range []string{"maestro", "briefer", "designer"} {
		if parent := cached.Inherited[name]; parent != "" {
			cached.Roles[name] = append([]config.Role(nil), cached.Roles[parent]...)
		}
	}
	saveModelRoles(t, h, &cached)
	checkNavRoleFile(t, h, path, cached)
	if edited != "unchanged" && cached.Roles[edited][0].Model != want {
		t.Fatal("explicit role started following its old parent", cached.Roles)
	}
	if edited == "unchanged" && cached.Roles["briefer"][0].Model != "implementer-model" {
		t.Fatal("unchanged inheritance was broken", cached.Roles)
	}
}
