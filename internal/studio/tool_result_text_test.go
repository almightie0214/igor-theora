package studio

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestToolResultTextPreservesExactBytes(t *testing.T) {
	for _, raw := range [][]byte{[]byte("한글 text"), {0xea}, {0, 0xff, 0xfe}, bytes.Repeat([]byte{0xff}, MaxToolSourceBytes)} {
		output, encoding := toolResultText(raw)
		if err := validateToolResultText(output, encoding); err != nil {
			t.Fatal(err)
		}
		decoded := []byte(output)
		if encoding == "base64" {
			var err error
			decoded, err = base64.StdEncoding.DecodeString(output)
			if err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(raw, decoded) {
			t.Fatal("Tool output bytes changed")
		}
	}
	text, encoding := toolResultText([]byte("한글"))
	if text != "한글" || encoding != "" {
		t.Fatal("valid UTF-8 no longer uses the text representation")
	}
}

func TestToolResultTextRejectsInvalidRepresentation(t *testing.T) {
	for _, c := range []struct{ output, encoding string }{
		{string([]byte{0xea}), ""}, {"eA==", "hex"}, {"eA", "base64"}, {"eB==", "base64"}, {"eA==\n", "base64"},
		{strings.Repeat("x", MaxToolSourceBytes+1), ""}, {base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xff}, MaxToolSourceBytes+1)), "base64"},
	} {
		if err := validateToolResultText(c.output, c.encoding); err == nil {
			t.Fatal("invalid/oversized output representation accepted", c.encoding)
		}
	}
}
