package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"
)

var ErrConfigChanged = errors.New("configuration changed; reload before saving")

// Serialize configuration writes in this process.
var rolesMu sync.Mutex

// MarshalJSON leaves the optional role out of Default and init output.
func (roles Roles) MarshalJSON() ([]byte, error) {
	values := map[string]Role{"implementer": roles.Implementer, "reviewer": roles.Reviewer, "maestro": roles.Maestro, "briefer": roles.Briefer}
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

// SaveRole replaces one role after comparing its interpreted list.
func SaveRole(path, name string, before, entries []Role) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	cfg, err := Parse(path, data)
	if err != nil {
		return "", err
	}
	current := map[string]Role{"implementer": cfg.Roles.Implementer, "reviewer": cfg.Roles.Reviewer, "maestro": cfg.Roles.Maestro, "briefer": cfg.Roles.Briefer, "curator": cfg.Roles.Curator, "retro": cfg.Roles.Retro}
	role, ok := current[name]
	if !ok {
		return "", errors.New("unknown role: " + name)
	}
	var prior, next Role
	if len(before) > 0 {
		prior = before[0]
		prior.Fallback = before[1:]
	}
	if !rolesEqual(role, prior) {
		return "", ErrConfigChanged
	}
	if len(entries) > 0 {
		raw, err := json.Marshal(entries)
		if err != nil {
			return "", err
		}
		if err := json.Unmarshal(raw, &next); err != nil {
			return "", err
		}
	} else if name != "curator" && name != "retro" {
		return "", errors.New("role list must not be empty")
	}
	parent := current[map[string]string{"maestro": "implementer", "briefer": "maestro", "curator": "maestro", "retro": "maestro"}[name]]
	updated, err := encodeRoleChange(data, name, next, parent)
	if err != nil {
		return "", err
	}
	return writeConfig(path, updated)
}

func encodeRoleChange(data []byte, name string, next, parent Role) ([]byte, error) {
	var fields, values map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if raw := fields["roles"]; raw != nil {
		if err := json.Unmarshal(raw, &values); err != nil {
			return nil, err
		}
	}
	if values == nil {
		values = make(map[string]json.RawMessage)
	}
	if rolesEqual(next, Role{}) || (values[name] == nil && (name == "maestro" || name == "briefer") && rolesEqual(next, parent)) {
		delete(values, name)
	} else {
		value, err := json.Marshal(savedRole(next, parent))
		if err != nil {
			return nil, err
		}
		values[name] = value
	}
	fields["roles"] = rawConfig(values)
	return rawConfig(fields), nil
}

// writeConfig publishes one validated settings version. It validates exactly the
// version it publishes: the new own bytes merged with the shared file they name,
// read from the target path. Load can not be used here — an unrelated path, a
// temporary file, would read the shared file as a separate source and verify
// that file's values instead of these (§11.6).
func writeConfig(path string, data []byte) (string, error) {
	data, _, err := knownJSON(data, reflect.TypeOf(Config{}), "")
	if err != nil {
		return "", err
	}
	if err := checkPublish(path, data); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "config-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	return rolesRevision(data), nil
}

// checkPublish validates the version that would be readable at path after these
// own bytes replace the file there: the same two sources and the same merge a
// later Load performs.
func checkPublish(path string, data []byte) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	shared, err := sharedBytes(abs, data)
	if err != nil {
		return err
	}
	_, err = ParseWith(path, data, shared)
	return err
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
