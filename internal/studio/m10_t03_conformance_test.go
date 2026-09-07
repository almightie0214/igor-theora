package studio

import (
	"os"
	"strings"
	"testing"
)

func TestCodexOtherConformanceRejectsWireMutations(t *testing.T) {
	out, err := DecodeCodexInvocation(codecRequest(), []byte(codecStream()))
	if err != nil {
		t.Fatal(err)
	}
	wire, err := os.ReadFile("testdata/invocation-anthropic.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := codexOtherConformance(out, wire); err != nil {
		t.Fatalf("normal wire: %v", err)
	}
	for _, tc := range []struct{ name, old, replacement string }{
		{"missing message_stop", `,{"type":"message_stop"}`, ""},
		{"changed tool name", `"name":"read_file"`, `"name":"write_file"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mutated := strings.Replace(string(wire), tc.old, tc.replacement, 1)
			if mutated == string(wire) {
				t.Fatal("mutation did not change fixture")
			}
			if err := codexOtherConformance(out, []byte(mutated)); err == nil {
				t.Fatal("wire mutation accepted as equivalent")
			}
		})
	}
}
