package studio

// Portable history pairs results with preceding Studio calls, not native IDs.
// Unresolved calls remain representable; context/Tool admission owns their fence.
func validateInvocationHistory(content []InvocationContent) error {
	ids, calls, results := map[string]bool{}, map[string]string{}, map[string]bool{}
	for _, c := range content {
		if ids[c.ID] {
			return ErrConflict
		}
		ids[c.ID] = true
		if err := validateInvocationContent(c); err != nil {
			return err
		}
		if c.Call != nil {
			if _, exists := calls[c.Call.ID]; exists {
				return ErrConflict
			}
			calls[c.Call.ID] = c.Call.Invocation
		}
		if c.Result != nil {
			if calls[c.Result.Call] != c.Result.Invocation || results[c.Result.Call] {
				return ErrConflict
			}
			results[c.Result.Call] = true
		}
	}
	return nil
}
