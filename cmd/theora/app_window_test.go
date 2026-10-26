package main

import "testing"

func TestAppWindow(t *testing.T) {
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
