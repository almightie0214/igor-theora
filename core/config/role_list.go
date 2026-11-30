package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

type roleValue Role

func (r Role) Entries() []Role {
	first := r
	first.Fallback = nil
	return append([]Role{first}, r.Fallback...)
}

func (r Role) MarshalJSON() ([]byte, error) {
	if len(r.Fallback) == 0 {
		return json.Marshal(roleValue(r))
	}
	return json.Marshal(r.Entries())
}

// A standalone role value (a request body) rejects unknown members; settings files decode roles through fileRole.
func (r *Role) UnmarshalJSON(data []byte) error {
	return r.decode(data, strictRoleJSON)
}

// fileRole is a role read from a settings file, where unknown members are ignored.
type fileRole Role

func (r *fileRole) UnmarshalJSON(data []byte) error {
	return (*Role)(r).decode(data, json.Unmarshal)
}

// Roles in a settings file decode each named role as a fileRole, matching names like encoding/json does.
func (roles *Roles) UnmarshalJSON(data []byte) error {
	members, ok := decodeObjectMembers(data)
	if !ok {
		return fmt.Errorf("roles must be a JSON object")
	}
	value := reflect.ValueOf(roles).Elem()
	for _, member := range members {
		field, found := structFieldByJSONName(value.Type(), member.key)
		if !found {
			continue
		}
		role := value.FieldByIndex(field.Index).Addr().Interface().(*Role)
		if err := json.Unmarshal(member.value, (*fileRole)(role)); err != nil {
			return err
		}
	}
	return nil
}

func (r *Role) decode(data []byte, unmarshal func([]byte, any) error) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		var entries []roleValue
		if err := unmarshal(data, &entries); err != nil {
			return err
		}
		if len(entries) == 0 {
			return fmt.Errorf("role list must not be empty")
		}
		seen := make(map[string]bool)
		for _, entry := range entries {
			if err := requiredRoleFields(entry); err != nil {
				return err
			}
			key := entry.Provider + "/" + entry.Model
			if seen[key] {
				return fmt.Errorf("duplicate role target %s", key)
			}
			seen[key] = true
		}
		*r = Role(entries[0])
		for _, entry := range entries[1:] {
			r.Fallback = append(r.Fallback, Role(entry))
		}
		return nil
	}
	value := roleValue{ServiceTier: r.ServiceTier}
	if err := unmarshal(data, &value); err != nil {
		return err
	}
	if err := requiredRoleFields(value); err != nil {
		return err
	}
	*r = Role(value)
	return nil
}

func strictRoleJSON(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func requiredRoleFields(role roleValue) error {
	for _, field := range []struct{ name, value string }{
		{"provider", role.Provider}, {"model", role.Model}, {"effort", role.Effort},
	} {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("role entries require %s", field.name)
		}
	}
	return nil
}

// Saving treats the two off spellings alike to avoid false edit conflicts.
func rolesEqual(a, b Role) bool {
	return reflect.DeepEqual(roleEntriesOff(a), roleEntriesOff(b))
}

func roleEntriesOff(role Role) []Role {
	entries := role.Entries()
	for i := range entries {
		if entries[i].ServiceTier == "default" {
			entries[i].ServiceTier = ""
		}
	}
	return entries
}
