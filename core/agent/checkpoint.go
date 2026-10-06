package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// History limits are fixed detail counts, not configuration keys. A count-only
// oldest entry occupies one slot when older details have been folded away.
const (
	checkpointCommandLimit = 100
	checkpointRoundLimit   = 100
	checkpointOutputLimit  = 100
)

type checkpoint struct {
	ChangedFiles   []string            `json:"changed_files"`
	Commands       []checkpointCommand `json:"commands"`
	Rounds         []checkpointRound   `json:"rounds"`
	RetiredOutputs []checkpointOutput  `json:"retired_outputs"`
	Generation     int                 `json:"generation"`
	checkpointDelta
}

type checkpointDelta struct {
	Decisions     []string `json:"decisions"`
	OpenFindings  []string `json:"open_findings"`
	Blockers      []string `json:"blockers"`
	RemainingWork []string `json:"remaining_work"`
	Notes         []string `json:"notes"`
}

type checkpointCommand struct {
	CallID string   `json:"call_id"`
	Argv   []string `json:"argv"`
	Exit   int      `json:"exit"`
	Count  int      `json:"count,omitempty"`
}

type checkpointRound struct {
	Round    int    `json:"round"`
	Kind     string `json:"kind"`
	Passed   *bool  `json:"passed,omitempty"`
	Findings *int   `json:"findings,omitempty"`
	Count    int    `json:"count,omitempty"`
}

type checkpointOutput struct {
	CallID string `json:"call_id"`
	Tool   string `json:"tool"`
	Args   string `json:"args"`
	Bytes  int    `json:"bytes"`
	Count  int    `json:"count,omitempty"`
}

func (entry checkpointCommand) omittedCount() int { return entry.Count }
func (entry checkpointRound) omittedCount() int   { return entry.Count }
func (entry checkpointOutput) omittedCount() int  { return entry.Count }

func (entry checkpointCommand) MarshalJSON() ([]byte, error) {
	if entry.Count > 0 {
		return json.Marshal(struct {
			Count int `json:"count"`
		}{entry.Count})
	}
	type command checkpointCommand
	return json.Marshal(command(entry))
}

func (entry checkpointRound) MarshalJSON() ([]byte, error) {
	if entry.Count > 0 {
		return json.Marshal(struct {
			Count int `json:"count"`
		}{entry.Count})
	}
	type round checkpointRound
	return json.Marshal(round(entry))
}

func (entry checkpointOutput) MarshalJSON() ([]byte, error) {
	if entry.Count > 0 {
		return json.Marshal(struct {
			Count int `json:"count"`
		}{entry.Count})
	}
	type output checkpointOutput
	return json.Marshal(output(entry))
}

// The model can supply only these five fields. A nil slice means unchanged;
// an allocated empty slice means clear. Duplicate keys, trailing data, non-
// object responses and non-string array elements fail closed as well.
func parseCheckpointDelta(data []byte) (checkpoint, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return checkpoint{}, errors.New("checkpoint delta must be a JSON object")
	}
	var delta checkpointDelta
	seen := make(map[string]bool)
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return checkpoint{}, fmt.Errorf("checkpoint delta key: %w", err)
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return checkpoint{}, errors.New("checkpoint delta has a duplicate or invalid key")
		}
		seen[key] = true
		target := checkpointDeltaField(&delta, key)
		if target == nil {
			return checkpoint{}, fmt.Errorf("unknown or mechanical checkpoint delta field %q", key)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return checkpoint{}, fmt.Errorf("checkpoint delta %s: %w", key, err)
		}
		if err := parseCheckpointStrings(value, target); err != nil {
			return checkpoint{}, fmt.Errorf("checkpoint delta %s: %w", key, err)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return checkpoint{}, fmt.Errorf("checkpoint delta closing brace: %w", err)
	}
	if err := checkpointJSONEnd(decoder); err != nil {
		return checkpoint{}, err
	}
	return checkpoint{checkpointDelta: delta}, nil
}

func checkpointDeltaField(delta *checkpointDelta, key string) *[]string {
	switch key {
	case "decisions":
		return &delta.Decisions
	case "open_findings":
		return &delta.OpenFindings
	case "blockers":
		return &delta.Blockers
	case "remaining_work":
		return &delta.RemainingWork
	case "notes":
		return &delta.Notes
	default:
		return nil
	}
}

