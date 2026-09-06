package studio

// codexHistoryMappings validates consumed history mappings before wire encoding.
// Unlike result-side ValidateNativeCallMappings, history spans source invocations.
// Common history validation already guarantees unique Studio calls and paired results.
func codexHistoryMappings(r InvocationRequest, mappings []NativeCallMapping) (map[string]NativeCallMapping, error) {
	expected := map[string]string{}
	for _, c := range r.Content {
		if c.Call != nil {
			expected[c.Call.ID] = c.Call.Invocation
		}
	}
	found := map[string]NativeCallMapping{}
	calls, items := map[[2]string]bool{}, map[[2]string]bool{}
	for _, m := range mappings {
		inv, consumed := expected[m.StudioCall]
		if !consumed || m.Invocation != inv {
			continue
		}
		if m.Provider != r.Scope.Provider || m.NativeCall == "" || m.NativeItem == "" {
			return nil, ErrConflict
		}
		call, item := [2]string{inv, m.NativeCall}, [2]string{inv, m.NativeItem}
		if _, duplicate := found[m.StudioCall]; duplicate || calls[call] || items[item] {
			return nil, ErrConflict
		}
		found[m.StudioCall] = m
		calls[call], items[item] = true, true
	}
	if len(found) != len(expected) {
		return nil, ErrConflict
	}
	return found, nil
}
