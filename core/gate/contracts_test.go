package gate

import (
	"strings"
	"testing"
)

func TestGateOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"capture", checkOutputCapture}, {"failure summary", checkSummaryFailures}, {"build summary", checkSummaryBuild}, {"summary caps", checkSummaryCaps}, {"summary order", checkSummaryOrder},
	} {
		t.Run(tc.name, tc.run)
	}
	var observed []Progress
	p := newCommandProgress(Options{Observe: func(p Progress) { observed = append(observed, p) }}, []string{"go", "test", "{affected}"}, 1, 1, []string{"m/a", "m/b", "m/c"}, false)
	out := cappedOutput{limit: 1, progress: p}
	// Fragmented and duplicate lines count each package once even after the raw output cap.
	for _, text := range []string{"o", "k\tm/a\t0.1s\nFAIL\tm/b\t0.2s\nok\tm/a\t0.1s\n", "? m/c [no test files]\n"} {
		if _, err := out.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	p.deliver()
	p.emit(&CommandResult{ExitCode: 1})
	last := observed[len(observed)-1]
	if last.Done != 3 || last.Failed != 1 || last.Next != "" || last.Result == nil || !out.truncated {
		t.Fatalf("progress=%+v", observed)
	}
	if len(observed) != 5 || observed[0].Next != "m/a" || observed[1].Next != "m/b" {
		t.Fatalf("progress sequence=%+v", observed)
	}
}

func TestGateEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name, names string
		allowed     bool
		overrides   map[string]string
	}{
		{"windows", "SystemDrive APPDATA ProgramData ALLUSERSPROFILE ProgramFiles(x86) HOMEDRIVE HOMEPATH ComSpec PATHEXT LOCALAPPDATA", true, nil},
		{"locale", "LANG LANGUAGE NLSPATH LC_CTYPE LC_MESSAGES LC_PAPER", true, nil},
		{"xdg", "XDG_CONFIG_HOME XDG_CACHE_HOME", true, nil},
		{"excluded", "SECRET THEORA_LIVE TERM SSH_AUTH_SOCK DOTNET_ROOT LC_PROJECT_TOKEN THEORA_BUDGET_FILE", false, map[string]string{"SECRET": "also-secret", "LC_PROJECT_TOKEN": "also-secret"}},
		{"overrides", "TMP TEMP TMPDIR THEORA_BUDGET_FILE GOFLAGS LOCALAPPDATA", true, map[string]string{
			"TMP": "run-temp", "TEMP": "run-temp", "TMPDIR": "run-temp",
			"THEORA_BUDGET_FILE": "candidate-budget", "GOFLAGS": "-mod=readonly", "LOCALAPPDATA": "cache-root",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := strings.Fields(tc.names)
			for _, name := range names {
				t.Setenv(name, "host-"+name)
			}
			values := make(map[string]string)
			for _, entry := range Environment(tc.overrides) {
				name, value, ok := strings.Cut(entry, "=")
				if !ok {
					t.Fatalf("invalid environment entry %q", entry)
				}
				key := strings.ToUpper(name)
				if _, exists := values[key]; exists {
					t.Fatalf("duplicate environment name %q", name)
				}
				values[key] = value
			}
			for _, name := range names {
				value, exists := values[strings.ToUpper(name)]
				if exists != tc.allowed {
					t.Errorf("%s present = %v; want %v", name, exists, tc.allowed)
				}
				want := "host-" + name
				if override, ok := tc.overrides[name]; ok {
					want = override
				}
				if tc.allowed && value != want {
					t.Errorf("%s = %q; want %q", name, value, want)
				}
			}
		})
	}
}
