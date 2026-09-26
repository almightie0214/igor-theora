package studio

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

const initialActiveWorkRevision = "0000000000000000000000000000000000000000000000000000000000000000"

type ActiveWorkEntry struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

type ActiveWorkDecision struct {
	ID      string `json:"id"`
	Value   string `json:"value"`
	Revoked bool   `json:"revoked,omitzero"`
}

type ActiveWorkChange struct {
	Operation string `json:"operation"`
	ID        string `json:"id"`
	Value     string `json:"value"`
}

type ActiveWorkSourceChange struct {
	Operation string            `json:"operation"`
	ID        string            `json:"id"`
	Value     *ActiveWorkSource `json:"value,omitempty"`
}

type ActiveWorkQuestion struct {
	ID       string `json:"id"`
	Value    string `json:"value"`
	Resolved bool   `json:"resolved,omitzero"`
}

type ActiveWorkPin struct {
	ID       string `json:"id"`
	Value    string `json:"value"`
	Revision string `json:"revision"`
}

type ActiveWorkSourceEntry struct {
	ID    string           `json:"id"`
	Value ActiveWorkSource `json:"value"`
}

type ActiveWorkState struct {
	Decisions       []ActiveWorkDecision    `json:"decisions"`
	Questions       []ActiveWorkQuestion    `json:"questions"`
	ObservedState   []ActiveWorkEntry       `json:"observed_state"`
	Verification    []ActiveWorkEntry       `json:"verification"`
	Unverified      []ActiveWorkEntry       `json:"unverified"`
	RemainingWork   []ActiveWorkEntry       `json:"remaining_work"`
	PendingInput    []ActiveWorkEntry       `json:"pending_input"`
	Pins            []ActiveWorkPin         `json:"pins"`
	RequiredSources []ActiveWorkSourceEntry `json:"required_sources"`
}

type ActiveWorkUpdate struct {
	ExpectedRevision string                   `json:"expected_state_revision"`
	Decisions        []ActiveWorkChange       `json:"decisions"`
	Questions        []ActiveWorkChange       `json:"questions"`
	ObservedState    []ActiveWorkChange       `json:"observed_state"`
	Verification     []ActiveWorkChange       `json:"verification"`
	Unverified       []ActiveWorkChange       `json:"unverified"`
	RemainingWork    []ActiveWorkChange       `json:"remaining_work"`
	PendingInput     []ActiveWorkChange       `json:"pending_input"`
	Pins             []ActiveWorkChange       `json:"pins"`
	RequiredSources  []ActiveWorkSourceChange `json:"required_sources"`
}

type ActiveWork struct {
	Revision string          `json:"revision"`
	State    ActiveWorkState `json:"state"`
	Digest   [32]byte        `json:"digest"`
}

type activeWorkResult struct {
	ContextView   string   `json:"context_view"`
	StateRevision string   `json:"state_revision"`
	StateDigest   [32]byte `json:"state_digest"`
}

func validateActiveWorkUpdate(update ActiveWorkUpdate) error {
	if !validActiveWorkRevision(update.ExpectedRevision) || activeWorkUpdateHasNilSlice(update) {
		return ErrConflict
	}
	groups := []struct {
		changes []ActiveWorkChange
		ops     []string
	}{
		{update.Decisions, []string{"add", "replace", "revoke"}},
		{update.Questions, []string{"add", "resolve", "reopen"}},
		{update.ObservedState, []string{"add", "replace", "revoke"}},
		{update.Verification, []string{"add", "replace", "revoke"}},
		{update.Unverified, []string{"add", "replace", "revoke"}},
		{update.RemainingWork, []string{"add", "replace", "revoke"}},
		{update.PendingInput, []string{"add", "replace", "revoke"}},
		{update.Pins, []string{"add", "replace", "revoke"}},
	}
	count := len(update.RequiredSources)
	for _, group := range groups {
		count += len(group.changes)
		if err := validateActiveWorkChanges(group.changes, group.ops); err != nil {
			return err
		}
	}
	if count == 0 || len(update.RequiredSources) > maxActiveWorkItems || validateActiveWorkSourceChanges(update.RequiredSources) != nil {
		return ErrConflict
	}
	raw, err := json.Marshal(update)
	if err != nil || len(raw) > MaxEntryBytes {
		return ErrContextCapacity
	}
	return nil
}

