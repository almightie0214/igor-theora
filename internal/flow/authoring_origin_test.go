package flow

import (
	"bytes"
	"testing"
)

func TestAuthoringOriginDoesNotAlterTaskIntent(t *testing.T) {
	b := validBundle()
	plain := canonicalBundle(b)
	if bytes.Contains(canonicalJSON(plain), []byte("AuthoringOrigin")) {
		t.Fatal("source-less canonical bytes gained a field")
	}
	wantIntent := TaskIntentDigest(b, b.Tasks[0])
	source := &AuthoringOrigin{Case: "case", Revision: 1, Digest: [32]byte{1}, Decision: "decision"}
	b.AuthoringOrigin = source
	withSource := canonicalBundle(b)
	if withSource.Graph.ContentDigest == plain.Graph.ContentDigest {
		t.Fatal("source not bound to graph")
	}
	if TaskIntentDigest(withSource, withSource.Tasks[0]) != wantIntent {
		t.Fatal("provenance changed execution intent")
	}
	source.Decision = "changed"
	if withSource.AuthoringOrigin.Decision != "decision" {
		t.Fatal("canonical source aliases caller")
	}
}
