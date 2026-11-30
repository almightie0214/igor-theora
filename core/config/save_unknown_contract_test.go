package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const unknownSettingsJSON = `{
 "top_extra": {"a": 1},
 "limits": {"max_parallel_tasks": 2, "no_progress_window": 5, "limits_extra": "L"},
 "tools": {"run_idle_timeout": "19m"},
 "cache": {"chat_minutes": 20, "cache_extra": [1, 2]},
 "models": {"shown": ["codex:a", "codex:hidden"], "models_extra": true, "capabilities": {
  "codex:a": {"context_tokens": 10, "cap_extra": "C", "service_tiers": [
   {"id": "priority", "name": "Fast", "description": "", "tier_extra": "T1"},
   {"id": "flex", "name": "Flex", "description": "", "tier_extra": "T2"}]},
  "codex:hidden": {"context_tokens": 5, "cap_extra": "H"}}},
 "retro": {"every": "1d", "at": "09:00", "retro_extra": "R"},
 "assistant": {"mode": "sandbox", "folders": [], "detect_threshold": 0.65, "assistant_extra": "S", "rules": [
  {"kind": "send", "target": ["mail"], "action": "deny", "extra": "A"},
  {"kind": "send", "target": ["mail"], "action": "deny", "extra": "B"},
  {"kind": "run", "target": ["git", "status"], "outside": false, "action": "allow", "extra": "G"}]},
 "retrieval": {"method": "decision", "retrieval_extra": "Q"},
 "judge": {"provider": "typesafe", "model": "jev-preview", "url": "http://localhost:9", "judge_extra": "J"},
 "roles": {"roles_extra": "X",
  "implementer": {"provider": "codex", "model": "a", "effort": "high", "impl_extra": "I"},
  "reviewer": [
   {"provider": "codex", "model": "a", "effort": "high", "rev_extra": "RA"},
   {"provider": "claude", "model": "b", "effort": "high", "rev_extra": "RB"},
   {"provider": "xai", "model": "c", "effort": "high", "rev_extra": "RC"}]}
}`

var unknownSettingsMembers = []struct {
	path []any
	raw  string
}{
	{[]any{"top_extra"}, `{"a": 1}`},
	{[]any{"limits", "limits_extra"}, `"L"`},
	{[]any{"cache", "cache_extra"}, `[1, 2]`},
	{[]any{"models", "models_extra"}, `true`},
	{[]any{"models", "capabilities", "codex:a", "cap_extra"}, `"C"`},
	{[]any{"models", "capabilities", "codex:a", "service_tiers", 0, "tier_extra"}, `"T1"`},
	{[]any{"models", "capabilities", "codex:a", "service_tiers", 1, "tier_extra"}, `"T2"`},
	{[]any{"models", "capabilities", "codex:hidden", "cap_extra"}, `"H"`},
	{[]any{"retro", "retro_extra"}, `"R"`},
	{[]any{"assistant", "assistant_extra"}, `"S"`},
	{[]any{"assistant", "rules", 0, "extra"}, `"A"`},
	{[]any{"assistant", "rules", 1, "extra"}, `"B"`},
	{[]any{"assistant", "rules", 2, "extra"}, `"G"`},
	{[]any{"retrieval", "retrieval_extra"}, `"Q"`},
	{[]any{"judge", "judge_extra"}, `"J"`},
	{[]any{"roles", "roles_extra"}, `"X"`},
	{[]any{"roles", "implementer", "impl_extra"}, `"I"`},
	{[]any{"roles", "reviewer", 0, "rev_extra"}, `"RA"`},
	{[]any{"roles", "reviewer", 1, "rev_extra"}, `"RB"`},
	{[]any{"roles", "reviewer", 2, "rev_extra"}, `"RC"`},
}

type unknownSaveCase struct {
	name  string
	top   []string
	skip  []string
	save  func(path, revision string) error
	check func(t *testing.T, data []byte)
}

func checkSaveKeepsUnknownKeys(t *testing.T) {
	for _, tc := range unknownSaveCases() {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "theora.json")
			writeSettingsFile(t, path, unknownSettingsJSON)
			if err := tc.save(path, rolesRevision([]byte(unknownSettingsJSON))); err != nil {
				t.Fatal(err)
			}
			data := readSettingsFile(t, path)
			if _, err := Parse(path, data); err != nil {
				t.Fatal(err)
			}
			checkUnknownMembersKept(t, data, tc.skip...)
			before, after := rawFields(t, []byte(unknownSettingsJSON)), rawFields(t, data)
			for key, raw := range before {
				if !slices.Contains(tc.top, key) && !bytes.Equal(raw, after[key]) {
					t.Fatalf("unchanged member %s lost its bytes: %s", key, after[key])
				}
			}
			if tc.check != nil {
				tc.check(t, data)
			}
		})
	}
	t.Run("service tiers", checkKeepUnknownServiceTiers)
	t.Run("role chains", checkKeepUnknownRoles)
}