func activeWorkUpdateHasNilSlice(update ActiveWorkUpdate) bool {
	return update.Decisions == nil || update.Questions == nil || update.ObservedState == nil ||
		update.Verification == nil || update.Unverified == nil || update.RemainingWork == nil ||
		update.PendingInput == nil || update.Pins == nil || update.RequiredSources == nil
}

func validateActiveWorkChanges(changes []ActiveWorkChange, operations []string) error {
	if len(changes) > maxActiveWorkItems {
		return ErrConflict
	}
	seen := make(map[string]bool, len(changes))
	for _, change := range changes {
		if !validKey(change.ID) || seen[change.ID] || !slices.Contains(operations, change.Operation) {
			return ErrConflict
		}
		seen[change.ID] = true
		requiresValue := change.Operation == "add" || change.Operation == "replace"
		if requiresValue != (change.Value != "") || change.Value != "" && !validActiveWorkText(change.Value) {
			return ErrConflict
		}
	}
	return nil
}

func validateActiveWorkSourceChanges(changes []ActiveWorkSourceChange) error {
	seen := make(map[string]bool, len(changes))
	for _, change := range changes {
		if !validKey(change.ID) || seen[change.ID] || !slices.Contains([]string{"add", "replace", "revoke"}, change.Operation) {
			return ErrConflict
		}
		seen[change.ID] = true
		requiresValue := change.Operation != "revoke"
		if requiresValue != (change.Value != nil) || change.Value != nil && !validActiveWorkSourceInput(*change.Value) {
			return ErrConflict
		}
	}
	return nil
}

func validActiveWorkText(value string) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= maxActiveWorkText && strings.TrimSpace(value) == value
}

func validActiveWorkRevision(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && hex.EncodeToString(decoded) == value
}

func validateActiveWorkState(state ActiveWorkState) error {
	if !completeActiveWorkState(state) {
		return ErrConflict
	}
	if max(len(state.Decisions), len(state.Questions), len(state.Pins), len(state.RequiredSources)) > maxActiveWorkItems {
		return ErrContextCapacity
	}
	if !validActiveWorkValues(state.Decisions, func(entry ActiveWorkDecision) (string, string) { return entry.ID, entry.Value }) {
		return ErrConflict
	}
	if !validActiveWorkValues(state.Questions, func(entry ActiveWorkQuestion) (string, string) { return entry.ID, entry.Value }) {
		return ErrConflict
	}
	if !validActiveWorkPins(state.Pins) || !uniqueActiveWorkIDs(state.RequiredSources, func(entry ActiveWorkSourceEntry) string { return entry.ID }) {
		return ErrConflict
	}
	if err := validateActiveWorkEntryGroups(state); err != nil {
		return err
	}
	if err := validateActiveWorkSourceInputs(activeWorkSourceValues(state)); err != nil {
		return err
	}
	raw, err := json.Marshal(state)
	if err != nil || len(raw) > MaxEntryBytes {
		return ErrContextCapacity
	}
	return nil
}

func completeActiveWorkState(state ActiveWorkState) bool {
	return state.Decisions != nil && state.Questions != nil && state.ObservedState != nil && state.Verification != nil &&
		state.Unverified != nil && state.RemainingWork != nil && state.PendingInput != nil && state.Pins != nil && state.RequiredSources != nil
}

func validateActiveWorkEntryGroups(state ActiveWorkState) error {
	groups := [][]ActiveWorkEntry{state.ObservedState, state.Verification, state.Unverified, state.RemainingWork, state.PendingInput}
	for _, entries := range groups {
		if len(entries) > maxActiveWorkItems {
			return ErrContextCapacity
		}
		if !validActiveWorkValues(entries, func(entry ActiveWorkEntry) (string, string) { return entry.ID, entry.Value }) {
			return ErrConflict
		}
	}
	return nil
}

