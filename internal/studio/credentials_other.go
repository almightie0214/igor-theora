//go:build !windows

package studio

// A server/OS secret backend must be implemented before enabling credentials.
// Never fall back to plaintext files or process environment variables.
func protectCredential([]byte) ([]byte, error)   { return nil, ErrUnavailable }
func unprotectCredential([]byte) ([]byte, error) { return nil, ErrUnavailable }