func unknownSaveCases() []unknownSaveCase {
	tiers := []ModelServiceTier{{ID: "priority", Name: "Fast"}, {ID: "flex", Name: "Flex"}}
	return []unknownSaveCase{
		{name: "limits", top: []string{"limits", "tools"}, save: func(path, _ string) error { return SaveLimits(path, 3, 80, "30m", "20m", nil) }},
		{name: "cache", top: []string{"cache"}, save: func(path, _ string) error { return SaveChatMinutes(path, 12, nil) }},
		{name: "shown models", top: []string{"models"}, skip: []string{"models.capabilities.codex:hidden"}, save: func(path, revision string) error {
			_, err := SaveShownModels(path, Models{Shown: []string{"codex:a"}, Capabilities: map[string]ModelCapability{"codex:a": {ContextTokens: 10, ServiceTiers: tiers}}}, revision)
			return err
		}, check: func(t *testing.T, data []byte) {
			if _, found := rawAt(data, "models", "capabilities", "codex:hidden"); found {
				t.Fatalf("hidden model capabilities kept: %s", data)
			}
		}},
		{name: "retro", top: []string{"retro"}, save: func(path, revision string) error {
			_, err := SaveRetro(path, Retro{Every: "off", At: "12:00"}, revision)
			return err
		}},
		{name: "assistant settings", top: []string{"assistant"}, save: func(path, _ string) error {
			return SaveAssistantSettings(path, "나래", "unrestricted", nil, 0.9, nil, nil)
		}, check: func(t *testing.T, data []byte) {
			checkRawEqual(t, data, []any{"assistant", "rules"}, []any{"assistant", "rules"})
		}},
		{name: "add rule", top: []string{"assistant"}, save: func(path, _ string) error {
			return AddAssistantRule(path, AssistantRule{Kind: "send", Target: []string{"slack"}, Action: "deny"}, nil)
		}, check: checkAddedRuleRaw},
		{name: "delete rule", top: []string{"assistant"}, skip: []string{"assistant.rules"}, save: func(path, _ string) error {
			return DeleteAssistantRule(path, AssistantRule{Kind: "send", Target: []string{"mail"}, Action: "deny"}, nil)
		}, check: checkDeletedRuleRaw},
		{name: "retrieval", top: []string{"retrieval"}, save: func(path, revision string) error {
			next, _, err := SaveRetrieval(path, Retrieval{Method: "embedding", Provider: "local", Model: "nomic", URL: "http://localhost:8"}, revision)
			if err != nil {
				return err
			}
			_, _, err = SaveRetrieval(path, Retrieval{Method: "decision"}, next)
			return err
		}, check: func(t *testing.T, data []byte) { checkMembersRemoved(t, data, "retrieval", "provider", "model", "url") }},
		{name: "judge", top: []string{"judge"}, save: func(path, revision string) error {
			_, _, err := SaveJudge(path, Judge{Provider: "codex", Model: "luna"}, revision)
			return err
		}, check: func(t *testing.T, data []byte) { checkMembersRemoved(t, data, "judge", "url") }},
		{name: "role", top: []string{"roles"}, save: func(path, _ string) error {
			cfg, err := Parse(path, []byte(unknownSettingsJSON))
			if err != nil {
				return err
			}
			entries := cfg.Roles.Reviewer.Entries()
			next := slices.Clone(entries)
			next[1].Effort = "low"
			_, err = SaveRole(path, "reviewer", entries, next, nil)
			return err
		}},
	}
}

func checkAddedRuleRaw(t *testing.T, data []byte) {
	for i := range 3 {
		checkRawEqual(t, data, []any{"assistant", "rules", i}, []any{"assistant", "rules", i})
	}
	added, found := rawAt(data, "assistant", "rules", 3)
	var rule AssistantRule
	if !found || json.Unmarshal(added, &rule) != nil || !reflect.DeepEqual(rule, AssistantRule{Kind: "send", Target: []string{"slack"}, Action: "deny"}) {
		t.Fatalf("rule not appended: %s", data)
	}
	if _, extra := rawAt(data, "assistant", "rules", 4); extra {
		t.Fatalf("extra rule: %s", data)
	}
}

func checkDeletedRuleRaw(t *testing.T, data []byte) {
	checkRawEqual(t, data, []any{"assistant", "rules", 0}, []any{"assistant", "rules", 1})
	checkRawEqual(t, data, []any{"assistant", "rules", 1}, []any{"assistant", "rules", 2})
	if _, extra := rawAt(data, "assistant", "rules", 2); extra || bytes.Contains(data, []byte(`"A"`)) {
		t.Fatalf("deleted rule kept: %s", data)
	}
}

