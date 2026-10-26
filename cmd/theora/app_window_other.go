//go:build !windows

package main

import (
	"fmt"
	"io"
)

func appWindowRun(stderr io.Writer) int {
	fmt.Fprintln(stderr, errBrowserPlatform)
	return 2
}
