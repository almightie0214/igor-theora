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

func (r *Role) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		var entries []roleValue
		if err := strictRoleJSON(data, &entries); err != nil {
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
	if err := strictRoleJSON(data, &value); err != nil {
		return err
	}
	if err := requiredRoleFields(value); err != nil {
		return err
	}
	*r = Role(value)
	return nil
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

func strictRoleJSON(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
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