func checkKeepUnknownServiceTiers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	writeSettingsFile(t, path, unknownSettingsJSON)
	tiers := []ModelServiceTier{{ID: "flex", Name: "Flex"}, {ID: "priority", Name: "Fast"}}
	models := Models{Shown: []string{"codex:a"}, Capabilities: map[string]ModelCapability{"codex:a": {ContextTokens: 10, ServiceTiers: tiers}}}
	if _, err := SaveShownModels(path, models, rolesRevision([]byte(unknownSettingsJSON))); err != nil {
		t.Fatal(err)
	}
	data := readSettingsFile(t, path)
	checkRawValue(t, data, `"T2"`, "models", "capabilities", "codex:a", "service_tiers", 0, "tier_extra")
	checkRawValue(t, data, `"T1"`, "models", "capabilities", "codex:a", "service_tiers", 1, "tier_extra")
	same := `{"models":{"shown":["codex:a"],"capabilities":{"codex:a":{"service_tiers":[{"id":"p","name":"one","description":"","x":"1"},{"id":"p","name":"two","description":"","x":"2"}]}}}}`
	writeSettingsFile(t, path, same)
	models.Capabilities["codex:a"] = ModelCapability{ServiceTiers: []ModelServiceTier{{ID: "p", Name: "two"}, {ID: "p", Name: "one"}}}
	if _, err := SaveShownModels(path, models, rolesRevision([]byte(same))); err != nil {
		t.Fatal(err)
	}
	data = readSettingsFile(t, path)
	checkRawValue(t, data, `"1"`, "models", "capabilities", "codex:a", "service_tiers", 0, "x")
	checkRawValue(t, data, `"2"`, "models", "capabilities", "codex:a", "service_tiers", 1, "x")
}

func checkKeepUnknownRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theora.json")
	writeSettingsFile(t, path, unknownSettingsJSON)
	save := func(name string, entries ...Role) []byte {
		cfg, err := Parse(path, readSettingsFile(t, path))
		if err != nil {
			t.Fatal(err)
		}
		before := map[string]Role{"implementer": cfg.Roles.Implementer, "reviewer": cfg.Roles.Reviewer}[name]
		if _, err := SaveRole(path, name, before.Entries(), entries, nil); err != nil {
			t.Fatal(err)
		}
		data := readSettingsFile(t, path)
		checkUnknownMembersKept(t, data, "roles.implementer", "roles.reviewer")
		return data
	}
	a, b, c := Role{Provider: "codex", Model: "a", Effort: "high"}, Role{Provider: "claude", Model: "b", Effort: "high"}, Role{Provider: "xai", Model: "c", Effort: "high"}
	data := save("reviewer", c, a, b)
	checkRoleExtras(t, data, "reviewer", "rev_extra", `"RC"`, `"RA"`, `"RB"`)
	low := a
	low.Effort = "low"
	data = save("reviewer", c, low, b)
	checkRoleExtras(t, data, "reviewer", "rev_extra", `"RC"`, `"RA"`, `"RB"`)
	data = save("reviewer", c, low)
	checkRoleExtras(t, data, "reviewer", "rev_extra", `"RC"`, `"RA"`)
	if bytes.Contains(data, []byte(`"RB"`)) {
		t.Fatalf("removed chain item kept its member: %s", data)
	}
	data = save("implementer", b, a)
	checkRoleExtras(t, data, "implementer", "impl_extra", "", `"I"`)
	data = save("implementer", a)
	checkRawValue(t, data, `"I"`, "roles", "implementer", "impl_extra")
	t.Run("single role", checkKeepUnknownSingleRole)
}

// A single role pairs by provider+model whether the prior value is an object or a one-item chain.
func checkKeepUnknownSingleRole(t *testing.T) {
	a := `{"provider": "codex", "model": "a", "effort": "high", "impl_extra": "I"}`
	for _, prior := range []string{a, "[" + a + "]"} {
		path := filepath.Join(t.TempDir(), "theora.json")
		for _, step := range []struct {
			role Role
			want string
		}{
			{Role{Provider: "codex", Model: "a", Effort: "low"}, `"I"`},
			{Role{Provider: "codex", Model: "b", Effort: "low"}, ""},
		} {
			writeSettingsFile(t, path, `{"roles": {"implementer": `+prior+`}}`)
			cfg, err := Parse(path, readSettingsFile(t, path))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := SaveRole(path, "implementer", cfg.Roles.Implementer.Entries(), []Role{step.role}, nil); err != nil {
				t.Fatal(err)
			}
			data := readSettingsFile(t, path)
			got, found := rawAt(data, "roles", "implementer", "impl_extra")
			if (step.want == "" && found) || (step.want != "" && string(got) != step.want) {
				t.Fatalf("prior %s, saved %s:%s: impl_extra = %s; want %q in %s", prior, step.role.Provider, step.role.Model, got, step.want, data)
			}
		}
	}
}

