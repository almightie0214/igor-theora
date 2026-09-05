//go:build unix

package crew

import "golang.org/x/sys/unix"

// Regular files ignore O_NONBLOCK; FIFOs open without waiting for a peer.
// Passing the flag through os.Root preserves its path confinement.
const textOpenFlags = unix.O_NONBLOCK
