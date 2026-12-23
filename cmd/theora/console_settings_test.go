package main_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/internal/testdir"
)

// The person's choices for the console reach the other screens and the first page of a new one.
// English turns what the console tells the person into English, here and on the phone.
func TestConsoleChoices(t *testing.T) {
	t.Parallel()
	j := consoleNewJob(t)
	c := startConsole(t, j.home, j.profile, "")
	j.finish()
	hangul := regexp.MustCompile(`[가-힣]`)
	notice := func() string {
		var notices []struct{ Title, Task string }
		c.get("/api/push/notices", &notices)
		if len(notices) != 1 || notices[0].Task != j.id || !strings.HasPrefix(notices[0].Title, j.id) {
			t.Fatalf("notices for the landed Task: %+v", notices)
		}
		return notices[0].Title
	}
	refusal := func() string { return string(c.call("POST", "/api/tasks/"+j.id+"/stop", nil, 409)) }
	if !hangul.MatchString(notice()) || !hangul.MatchString(refusal()) {
		t.Fatalf("before the choice: %q, %q", notice(), refusal())
	}
	events := c.events(t.Context(), "")
	c.call("PUT", "/api/settings/console", map[string]string{"language": "en", "theme": "dark"}, 200)
	for events.next(t, "the settings event").Kind != "settings" {
	}
	if hangul.MatchString(notice()) || hangul.MatchString(refusal()) {
		t.Fatalf("after the choice: %q, %q", notice(), refusal())
	}
	// The page is served only after a web build.
	if page, err := c.request("GET", "/", nil, 200); err == nil && !strings.Contains(string(page), `<html lang="en" class="dark"`) {
		t.Fatalf("first page: %.200s", page)
	}
	var settings struct{ Language, Theme, Send string }
	c.get("/api/settings/console", &settings)
	c.call("PUT", "/api/settings/console", map[string]string{"language": "klingon"}, 400)
	c.call("PUT", "/api/settings/console", map[string]string{"theme": "sepia"}, 400)
	if settings.Language != "en" || settings.Theme != "dark" || settings.Send != "enter" {
		t.Fatalf("saved settings %+v", settings)
	}
	if out, err := childCLI(t, j.home, j.profile, "", "status").CombinedOutput(); err != nil || hangul.MatchString(string(out)) {
		t.Fatalf("status after the choice: %s, %v", out, err)
	}
	testdir.Write(t, j.home+"/config/language.json", "{")
	if !hangul.MatchString(refusal()) {
		t.Fatal("an unreadable language setting did not fall back to Korean")
	}
}
