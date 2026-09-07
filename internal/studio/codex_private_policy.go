package studio

// Opaque private context is not a known token or monetary bound. A finite,
// explicit wall budget bounds dispatch without inventing a step ceiling.
func codexPrivateWallAdmission(b BudgetSnapshot) error {
	if b.WallMilliseconds == nil || b.WallMilliseconds.Value == 0 {
		return ErrUnavailable
	}
	return nil
}
