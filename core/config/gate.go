package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

// ParseGate decodes the project's theora.gate.json, not the Theora config.
func ParseGate(data []byte) (Gate, error) {
	if err := rejectNull(data); err != nil {
		return Gate{}, fmt.Errorf("decode gate: %w", err)
	}
	gate := Gate{Timeout: Duration(30 * time.Minute)}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&gate); err != nil {
		return Gate{}, fmt.Errorf("decode gate: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Gate{}, fmt.Errorf("gate must contain exactly one JSON object")
	}
	if len(gate.Commands) == 0 {
		return Gate{}, fmt.Errorf("gate.commands must contain at least one command")
	}
	if err := validateCommands("gate.commands", gate.Commands); err != nil {
		return Gate{}, err
	}
	if gate.Affected != nil {
		if err := validateCommands("gate.affected", [][]string{gate.Affected}); err != nil {
			return Gate{}, err
		}
	}
	for _, argv := range gate.Commands {
		for _, arg := range argv {
			if arg == "{affected}" && len(gate.Affected) == 0 {
				return Gate{}, fmt.Errorf("gate.json: {affected} without affected")
			}
		}
	}
	if gate.Timeout <= 0 {
		return Gate{}, fmt.Errorf("gate.timeout must be positive")
	}
	return gate, nil
}
