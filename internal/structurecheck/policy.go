package structurecheck

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
)

// The exact implementation of discovery, AST metrics (including bounds), and
// exception admission is the policy material. Embed only these production files;
// report presentation and tests do not define measurement policy.
//
//go:embed automatic.go check.go complexity.go discovery.go exceptions.go manifest.go manifest_json.go metrics.go parse.go
var policySources embed.FS

var currentPolicyDigest = digestPolicyMaterial()

// CurrentPolicyDigest identifies the policy material compiled into this checker.
// It is evidence identity, not a format selector or a compatibility revision.
func CurrentPolicyDigest() string { return currentPolicyDigest }

func digestPolicyMaterial() string {
	h := sha256.New()
	entries, _ := policySources.ReadDir(".") // embed guarantees these files exist
	for _, entry := range entries {          // ReadDir returns lexical filename order
		content, _ := policySources.ReadFile(entry.Name())
		// Git checkout line endings must not change the policy's identity.
		content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
		h.Write([]byte(entry.Name()))
		h.Write([]byte{0})
		h.Write(content)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
