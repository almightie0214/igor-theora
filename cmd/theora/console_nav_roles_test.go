package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
)

// The UI checks are source-contract checks, like the other navigation tests.
// They connect the accepted request to both consumers of the inheritance map;
// the HTTP test below also checks that map against the actual saved config.
func TestConsoleNavigateRoleInheritance(t *testing.T) {
	t.Parallel()
	js := navScript(t)
	send := consoleTextSection(t, js, "async function sendSettings(", "function settingsError(")
	requireConsoleSequence(t, js, "function settingsPayload(kind)", "if(kind==='roles')return {roles:readRoles()}", "state.settings.roles=payload.roles")
	requireConsoleSequence(t, send, "const payload=state.saveDrafts.get(kind)", "await post(path,['roles','retro','models'].includes(kind)?{revision:state.settings.revision,...payload}:payload)", "if(result.status===200)")
	success := consoleTextSection(t, send, "if(result.status===200)", "else if(result.status===409)")
	requireConsoleSequence(t, success, "if(kind==='roles') {", "for(const [name,parent] of Object.entries(state.settings.roles_inherited||{}))", "if(JSON.stringify(payload.roles[name])!==JSON.stringify(payload.roles[parent]))delete state.settings.roles_inherited[name]", "saveMark(kind,'saved')")
	if strings.Contains(success, "dataset.edited") || strings.Count(js, "delete state.settings.roles_inherited[name]") != 1 {
		t.Fatal("saved inheritance must follow the accepted payload, not later DOM edits")
	}
	read := consoleTextSection(t, js, "function readRoles(", "function autosave(")
	requireConsoleText(t, read, "service_tier:entry.querySelector('.fast-toggle').getAttribute('aria-pressed')==='true'?'priority':'default'", "context_tokens:Number(input('context_tokens').value)")
	requireConsoleSequence(t, read, "for(const name of ['maestro','briefer','designer'])", "parent=state.settings.roles_inherited?.[name]", "if(parent && card?.dataset.edited!=='true')roles[name]=roles[parent].map(r=>({...r}))")
	sync := consoleTextSection(t, js, "function syncRoleCards(", "const dragKinds=")
	requireConsoleSequence(t, sync, "const roles=readRoles()", "parent=state.settings.roles_inherited?.[name]", "const follows=parent && card.dataset.edited!=='true'", "if(follows){card.querySelector('.role-entries').innerHTML=roles[name].map")
	view := consoleTextSection(t, js, "if (!state.settings ||", "async function loadBudget(")
	requireConsoleSequence(t, view, "else if(redraw)paintSettings(state.settings)", "$('content').innerHTML=V.settings(data,")
	views := mustConsoleAsset(t, "views.js")
	requireConsoleText(t, views, "roleCards(data.roles,data.models,data.roles_inherited", "${inherited[name]?esc(roleName(inherited[name]))+' 설정을 따름':''}")
}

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
			// Pin the client's JSON comparison to SaveRoles' omission rule.
			// This is not a JS runtime test; the source checks above require the
			// same update in sendSettings' success branch before cached repaint.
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
