package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"
)

// Ordinary tool outputs retain their address for filesystem-safe IDs.
// Other opaque IDs have a disjoint namespace, never a caller-supplied path.
func outputFilename(callID string) (string, error) {
	hash, err := runOutputFilename(callID)
	if err != nil {
		return "", err
	}
	if callID == "." || callID == ".." || len(callID) > 200 || strings.ContainsAny(callID, "/\\:*?\"<>|\x00\r\n") || !filepath.IsLocal(callID+".txt") {
		return filepath.Join("opaque", hash), nil
	}
	return callID + ".txt", nil
}

func runOutputFilename(callID string) (string, error) {
	if callID == "" {
		return "", fmt.Errorf("call_id must not be empty")
	}
	return fmt.Sprintf("%x.txt", sha256.Sum256([]byte(callID))), nil
}

func outputLabel(ref string) string {
	if len(ref) <= 256 && !strings.ContainsFunc(ref, unicode.IsControl) {
		return ref
	}
	return fmt.Sprintf("output sha256:%x", sha256.Sum256([]byte(ref)))
}

const outputFilePrefix = "output-file:"

// Full-output notices have a fixed budget even when an opaque provider ID does not.
func fullOutputReference(callID string) string {
	ref := OutputReference(callID)
	minimum := len(injectionHeader) + len("\n\"\"\n[truncated]")
	if len(fmt.Sprintf("\nfull output: read_output %q", ref)) <= toolOutputLimit-minimum {
		return ref
	}
	return fmt.Sprintf("%s%x", outputFilePrefix, sha256.Sum256([]byte(callID)))
}

func readOutputFileReference(dir, ref string) (string, error) {
	digest := strings.TrimPrefix(ref, outputFilePrefix)
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != sha256.Size || hex.EncodeToString(decoded) != digest {
		return "", fmt.Errorf("invalid full-output reference")
	}
	if dir == "" {
		return "", fmt.Errorf("full-output files are unavailable in this run")
	}
	return readFullOutput(dir, filepath.Join("opaque", digest+".txt"))
}

func ReadToolOutput(dir, callID string) (string, error) {
	name, err := outputFilename(callID)
	if err != nil {
		return "", err
	}
	return readFullOutput(dir, name)
}

func ReadRunOutput(dir, callID string) (string, error) {
	name, err := runOutputFilename(callID)
	if err != nil {
		return "", err
	}
	return readFullOutput(dir, name)
}

// WriteToolOutput stores ordinary output without changing existing safe-ID addresses.
func WriteToolOutput(dir, callID, output string) error {
	name, err := outputFilename(callID)
	if err != nil {
		return err
	}
	return writeOutputFile(dir, name, output)
}

func WriteRunOutput(dir, callID, output string) error {
	name, err := runOutputFilename(callID)
	if err != nil {
		return err
	}
	return writeOutputFile(dir, name, output)
}

func writeOutputFile(dir, name, output string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	return root.WriteFile(name, []byte(output), 0600)
}

func readFullOutput(dir, name string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		// Only a non-directory proves no output file exists; other errors must not trigger fallback.
		if info, statErr := os.Stat(dir); errors.Is(err, syscall.ENOTDIR) || statErr == nil && !info.IsDir() {
			return "", os.ErrNotExist
		}
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(name)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("output must name a regular file")
	}
	data, err := root.ReadFile(name)
	return string(data), err
}
