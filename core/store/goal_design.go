package store

import (
	"crypto/sha256"
	"fmt"
)

// The exact card bytes, not Git's normalized file contents.
func DesignHash(design string) string {
	if design == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(design)))
}
