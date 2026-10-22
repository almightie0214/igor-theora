//go:build !windows

package gate

// Low execution is unavailable, so this is never labeled.
func IsLowLabeled(dir string) (bool, error) { return false, nil }

// Labeling is unnecessary: low execution is rejected outside Windows.
func LabelLow(dir string) error { return nil }

func UnlabelLow(dir string) error { return nil }
