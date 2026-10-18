//go:build !windows

package gate

// IsLowLabeled reports false where Low execution is unavailable.
func IsLowLabeled(dir string) (bool, error) { return false, nil }

// LabelLow is a no-op outside Windows, where Low execution is rejected.
func LabelLow(dir string) error { return nil }

// UnlabelLow is a no-op outside Windows.
func UnlabelLow(dir string) error { return nil }
