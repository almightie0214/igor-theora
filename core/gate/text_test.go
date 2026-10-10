package gate

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestGateTextBound(t *testing.T) {
	t.Parallel()
	t.Run("exact limit", func(t *testing.T) {
		t.Parallel()
		var output Text
		want := strings.Repeat("a", TextLimit)
		output.Add(want)
		if got := output.String(); got != want {
			t.Fatalf("exact-limit output changed: got %d bytes", len(got))
		}
	})
	for _, test := range []struct {
		name, input string
		rawKept     func(string) int
	}{
		{"multibyte", strings.Repeat("界", 140000), func(s string) int { return len(s) }},
		{"rune boundary", strings.Repeat("a", TextLimit-25) + "界" + strings.Repeat("b", 100), func(s string) int { return len(s) }},
		{"invalid bytes", strings.Repeat("\xff", 30000), utf8.RuneCountInString},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var output Text
			output.Add(test.input)
			got := output.String()
			if len(got) > TextLimit || !utf8.ValidString(got) {
				t.Fatalf("invalid bounded output: %d bytes", len(got))
			}
			cut := strings.Index(got, "\n[truncated ")
			if cut < 0 {
				t.Fatal("missing truncation marker")
			}
			marker := fmt.Sprintf("\n[truncated %d bytes]", output.total-test.rawKept(got[:cut]))
			if got[cut:] != marker {
				t.Fatalf("incorrect omitted byte count: %q", got[cut:])
			}
		})
	}
}
