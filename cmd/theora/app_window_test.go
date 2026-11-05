package main

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAppWindow(t *testing.T) {
	testHome(t)
	t.Run("commands and documents", func(t *testing.T) { checkWindowCommands(t) })
	t.Run("frame changes", func(t *testing.T) { checkWindowFrameChanges(t) })
	for _, tc := range []struct {
		uri              string
		inside, external bool
	}{
		{"http://127.0.0.1:7470/", true, false},
		{"http://127.0.0.1:7470/tasks?x=1", true, false},
		{"https://github.com/o/r/issues/1", false, true},
		{"http://example.com/", false, true},
		{"http://127.0.0.1:7471/", false, true},
		{"http://localhost:7470/", false, true},
		{"about:blank", false, false},
		{"file:///C:/x", false, false},
		{"javascript:alert(1)", false, false},
		{"data:text/html,x", false, false},
		{"%zz", false, false},
	} {
		t.Run(tc.uri, func(t *testing.T) {
			inside, external := appWindowTarget(tc.uri)
			if inside != tc.inside || external != tc.external {
				t.Fatalf("target: (%t, %t), want (%t, %t)", inside, external, tc.inside, tc.external)
			}
		})
	}
	for _, args := range [][]string{{"window"}, {"window", "extra"}, {"window", "--project", "somewhere"}} {
		_, err := parseArguments(args, t.TempDir())
		if (err == nil) != (len(args) == 1) {
			t.Fatalf("arguments %q: %v", args, err)
		}
	}
}

func checkWindowFrameChanges(t *testing.T) {
	failure := errors.New("SetWindowPos failed")
	for _, tc := range []struct {
		name          string
		current, want bool
		setPosError   error
	}{
		{"custom titlebar", false, true, nil},
		{"system frame", true, false, nil},
		{"unchanged custom titlebar", true, true, nil},
		{"unchanged system frame", false, false, nil},
		{"failed custom titlebar", false, true, failure},
		{"failed system frame", true, false, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := tc.current
			var calls []uintptr
			var stateDuringCall bool
			err := windowFrameChange(&current, tc.want, func(flags uintptr) error {
				calls = append(calls, flags)
				stateDuringCall = current
				return tc.setPosError
			})
			if !errors.Is(err, tc.setPosError) {
				t.Fatalf("frame change error: %v, want %v", err, tc.setPosError)
			}
			wantState := tc.want
			if tc.setPosError != nil {
				wantState = tc.current
			}
			if current != wantState {
				t.Fatalf("frame state: %t, want %t", current, wantState)
			}
			if tc.current == tc.want {
				if len(calls) != 0 {
					t.Fatalf("unchanged frame called SetWindowPos: %v", calls)
				}
				return
			}
			// Win32 SWP_NOSIZE | NOMOVE | NOZORDER | NOACTIVATE | FRAMECHANGED.
			if len(calls) != 1 || calls[0] != 0x37 {
				t.Fatalf("SetWindowPos flags: %v, want one call with 0x37", calls)
			}
			if stateDuringCall != tc.want {
				t.Fatalf("state during frame recalculation: %t, want %t", stateDuringCall, tc.want)
			}
		})
	}
}

func checkWindowCommands(t *testing.T) {
	h := uiHandler(nil, "", "127.0.0.1:7470", "")
	shell := httptest.NewRecorder()
	h.ServeHTTP(shell, httptest.NewRequest("GET", "http://127.0.0.1:7470/", nil))
	if shell.Code != 200 || shell.Body.Len() == 0 {
		t.Fatalf("shell: %d %s", shell.Code, shell.Body)
	}
	for _, tc := range []struct {
		source string
		allow  bool
	}{
		{"http://127.0.0.1:7470/", true},
		{"http://127.0.0.1:7470/tasks", true},
		{"http://127.0.0.1:7470/usage", true},
		{"http://127.0.0.1:7470/settings/theme", true},
		{"http://127.0.0.1:7470/visual#%3Cb%3Ex%3C%2Fb%3E", false},
		{"http://127.0.0.1:7470/api/snapshot", false},
		{"http://127.0.0.1:7470/static/console.js", false},
		{"https://example.com/", false},
		{"about:blank", false},
		{"%zz", false},
	} {
		t.Run(tc.source, func(t *testing.T) {
			for _, message := range []string{"titlebar", "minimize", "maximize", "close", "drag", ""} {
				for _, read := range []error{nil, errors.New("not a string")} {
					command, ok := appWindowCommand(tc.source, message, read)
					want := tc.allow && message != "drag" && message != "" && read == nil
					wantCommand := ""
					if want {
						wantCommand = message
					}
					if ok != want || command != wantCommand {
						t.Fatalf("command %q read %v: (%q, %t), want allow %t", message, read, command, ok, want)
					}
				}
			}
			u, err := url.Parse(tc.source)
			inside, _ := appWindowTarget(tc.source)
			if err != nil || !inside || strings.HasPrefix(u.Path, "/api/") {
				return
			}
			request := httptest.NewRequest("GET", tc.source, nil)
			request.Header.Set("Accept", "text/html")
			out := httptest.NewRecorder()
			h.ServeHTTP(out, request)
			servedShell := bytes.Equal(out.Body.Bytes(), shell.Body.Bytes())
			if servedShell != consoleShellPath(u.Path) || servedShell != tc.allow {
				t.Fatalf("document %q: served shell %t, boundary %t, want %t", u.Path, servedShell, consoleShellPath(u.Path), tc.allow)
			}
		})
	}
}
