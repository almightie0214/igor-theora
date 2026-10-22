package structurecheck

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
)

// Only measurement and admission code defines policy identity, not reports or tests.
//
//go:embed automatic.go check.go complexity.go discovery.go exceptions.go manifest.go manifest_json.go metrics.go parse.go
var policySources embed.FS

var currentPolicyDigest = digestPolicyMaterial()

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
