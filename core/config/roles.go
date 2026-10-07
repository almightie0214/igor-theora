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
	fields["roles"] = encodeRoles(roles, old["maestro"] != nil, old["briefer"] != nil)
	data = rawConfig(fields)
	file, err := os.CreateTemp(filepath.Dir(path), "roles-*.json")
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

func encodeRoles(roles Roles, hadMaestro, hadBriefer bool) []byte {
	// Both off values are equivalent for omission and role equality. Load keeps
	// explicit values intact; only this writer chooses the minimal file form.
	for _, role := range []*Role{&roles.Implementer, &roles.Reviewer, &roles.Maestro, &roles.Briefer} {
		if role.ServiceTier == "default" {
			role.ServiceTier = ""
		}
	}
	values := map[string]any{"implementer": roles.Implementer, "reviewer": roles.Reviewer}
	if hadMaestro || roles.Maestro != roles.Implementer {
		// Explicit zero values break key-wise inheritance only when necessary.
		data, _ := json.Marshal(roles.Maestro)
		var maestro map[string]json.RawMessage
		_ = json.Unmarshal(data, &maestro)
		if roles.Maestro.ServiceTier == "" && roles.Implementer.ServiceTier != "" {
			maestro["service_tier"] = json.RawMessage(`"default"`)
		}
		if roles.Maestro.ContextTokens == 0 && roles.Implementer.ContextTokens != 0 {
			maestro["context_tokens"] = json.RawMessage(`0`)
		}
		values["maestro"] = maestro
	}
	if hadBriefer || roles.Briefer != roles.Maestro {
		values["briefer"] = inheritedRole(roles.Briefer, roles.Maestro)
	}
	data, _ := json.Marshal(values)
	return data
}

func inheritedRole(role, parent Role) map[string]json.RawMessage {
	data, _ := json.Marshal(role)
	var value map[string]json.RawMessage
	_ = json.Unmarshal(data, &value)
	if role.ServiceTier == "" && parent.ServiceTier != "" {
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
