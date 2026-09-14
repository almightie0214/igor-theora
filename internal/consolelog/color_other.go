//go:build !windows

package consolelog

import "os"

func enableColor(_ *os.File) bool { return true }
