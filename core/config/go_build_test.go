package config

import "testing"

func TestIsTheoraModule(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		match         bool
	}{
		{"quoted module", "module \"github.com/almightie0214/igor-theora\"\n", true},
		{"module line missing", "go 1.24\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsTheoraModule([]byte(tc.content)); got != tc.match {
				t.Fatalf("IsTheoraModule() = %v, want %v", got, tc.match)
			}
		})
	}
}
