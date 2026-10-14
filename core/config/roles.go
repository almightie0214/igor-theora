package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

var ErrConfigChanged = errors.New("configuration changed; reload before saving")

// Serialize role writes in this process; external editors are detected by revision.
var rolesMu sync.Mutex

// MarshalJSON leaves the optional role out of Default and init output.
func (roles Roles) MarshalJSON() ([]byte, error) {
	values := map[string]Role{"implementer": roles.Implementer, "reviewer": roles.Reviewer, "maestro": roles.Maestro, "briefer": roles.Briefer, "designer": roles.Designer}
	if !rolesEqual(roles.Babysitter, Role{}) {
		values["babysitter"] = roles.Babysitter
	}
	if !rolesEqual(roles.Curator, Role{}) {
		values["curator"] = roles.Curator
	}
	if !rolesEqual(roles.Retro, Role{}) {
		values["retro"] = roles.Retro
	}
	return json.Marshal(values)
}

func rolesRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SaveRoles replaces only roles, retaining the raw values of all other keys.
func SaveRoles(path string, roles Roles, revision string) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if rolesRevision(data) != revision {
		return "", ErrConfigChanged
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return "", err
	}
	if fields == nil {
		return "", errors.New("config must be an object")
	}
	var old map[string]json.RawMessage
	if raw, ok := fields["roles"]; ok {
		if err := json.Unmarshal(raw, &old); err != nil {
			return "", err
		}
	}
	fields["roles"] = encodeRoles(roles, old["maestro"] != nil, old["briefer"] != nil, old["designer"] != nil)
	return writeConfig(path, rawConfig(fields))
}

func writeConfig(path string, data []byte) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(path), "config-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", err
	}
	if _, err := Load(file.Name()); err != nil {
		return "", err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	return rolesRevision(data), nil
}

func encodeRoles(roles Roles, hadMaestro, hadBriefer, hadDesigner bool) []byte {
	values := map[string]any{"implementer": savedRole(roles.Implementer, Role{}), "reviewer": savedRole(roles.Reviewer, Role{})}
	if hadMaestro || !rolesEqual(roles.Maestro, roles.Implementer) {
		values["maestro"] = savedRole(roles.Maestro, roles.Implementer)
	}
	if hadBriefer || !rolesEqual(roles.Briefer, roles.Maestro) {
		values["briefer"] = savedRole(roles.Briefer, roles.Maestro)
	}
	if hadDesigner || !rolesEqual(roles.Designer, roles.Maestro) {
		values["designer"] = savedRole(roles.Designer, roles.Maestro)
	}
	if !rolesEqual(roles.Babysitter, Role{}) {
		values["babysitter"] = savedRole(roles.Babysitter, roles.Maestro)
	}
	if !rolesEqual(roles.Curator, Role{}) {
		values["curator"] = savedRole(roles.Curator, roles.Maestro)
	}
	if !rolesEqual(roles.Retro, Role{}) {
		values["retro"] = savedRole(roles.Retro, roles.Maestro)
	}
	data, _ := json.Marshal(values)
	return data
}

func savedRole(role, parent Role) any {
	if len(role.Fallback) > 0 {
		return role.Entries()
	}
	if role.ServiceTier == "default" {
		role.ServiceTier = ""
	}
	return inheritedRole(role, parent)
}

func inheritedRole(role, parent Role) map[string]json.RawMessage {
	data, _ := json.Marshal(role)
	var value map[string]json.RawMessage
	_ = json.Unmarshal(data, &value)
	if role.ServiceTier == "" && parent.ServiceTier != "" && parent.ServiceTier != "default" {
		value["service_tier"] = json.RawMessage(`"default"`)
	}
	if role.ContextTokens == 0 && parent.ContextTokens != 0 {
		value["context_tokens"] = json.RawMessage(`0`)
	}
	return value
}

func rawConfig(fields map[string]json.RawMessage) []byte {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out bytes.Buffer
	out.WriteString("{\n")
	for i, key := range keys {
		if i > 0 {
			out.WriteString(",\n")
		}
		name, _ := json.Marshal(key)
		out.WriteString("  ")
		out.Write(name)
		out.WriteString(": ")
		out.Write(fields[key])
	}
	out.WriteString("\n}\n")
	return out.Bytes()
}
