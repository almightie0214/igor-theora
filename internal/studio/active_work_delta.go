package studio

import "slices"

func advanceActiveWork(current *ActiveWork, update ActiveWorkUpdate, identity [32]byte) (ActiveWork, error) {
	if err := validateActiveWorkUpdate(update); err != nil {
		return ActiveWork{}, err
	}
	if activeWorkRevision(current) != update.ExpectedRevision {
		return ActiveWork{}, ErrConflict
	}
	revision := nextActiveWorkRevision(update.ExpectedRevision, identity)
	state := cloneActiveWorkState(activeWorkState(current))
	var err error
	state.Decisions, err = applyDecisionChanges(state.Decisions, update.Decisions)
	if err == nil {
		state.Questions, err = applyQuestionChanges(state.Questions, update.Questions)
	}
	entries := []*[]ActiveWorkEntry{&state.ObservedState, &state.Verification, &state.Unverified, &state.RemainingWork, &state.PendingInput}
	changes := [][]ActiveWorkChange{update.ObservedState, update.Verification, update.Unverified, update.RemainingWork, update.PendingInput}
	for i := range entries {
		if err == nil {
			*entries[i], err = applyEntryChanges(*entries[i], changes[i])
		}
	}
	if err == nil {
		state.Pins, err = applyPinChanges(state.Pins, update.Pins, revision)
	}
	if err == nil {
		state.RequiredSources, err = applySourceChanges(state.RequiredSources, update.RequiredSources)
	}
	if err != nil {
		return ActiveWork{}, err
	}
	sortActiveWorkState(&state)
	if err = validateActiveWorkState(state); err != nil {
		return ActiveWork{}, err
	}
	digest, err := activeWorkDigest(state)
	return ActiveWork{Revision: revision, State: state, Digest: digest}, err
}

func applyDecisionChanges(entries []ActiveWorkDecision, changes []ActiveWorkChange) ([]ActiveWorkDecision, error) {
	for _, change := range changes {
		index := slices.IndexFunc(entries, func(entry ActiveWorkDecision) bool { return entry.ID == change.ID })
		switch change.Operation {
		case "add":
			if index >= 0 {
				return nil, ErrConflict
			}
			entries = append(entries, ActiveWorkDecision{ID: change.ID, Value: change.Value})
		case "replace":
			if index < 0 {
				return nil, ErrConflict
			}
			entries[index].Value, entries[index].Revoked = change.Value, false
		case "revoke":
			if index < 0 || entries[index].Revoked {
				return nil, ErrConflict
			}
			entries[index].Revoked = true
		}
	}
	return entries, nil
}

func applyQuestionChanges(entries []ActiveWorkQuestion, changes []ActiveWorkChange) ([]ActiveWorkQuestion, error) {
	for _, change := range changes {
		index := slices.IndexFunc(entries, func(entry ActiveWorkQuestion) bool { return entry.ID == change.ID })
		switch change.Operation {
		case "add":
			if index >= 0 {
				return nil, ErrConflict
			}
			entries = append(entries, ActiveWorkQuestion{ID: change.ID, Value: change.Value})
		case "resolve":
			if index < 0 || entries[index].Resolved {
				return nil, ErrConflict
			}
			entries[index].Resolved = true
		case "reopen":
			if index < 0 || !entries[index].Resolved {
				return nil, ErrConflict
			}
			entries[index].Resolved = false
		}
	}
	return entries, nil
}

func applyEntryChanges(entries []ActiveWorkEntry, changes []ActiveWorkChange) ([]ActiveWorkEntry, error) {
	for _, change := range changes {
		index := slices.IndexFunc(entries, func(entry ActiveWorkEntry) bool { return entry.ID == change.ID })
		switch change.Operation {
		case "add":
			if index >= 0 {
				return nil, ErrConflict
			}
			entries = append(entries, ActiveWorkEntry{ID: change.ID, Value: change.Value})
		case "replace":
			if index < 0 {
				return nil, ErrConflict
			}
			entries[index].Value = change.Value
		case "revoke":
			if index < 0 {
				return nil, ErrConflict
			}
			entries = slices.Delete(entries, index, index+1)
		}
	}
	return entries, nil
}

func applyPinChanges(entries []ActiveWorkPin, changes []ActiveWorkChange, revision string) ([]ActiveWorkPin, error) {
	for _, change := range changes {
		index := slices.IndexFunc(entries, func(entry ActiveWorkPin) bool { return entry.ID == change.ID })
		switch change.Operation {
		case "add":
			if index >= 0 {
				return nil, ErrConflict
			}
			entries = append(entries, ActiveWorkPin{ID: change.ID, Value: change.Value, Revision: revision})
		case "replace":
			if index < 0 {
				return nil, ErrConflict
			}
			entries[index].Value, entries[index].Revision = change.Value, revision
		case "revoke":
			if index < 0 {
				return nil, ErrConflict
			}
			entries = slices.Delete(entries, index, index+1)
		}
	}
	return entries, nil
}

func applySourceChanges(entries []ActiveWorkSourceEntry, changes []ActiveWorkSourceChange) ([]ActiveWorkSourceEntry, error) {
	for _, change := range changes {
		index := slices.IndexFunc(entries, func(entry ActiveWorkSourceEntry) bool { return entry.ID == change.ID })
		switch change.Operation {
		case "add":
			if index >= 0 {
				return nil, ErrConflict
			}
			entries = append(entries, ActiveWorkSourceEntry{ID: change.ID, Value: *change.Value})
		case "replace":
			if index < 0 {
				return nil, ErrConflict
			}
			entries[index].Value = *change.Value
		case "revoke":
			if index < 0 {
				return nil, ErrConflict
			}
			entries = slices.Delete(entries, index, index+1)
		}
	}
	return entries, nil
}