func parseCheckpointStrings(data []byte, target *[]string) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil
	}
	var elements []json.RawMessage
	if err := json.Unmarshal(data, &elements); err != nil {
		return err
	}
	values := make([]string, len(elements))
	for index, element := range elements {
		if len(element) == 0 || element[0] != '"' {
			return errors.New("expected an array of strings or null")
		}
		if err := json.Unmarshal(element, &values[index]); err != nil {
			return err
		}
	}
	*target = values
	return nil
}

func parseCheckpoint(text string) (checkpoint, error) {
	_, body, _ := strings.Cut(text, "\n")
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, "{") {
		return checkpoint{}, errors.New("checkpoint message must contain a JSON object")
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.DisallowUnknownFields()
	var previous checkpoint
	if err := decoder.Decode(&previous); err != nil {
		return checkpoint{}, fmt.Errorf("parse prior checkpoint: %w", err)
	}
	if err := checkpointJSONEnd(decoder); err != nil {
		return checkpoint{}, err
	}
	return previous, nil
}

func checkpointJSONEnd(decoder *json.Decoder) error {
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("checkpoint JSON has trailing data")
	}
	return nil
}

// delta's mechanical fields are assembled by the agent, never accepted from
// parseCheckpointDelta. ChangedFiles is a fresh snapshot, not an append log.
func mergeCheckpoint(prev, delta checkpoint) checkpoint {
	merged := checkpoint{
		ChangedFiles: cloneCheckpointStrings(delta.ChangedFiles),
		Generation:   prev.Generation + 1,
		checkpointDelta: checkpointDelta{
			Decisions:     checkpointUnion(prev.Decisions, delta.Decisions),
			Notes:         checkpointUnion(prev.Notes, delta.Notes),
			OpenFindings:  checkpointReplacement(prev.OpenFindings, delta.OpenFindings),
			Blockers:      checkpointReplacement(prev.Blockers, delta.Blockers),
			RemainingWork: checkpointReplacement(prev.RemainingWork, delta.RemainingWork),
		},
	}
	merged.Commands = boundCheckpointEntries(prev.Commands, delta.Commands, checkpointCommandLimit,
		func(count int) checkpointCommand { return checkpointCommand{Count: count} })
	merged.Rounds = boundCheckpointEntries(prev.Rounds, delta.Rounds, checkpointRoundLimit,
		func(count int) checkpointRound { return checkpointRound{Count: count} })
	merged.RetiredOutputs = boundCheckpointEntries(prev.RetiredOutputs, delta.RetiredOutputs, checkpointOutputLimit,
		func(count int) checkpointOutput { return checkpointOutput{Count: count} })
	cloneCheckpointDetails(&merged)
	return merged
}

func checkpointUnion(prev, delta []string) []string {
	var result []string
	seen := make(map[string]bool)
	for _, list := range [][]string{prev, delta} {
		for _, value := range list {
			if !seen[value] {
				result = append(result, value)
				seen[value] = true
			}
		}
	}
	return result
}

func checkpointReplacement(prev, delta []string) []string {
	if delta != nil {
		return cloneCheckpointStrings(delta)
	}
	return cloneCheckpointStrings(prev)
}

func cloneCheckpointStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append(make([]string, 0, len(values)), values...)
}

func boundCheckpointEntries[T interface{ omittedCount() int }](prev, delta []T, limit int, summary func(int) T) []T {
	var entries []T
	count := 0
	for _, list := range [][]T{prev, delta} {
		for _, entry := range list {
			if entry.omittedCount() > 0 {
				count += entry.omittedCount()
			} else {
				entries = append(entries, entry)
			}
		}
	}
	if len(entries) <= limit && count == 0 {
		return entries
	}
	start := max(0, len(entries)-(limit-1))
	count += start
	return append([]T{summary(count)}, entries[start:]...)
}

func cloneCheckpointDetails(value *checkpoint) {
	for index := range value.Commands {
		value.Commands[index].Argv = cloneCheckpointStrings(value.Commands[index].Argv)
	}
	for index := range value.Rounds {
		entry := &value.Rounds[index]
		if entry.Passed != nil {
			passed := *entry.Passed
			entry.Passed = &passed
		}
		if entry.Findings != nil {
			findings := *entry.Findings
			entry.Findings = &findings
		}
	}
}
