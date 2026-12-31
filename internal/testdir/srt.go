package testdir

import (
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Windows srt queues permission commands per user across test binaries.
// The default 16 passed, but at 32, srt-win status checks hit the fork's
// 15 s timeout. Cap each binary at 8, faster here than 4 or 16.
var srtSlots = make(chan struct{}, 8)

// srtTests holds the names of the tests that called SRT. Only they start srt.
var srtTests sync.Map

// usesSRT tells whether the test or a parent of it called SRT.
func usesSRT(test string) bool {
	for {
		if _, ok := srtTests.Load(test); ok {
			return true
		}
		parent := strings.LastIndexByte(test, '/')
		if parent < 0 {
			return false
		}
		test = test[:parent]
	}
}

// CheckGrants fails the test for the srt write grants left in these directories, and removes them.
func CheckGrants(t *testing.T, dirs []string) {
	t.Helper()
	owners := map[string]string{}
	for _, dir := range dirs {
		owners[dir] = t.Name()
	}
	if err := leftGrants(owners); err != nil {
		t.Error(err)
	}
}

// plainDirs are the directories of the ended tests that did not call SRT, each with its test. dirsMu guards it.
var plainDirs = map[string]string{}

// checkPlainGrants is CheckGrants for all tests that did not call SRT.
func checkPlainGrants() error {
	dirsMu.Lock()
	defer dirsMu.Unlock()
	return leftGrants(plainDirs)
}

// SRT checks availability and, on Windows, reserves a slot until test cleanup.
// Call once after Parallel (if used) and before creating fixtures.
// Subtests must not reserve another slot while their parent holds one.
func SRT(t *testing.T) {
	t.Helper()
	if err := srtAvailability(); err != nil {
		t.Fatalf("이 환경에서는 srt를 띄울 수 없다(srt 샌드박스 안 등): %v", err)
	}
	srtTests.Store(t.Name(), nil)
	if runtime.GOOS == "windows" {
		srtSlots <- struct{}{}
		t.Cleanup(func() { <-srtSlots })
	}
}
