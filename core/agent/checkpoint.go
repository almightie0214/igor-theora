package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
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
	merged.Commands = appendCheckpointEntries(prev.Commands, delta.Commands,
		func(count int) checkpointCommand { return checkpointCommand{Count: count} })
	merged.Rounds = appendCheckpointEntries(prev.Rounds, delta.Rounds,
		func(count int) checkpointRound { return checkpointRound{Count: count} })
	merged.RetiredOutputs = appendCheckpointEntries(prev.RetiredOutputs, delta.RetiredOutputs,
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

func appendCheckpointEntries[T interface{ omittedCount() int }](prev, delta []T, summary func(int) T) []T {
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
	if count == 0 {
		return entries
	}
	return append([]T{summary(count)}, entries...)
}

// Keep each history's newest suffix. With no shared chronology between the
// three lists, fold the largest oldest detail first and measure the actual
// encoded message, including count-only entries and the checkpoint heading.
func trimCheckpoint(value *checkpoint, window int) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	chars := utf8.RuneCount(data) + len("# Checkpoint\n")
	cap := float64(window) * checkpointWater * compactionCharsPerToken
	for float64(chars) > cap {
		commandSize := oldestCheckpointSize(value.Commands)
		roundSize := oldestCheckpointSize(value.Rounds)
		outputSize := oldestCheckpointSize(value.RetiredOutputs)
		if max(commandSize, roundSize, outputSize) == 0 {
			return nil, errors.New("checkpoint exceeds character cap")
		}
		var removed int
		switch {
		case commandSize >= roundSize && commandSize >= outputSize:
			value.Commands, removed = foldCheckpointEntry(value.Commands, func(count int) checkpointCommand { return checkpointCommand{Count: count} })
		case roundSize >= outputSize:
			value.Rounds, removed = foldCheckpointEntry(value.Rounds, func(count int) checkpointRound { return checkpointRound{Count: count} })
		default:
			value.RetiredOutputs, removed = foldCheckpointEntry(value.RetiredOutputs, func(count int) checkpointOutput { return checkpointOutput{Count: count} })
		}
		chars -= removed
	}
	data, err = json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if float64(utf8.RuneCount(data)+len("# Checkpoint\n")) > cap {
		return nil, errors.New("checkpoint exceeds character cap after encoding")
	}
	return data, nil
}

func oldestCheckpointSize[T interface{ omittedCount() int }](entries []T) int {
	for _, entry := range entries {
		if entry.omittedCount() == 0 {
			data, _ := json.Marshal(entry)
			return utf8.RuneCount(data)
		}
	}
	return 0
}

func foldCheckpointEntry[T interface{ omittedCount() int }](entries []T, summary func(int) T) ([]T, int) {
	count, index, oldSize := 0, 0, 0
	if entries[0].omittedCount() > 0 {
		count, index = entries[0].omittedCount(), 1
		data, _ := json.Marshal(entries[0])
		oldSize = utf8.RuneCount(data) + 1 // comma between count and detail
	}
	data, _ := json.Marshal(entries[index])
	oldSize += utf8.RuneCount(data)
	entry := summary(count + 1)
	data, _ = json.Marshal(entry)
	// Reuse the owned merged slice without retaining the omitted detail.
	entries = entries[index:]
	entries[0] = entry
	return entries, oldSize - utf8.RuneCount(data)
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
