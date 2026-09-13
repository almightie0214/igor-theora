package studio

import "time"

func oauthElapsedMilliseconds(started time.Time) uint64 {
	elapsed := time.Since(started)
	// Round up so repeated sub-millisecond calls cannot evade cumulative accounting.
	millis := uint64(elapsed / time.Millisecond)
	if elapsed%time.Millisecond != 0 {
		millis++
	}
	return millis
}