// checkRoleExtras expects member at each chain item, or no member where want is empty.
func checkRoleExtras(t *testing.T, data []byte, role, member string, want ...string) {
	for i, raw := range want {
		got, found := rawAt(data, "roles", role, i, member)
		if (raw == "" && found) || (raw != "" && string(got) != raw) {
			t.Fatalf("roles.%s[%d].%s = %s; want %s in %s", role, i, member, got, raw, data)
		}
	}
	if _, extra := rawAt(data, "roles", role, len(want)); extra {
		t.Fatalf("roles.%s has more than %d items: %s", role, len(want), data)
	}
}

func checkUnknownMembersKept(t *testing.T, data []byte, skip ...string) {
	for _, member := range unknownSettingsMembers {
		label := rawPathLabel(member.path)
		if slices.ContainsFunc(skip, func(prefix string) bool { return strings.HasPrefix(label, prefix) }) {
			continue
		}
		checkRawValue(t, data, member.raw, member.path...)
	}
}

func checkMembersRemoved(t *testing.T, data []byte, object string, keys ...string) {
	for _, key := range keys {
		if _, found := rawAt(data, object, key); found {
			t.Fatalf("%s.%s kept: %s", object, key, data)
		}
	}
}

func checkRawEqual(t *testing.T, data []byte, at, original []any) {
	want, found := rawAt([]byte(unknownSettingsJSON), original...)
	if !found {
		t.Fatalf("fixture has no %s", rawPathLabel(original))
	}
	checkRawValue(t, data, string(want), at...)
}

func checkRawValue(t *testing.T, data []byte, want string, path ...any) {
	if got, found := rawAt(data, path...); !found || string(got) != want {
		t.Fatalf("%s = %s (found %v); want %s in %s", rawPathLabel(path), got, found, want, data)
	}
}

func rawPathLabel(path []any) string {
	parts := make([]string, len(path))
	for i, step := range path {
		parts[i] = fmt.Sprint(step)
	}
	return strings.Join(parts, ".")
}

// rawAt returns the stored bytes at path: strings name object members and ints index arrays.
func rawAt(data []byte, path ...any) (json.RawMessage, bool) {
	for _, step := range path {
		var found bool
		switch step := step.(type) {
		case string:
			data, found = rawMemberAt(data, step)
		case int:
			var items []json.RawMessage
			if found = json.Unmarshal(data, &items) == nil && step < len(items); found {
				data = items[step]
			}
		}
		if !found {
			return nil, false
		}
	}
	return bytes.TrimSpace(data), true
}

func rawMemberAt(data []byte, key string) ([]byte, bool) {
	members, _ := decodeObjectMembers(data)
	for i := len(members) - 1; i >= 0; i-- {
		if members[i].key == key {
			return members[i].value, true
		}
	}
	return nil, false
}

func checkUnknownPairKeys(t *testing.T) {
	unmarshaler := reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	seen := map[reflect.Type]bool{}
	items := map[reflect.Type]bool{}
	var walk func(reflect.Type, bool)
	walk = func(typ reflect.Type, item bool) {
		typ = indirectType(typ)
		switch typ.Kind() {
		case reflect.Slice, reflect.Array:
			walk(typ.Elem(), true)
		case reflect.Map:
			walk(typ.Elem(), false)
		case reflect.Struct:
			// A struct with its own decoder may take the array form, as a role chain does.
			if item || reflect.PointerTo(typ).Implements(unmarshaler) {
				items[typ] = true
			}
			if !seen[typ] {
				seen[typ] = true
				walkJSONFields(typ, walk)
			}
		}
	}
	for _, root := range []reflect.Type{reflect.TypeOf(Roles{}), reflect.TypeOf(Models{})} {
		seen[root] = true
		walkJSONFields(root, walk)
	}
	for _, want := range []reflect.Type{reflect.TypeOf(Role{}), reflect.TypeOf(ModelServiceTier{})} {
		if !items[want] {
			t.Fatalf("object array item %s not found", want)
		}
	}
	for typ := range items {
		keys := unknownPairKeys[typ]
		if len(keys) == 0 {
			t.Fatalf("object array item %s has no pair keys", typ)
		}
		for _, key := range keys {
			field, ok := structFieldByJSONName(typ, key)
			if name, _ := jsonFieldName(field); !ok || name != key {
				t.Fatalf("pair key %s is not a field of %s", key, typ)
			}
		}
	}
}

func walkJSONFields(typ reflect.Type, walk func(reflect.Type, bool)) {
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if _, named := jsonFieldName(field); named && field.IsExported() {
			walk(field.Type, false)
		}
	}
}
