//go:build windows && amd64

package studio

import (
	"github.com/almightie0214/igor-theora/internal/nativeprocess"
	"golang.org/x/sys/windows"
)

// Termination first rejects new descendants and retains exact process handles;
// accounting zero alone is not sufficient evidence of physical exit.
func settleProcessJob(job windows.Handle, r *processReceipt) {
	if err := nativeprocess.DrainJob(job); err != nil {
		r.DescendantError = err.Error()
		return
	}
	r.DescendantsCleared = true
}
