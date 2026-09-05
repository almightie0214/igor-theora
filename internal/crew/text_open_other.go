//go:build !unix

package crew

// Preserve os.Root.Open's read-only flags on Windows and non-Unix targets.
const textOpenFlags = 0
