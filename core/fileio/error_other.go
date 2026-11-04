//go:build !windows

package fileio

func transientError(error) bool { return false }
