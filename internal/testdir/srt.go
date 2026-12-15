package testdir

import (
	"runtime"
	"testing"
)

// Windows srt queues permission commands per user across test binaries.
// The default 16 passed, but at 32, srt-win status checks hit the fork's
// 15 s timeout. Cap each binary at 8, faster here than 4 or 16.
var srtSlots = make(chan struct{}, 8)

// SRT checks availability and, on Windows, reserves a slot until test cleanup.
// Call once after Parallel (if used) and before creating fixtures.
// Subtests must not reserve another slot while their parent holds one.
func SRT(t *testing.T) {
	t.Helper()
	if err := srtAvailability(); err != nil {
		t.Fatalf("이 환경에서는 srt를 띄울 수 없다(srt 샌드박스 안 등): %v", err)
	}
	if runtime.GOOS == "windows" {
		srtSlots <- struct{}{}
		t.Cleanup(func() { <-srtSlots })
	}
}
