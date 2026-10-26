package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
)

var ErrConfigChanged = errors.New("configuration changed; reload before saving")

var rolesMu sync.Mutex

func (roles Roles) MarshalJSON() ([]byte, error) {
	values := map[string]Role{"implementer": roles.Implementer, "reviewer": roles.Reviewer, "maestro": roles.Maestro, "briefer": roles.Briefer}
	if !rolesEqual(roles.Curator, Role{}) {
		values["curator"] = roles.Curator
	}
	if !rolesEqual(roles.Retro, Role{}) {
		values["retro"] = roles.Retro
	}
	if !rolesEqual(roles.Checker, Role{}) {
		values["checker"] = roles.Checker
	}
	if !rolesEqual(roles.Librarian, Role{}) {
		values["librarian"] = roles.Librarian
	}
	return json.Marshal(values)
}

func rolesRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func SaveRole(path, name string, before, entries []Role) (string, error) {
	rolesMu.Lock()
	defer rolesMu.Unlock()
	data, err := readConfigBytes(path)
	if err != nil {
		return "", err
	}
	cfg, err := Parse(path, data)
	if err != nil {
		return "", err
	}
	current := map[string]Role{"implementer": cfg.Roles.Implementer, "reviewer": cfg.Roles.Reviewer, "maestro": cfg.Roles.Maestro, "briefer": cfg.Roles.Briefer, "curator": cfg.Roles.Curator, "retro": cfg.Roles.Retro, "checker": cfg.Roles.Checker, "librarian": cfg.Roles.Librarian}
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
	} else if name != "curator" && name != "retro" && name != "checker" && name != "librarian" {
		return "", errors.New("role list must not be empty")
	}
	parent := current[map[string]string{"maestro": "implementer", "briefer": "maestro", "curator": "maestro", "retro": "maestro", "checker": "maestro", "librarian": "maestro"}[name]]
	updated, err := encodeRoleChange(data, name, next, parent)
	if err != nil {
		return "", err
	}
	return writeConfig(path, updated)
}

func encodeRoleChange(data []byte, name string, next, parent Role) ([]byte, error) {
	fields, err := configFields(data)
	if err != nil {
		return nil, err
	}
	var values map[string]json.RawMessage
	if raw := fields["roles"]; raw != nil {
		if err := json.Unmarshal(raw, &values); err != nil {
			return nil, err
		}
	}
	changes := map[string]json.RawMessage{name: nil}
	if !rolesEqual(next, Role{}) && !(values[name] == nil && (name == "maestro" || name == "briefer") && rolesEqual(next, parent)) {
		changes[name], err = json.Marshal(savedRole(next, parent))
		if err != nil {
			return nil, err
		}
	}
	fields["roles"], err = replaceConfigMembers(fields["roles"], changes)
	if err != nil {
		return nil, err
	}
	return rawConfig(fields), nil
}

// A map alone would silently discard duplicate values accepted by the loader.
func configFields(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil {
		return nil, err
	} else if token != json.Delim('{') {
		return nil, fmt.Errorf("config must be an object")
	}
	fields := make(map[string]json.RawMessage)
	typ := reflect.TypeOf(Config{})
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key := token.(string)
		for prior := range fields {
			if strings.EqualFold(prior, key) {
				return nil, fmt.Errorf("duplicate config key %q", key)
			}
		}
		for i := 0; i < typ.NumField(); i++ {
			name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
			if name != "-" && strings.EqualFold(name, key) && name != key {
				return nil, fmt.Errorf("config key %q must be spelled %q", key, name)
			}
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("config must contain exactly one JSON object")
	}
	return fields, nil
}

// Validate the exact candidate bytes before publication.
func writeConfig(path string, data []byte) (string, error) {
	data, _, err := knownJSON(data, reflect.TypeOf(Config{}), "")
	if err != nil {
		return "", err
	}
	if _, err := Parse(path, data); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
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

func replaceConfigMembers(data []byte, changes map[string]json.RawMessage) ([]byte, error) {
	if data == nil {
		data = []byte("{}")
	}
	members, err := settingsMembers(data, func(key string) bool {
		for name := range changes {
			if strings.EqualFold(name, key) {
				return false
			}
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(changes))
	for key, value := range changes {
		if value != nil {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		members = append(members, append(append(name, ':'), changes[key]...))
	}
	return append(append([]byte{'{'}, bytes.Join(members, []byte(","))...), '}'), nil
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
