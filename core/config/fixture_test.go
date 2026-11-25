package config

import "runtime"

func repoRoot() string {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	return checkoutOf(source)
}
