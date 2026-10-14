package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetroConfig(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	c, err := Parse(path, []byte(`{}`))
	if err != nil || c.Retro != (Retro{Every: "1d", At: "09:00"}) || c.Roles.Retro.Provider != "" {
		t.Fatalf("defaults %+v %v", c, err)
	}
	for _, every := range []string{"off", "12h", "1d", "3d", "7d"} {
		raw := `{"retro":{"every":"` + every + `","at":"23:59"},"roles":{"maestro":{"model":"grok-4.7","provider":"xai","effort":"high"},"retro":{}}}`
		c, err = Parse(path, []byte(raw))
		if err != nil || c.Retro.Every != every || c.Roles.Retro.Model != "grok-4.7" || len(c.Roles.Retro.Fallback) != 0 {
			t.Fatalf("%s: %+v %v", every, c, err)
		}
	}
	for _, raw := range []string{`{"retro":{"every":"2d"}}`, `{"retro":{"at":"9:00"}}`, `{"retro":{"at":"24:00"}}`, `{"retro":{"at":"12:60"}}`, `{"retro":null}`, `{"roles":{"retro":[]}}`, `{"roles":{"retro":{"provider":"wrong"}}}`, `{"roles":{"retro":{"context_tokens":-1}}}`} {
		if _, err := Parse(path, []byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestRetroRoleSaving(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".theora", "config", "theora.json")
	c, err := Parse(path, []byte(`{"roles":{"retro":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	// Save uses indented bytes; read them to exercise the real revision path.
	saved, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	bytes := encodeRoles(saved.Roles, true, true, true)
	if !strings.Contains(string(bytes), `"retro"`) {
		t.Fatal("retro omitted")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveRoles(path, saved.Roles, rolesRevision(raw)); err != nil {
		t.Fatal(err)
	}
	saved, err = Load(path)
	if err != nil || saved.Roles.Retro.Model != c.Roles.Retro.Model || saved.Retro != c.Retro {
		t.Fatalf("save %+v %v", saved, err)
	}
	saved.Roles.Retro = Role{}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveRoles(path, saved.Roles, rolesRevision(raw)); err != nil {
		t.Fatal(err)
	}
	saved, err = Load(path)
	if err != nil || saved.Roles.Retro.Provider != "" {
		t.Fatalf("disable %+v %v", saved, err)
	}
}