func validActiveWorkValues[T any](entries []T, fields func(T) (string, string)) bool {
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		id, value := fields(entry)
		if !validKey(id) || seen[id] || value == "" || !validActiveWorkText(value) {
			return false
		}
		seen[id] = true
	}
	return true
}

func validActiveWorkPins(entries []ActiveWorkPin) bool {
	if !validActiveWorkValues(entries, func(entry ActiveWorkPin) (string, string) { return entry.ID, entry.Value }) {
		return false
	}
	return !slices.ContainsFunc(entries, func(entry ActiveWorkPin) bool {
		return !validActiveWorkRevision(entry.Revision) || entry.Revision == initialActiveWorkRevision
	})
}

func uniqueActiveWorkIDs[T any](entries []T, id func(T) string) bool {
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		key := id(entry)
		if !validKey(key) || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func activeWorkRevision(current *ActiveWork) string {
	if current == nil {
		return initialActiveWorkRevision
	}
	return current.Revision
}

func activeWorkState(current *ActiveWork) ActiveWorkState {
	if current == nil {
		return emptyActiveWorkState()
	}
	return current.State
}

func emptyActiveWorkState() ActiveWorkState {
	return ActiveWorkState{
		Decisions: []ActiveWorkDecision{}, Questions: []ActiveWorkQuestion{}, ObservedState: []ActiveWorkEntry{},
		Verification: []ActiveWorkEntry{}, Unverified: []ActiveWorkEntry{}, RemainingWork: []ActiveWorkEntry{},
		PendingInput: []ActiveWorkEntry{}, Pins: []ActiveWorkPin{}, RequiredSources: []ActiveWorkSourceEntry{},
	}
}

func newInitialActiveWork() ActiveWork {
	state := emptyActiveWorkState()
	digest, _ := activeWorkDigest(state)
	return ActiveWork{Revision: initialActiveWorkRevision, State: state, Digest: digest}
}

func nextActiveWorkRevision(previous string, identity [32]byte) string {
	digest := sha256.Sum256(append([]byte(previous), identity[:]...))
	return hex.EncodeToString(digest[:])
}

func activeWorkDigest(state ActiveWorkState) ([32]byte, error) {
	raw, err := json.Marshal(state)
	return sha256.Sum256(raw), err
}

func cloneActiveWorkState(state ActiveWorkState) ActiveWorkState {
	state.Decisions = slices.Clone(state.Decisions)
	state.Questions = slices.Clone(state.Questions)
	state.ObservedState = slices.Clone(state.ObservedState)
	state.Verification = slices.Clone(state.Verification)
	state.Unverified = slices.Clone(state.Unverified)
	state.RemainingWork = slices.Clone(state.RemainingWork)
	state.PendingInput = slices.Clone(state.PendingInput)
	state.Pins = slices.Clone(state.Pins)
	state.RequiredSources = slices.Clone(state.RequiredSources)
	return state
}

func sortActiveWorkState(state *ActiveWorkState) {
	slices.SortFunc(state.Decisions, func(a, b ActiveWorkDecision) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(state.Questions, func(a, b ActiveWorkQuestion) int { return cmp.Compare(a.ID, b.ID) })
	for _, entries := range []*[]ActiveWorkEntry{&state.ObservedState, &state.Verification, &state.Unverified, &state.RemainingWork, &state.PendingInput} {
		slices.SortFunc(*entries, func(a, b ActiveWorkEntry) int { return cmp.Compare(a.ID, b.ID) })
	}
	slices.SortFunc(state.Pins, func(a, b ActiveWorkPin) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(state.RequiredSources, func(a, b ActiveWorkSourceEntry) int { return cmp.Compare(a.ID, b.ID) })
}

func activeWorkSourceValues(state ActiveWorkState) []ActiveWorkSource {
	out := make([]ActiveWorkSource, len(state.RequiredSources))
	for i, source := range state.RequiredSources {
		out[i] = source.Value
	}
	return out
}

func activeWorkEntry(entries []ActiveWorkEntry, id string) *ActiveWorkEntry {
	index := slices.IndexFunc(entries, func(entry ActiveWorkEntry) bool { return entry.ID == id })
	if index < 0 {
		return nil
	}
	return &entries[index]
}
