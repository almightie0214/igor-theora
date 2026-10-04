package studio

import "github.com/almightie0214/igor-theora/internal/nativeprocess"

// Semantic uncertainty does not keep an ended writer alive. Conversely, every
// native owner must preserve occupancy when physical joining is incomplete,
// even if its receipt was successfully persisted or the caller was cancelled.
func processCleanupError(r processReceipt) error {
	if r.PID == 0 && !r.Activated {
		return nil
	}
	if !processWriterEnded(r) {
		return nativeprocess.ErrCleanupIncomplete
	}
	return nil
}
