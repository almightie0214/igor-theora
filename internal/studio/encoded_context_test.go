package studio

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestEncodedContextCountsSchemaEscapingAndPrivate(t *testing.T) {
	r, mappings, material := exactPrivateFixture()
	base, err := EncodeCodexInvocation(r, mappings, material)
	if err != nil {
		t.Fatal(err)
	}
	r.Tools[0].Schema = json.RawMessage(`{"type":"object","description":"` + strings.Repeat("<>&", 1000) + `"}`)
	wire, err := EncodeCodexInvocation(r, mappings, material)
	if err != nil || len(wire.Body) <= len(base.Body) || !strings.Contains(string(wire.Body), `\u003c`) {
		t.Fatal("final encoding not measured", err)
	}
	r.Content[0].Text = strings.Repeat("x", MaxCodexWireBytes)
	if _, err = EncodeCodexInvocation(r, mappings, material); !errors.Is(err, ErrContextCapacity) {
		t.Fatal("overflow", err)
	}
}

func TestCodexPrivateRejectsPublicFields(t *testing.T) {
	r, mappings, private := exactPrivateFixture()
	private[0].ExactBody = []byte(`{"type":"reasoning","id":"r","summary":[],"encrypted_content":"opaque","text":"must not be forwarded"}`)
	if _, err := EncodeCodexInvocation(r, mappings, private); err == nil {
		t.Fatal("unvalidated public material forwarded")
	}
}
