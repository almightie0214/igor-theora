package main

import (
	"testing"
)

func projectHome(t *testing.T) string {
	testHome(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}
