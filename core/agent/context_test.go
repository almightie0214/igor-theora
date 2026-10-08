package agent

import (
	"reflect"
	"strings"
	"testing"

	"github.com/almightie0214/igor-theora/core/codex"
)

func TestInputCapDerivedFromContextTokens(t *testing.T) {
	t.Parallel()
	const cap = 2520000
	for _, count := range []int{cap, cap + 1} {
		items := []codex.Item{{Kind: "message", Role: "user", Text: "packet"},
			{Kind: "function_call", CallID: "c1", Name: "read_file", Arguments: `{}`},
			{Kind: "function_call_output", CallID: "c1", Output: ""}}
		items[2].Output = strings.Repeat("글", count-inputChars(items))
		if got := inputChars(items); got != count {
			t.Fatalf("test input = %d characters; want %d", got, count)
		}
		got, err := elideInput(items, cap)
		if err != nil {
			t.Fatal(err)
		}
		elided := strings.HasPrefix(got[2].Output, "[elided: ")
		if elided != (count > cap) {
			t.Fatalf("%d characters: elided = %v", count, elided)
		}
		if !reflect.DeepEqual(got[:2], items[:2]) {
			t.Fatal("message or call changed")
		}
	}
}
