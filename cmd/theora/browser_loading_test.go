package main_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/almightie0214/igor-theora/core/browser"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

// loadedFor is longer than a browser may do nothing.
const loadedFor = 32 * time.Second

// runLoadingBrowser is a browser that is still on the disk. THEORA_TEST_BROWSER is the one that it becomes, or how it never does:
// stuck does nothing, endless is read for ever.
func runLoadingBrowser() {
	become, part := os.Getenv("THEORA_TEST_BROWSER"), "part" // in the profile, which goes with it
	if become == "stuck" {
		for ; ; pause(5) {
			os.Stat(part) // The timers of a program that hangs go on.
		}
	}
	if err := writePart(part); err != nil {
		panic(err)
	}
	for begun := time.Now(); become == "endless" || time.Since(begun) < loadedFor; pause(1) {
		if err := loadPart(part); err != nil {
			panic(err)
		}
	}
	if err := becomeBrowser(become); err != nil {
		panic(err)
	}
}

func writePart(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Repeat("part", 1<<16)); err != nil {
		return err
	}
	return f.Sync()
}

// prepareBrowser puts the copied binary where a console finds it as its browser, and gives the environment for that. It stays with the
// installation: no name of a program that runs can be removed on Windows.
var prepareBrowser = sync.OnceValues(func() ([]string, error) {
	if err := prepareBinaries(); err != nil {
		return nil, err
	}
	return linkBrowser(filepath.Join(fixtureDir, "programs"))
})

// browserConsole opens a conversation on a console that finds the copied binary in place of a browser.
func browserConsole(t *testing.T, become string) *sandboxChat {
	t.Helper()
	env, err := prepareBrowser()
	if err != nil {
		t.Fatal(err)
	}
	c := actionConsole(t, nil, append(slices.Clone(env), "THEORA_TEST_BROWSER="+become)...)
	// Edge looks for this folder of the person's profile before it starts.
	if err := os.MkdirAll(filepath.Join(c.profile, "AppData", "Local"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.sandboxOpen()
	return c
}

// A browser that comes from a slow disk has the time that it takes. One that is stuck ends and says so, with nothing left of it. The
// console ends without waiting for one that starts.
func TestConsoleBrowserLoading(t *testing.T) {
	t.Parallel()
	real := browser.Find()
	if real == "" {
		t.Skip("이 PC에는 Edge도 Chrome도 없다")
	}
	site := testdir.Server(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `<title>done</title>`) })
	slow, stuck, endless := browserConsole(t, real), browserConsole(t, "stuck"), browserConsole(t, "endless")
	said := make(chan string, 1)
	go func() {
		answer, err := stuck.request("POST", stuck.path+"/pages", map[string]any{"address": site}, 400)
		said <- fmt.Sprint(string(answer), err)
	}()
	go endless.request("POST", endless.path+"/pages", map[string]any{"address": site}, 400)
	profiles := func(c *sandboxChat, within string) []string {
		found, _ := filepath.Glob(filepath.Join(c.profile, ".theora", "secrets", "browser", "*", within))
		return found
	}
	for begun := time.Now(); len(profiles(endless, "part")) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Since(begun) > 30*time.Second {
			t.Fatal("no browser starts")
		}
	}
	late := time.AfterFunc(20*time.Second, func() {
		t.Error("the console waits for a browser that does not come")
		endless.process.Kill()
	})
	endless.quit()
	late.Stop()

	begun := time.Now()
	if page := slow.showPage(site); page.Failed != "" || time.Since(begun) > time.Minute {
		t.Errorf("after %s: %+v", time.Since(begun), page)
	}
	select {
	case why := <-said:
		if !strings.Contains(why, "브라우저가 30초 동안 아무것도 읽거나 쓰지 않아") {
			t.Errorf("the stuck browser: %s", why)
		}
	case <-time.After(20 * time.Second): // It had the time of the slow one too.
		t.Error("nobody ends the stuck browser")
	}
	if left := profiles(stuck, ""); len(left) > 0 {
		t.Errorf("left of the stuck browser: %v", left)
	}
}
