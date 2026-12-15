package testdir

import (
	"runtime"
	"testing"
)

// Windows srt serializes permission commands per user. On a 16-core host,
// eight concurrent tests per binary finished faster than four or sixteen.
var srtSlots = make(chan struct{}, 8)

// SRT checks availability and, on Windows, reserves a slot until test cleanup.
// Call it once per sandbox test, after Parallel and before creating fixtures.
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
