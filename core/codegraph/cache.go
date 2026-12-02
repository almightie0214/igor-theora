package codegraph

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

type diskCache struct {
	dir string
}

func newDiskCache(dir string) *diskCache {
	return &diskCache{dir: strings.TrimSpace(dir)}
}

func (c *diskCache) entryPath(bucket, digest string) (string, bool) {
	if c == nil || c.dir == "" || !safeCacheToken(bucket) || !safeCacheToken(digest) {
		return "", false
	}
	return filepath.Join(c.dir, bucket, digest+".json"), true
}

func safeCacheToken(token string) bool {
	if token == "" || token == "." || token == ".." {
		return false
	}
	return !strings.ContainsAny(token, `/\`)
}

func (c *diskCache) readJSON(bucket, digest string, dst any) bool {
	target, ok := c.entryPath(bucket, digest)
	if !ok {
		return false
	}
	data, err := fileio.ReadFile(target)
	if err != nil {
		return false
	}
	// Never remove the shared target on parse error; a concurrent worker may have already replaced it.
	return json.Unmarshal(data, dst) == nil
}

func (c *diskCache) writeJSON(bucket, digest string, src any) error {
	target, ok := c.entryPath(bucket, digest)
	if !ok {
		return nil
	}
	data, err := json.Marshal(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	return publishValidContent(target, data, func(existing []byte) bool {
		return len(existing) > 0 && len(data) > 0 && existing[0] == data[0] && json.Valid(existing)
	})
}

func (c *diskCache) publishTool(prefix, ext string, data []byte) (string, error) {
	if c == nil || c.dir == "" {
		return "", errors.New("codegraph: cache directory is required to publish tool")
	}
	if !safeCacheToken(prefix) || strings.ContainsAny(ext, `/\`) {
		return "", fmt.Errorf("codegraph: invalid tool asset name %q%q", prefix, ext)
	}
	digest := sha256Hex(data)
	dir := filepath.Join(c.dir, "bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	target := filepath.Join(dir, fmt.Sprintf("%s-%s%s", prefix, digest[:16], ext))
	err := publishValidContent(target, data, func(existing []byte) bool {
		return bytes.Equal(existing, data)
	})
	if err != nil {
		return "", err
	}
	return target, nil
}

// publishValidContent publishes new entries via fileio.PublishFile and repairs corrupted
// existing entries via atomic temp+sync+rename (fileio.WriteFile) without ever removing target.
func publishValidContent(target string, data []byte, valid func([]byte) bool) error {
	if existing, err := fileio.ReadFile(target); err == nil {
		if valid(existing) {
			return nil
		}
		return atomicReplaceValid(target, data, valid)
	}
	if err := fileio.PublishFile(target, data, 0600); err != nil {
		return err
	}
	if existing, err := fileio.ReadFile(target); err == nil && !valid(existing) {
		return atomicReplaceValid(target, data, valid)
	}
	return nil
}

func atomicReplaceValid(target string, data []byte, valid func([]byte) bool) error {
	if current, err := fileio.ReadFile(target); err == nil && valid(current) {
		return nil
	}
	err := fileio.WriteFile(target, data, 0600)
	if err == nil {
		return nil
	}
	if current, readErr := fileio.ReadFile(target); readErr == nil && valid(current) {
		return nil
	}
	return err
}

func sha256Hex(parts ...[]byte) string {
	if len(parts) == 0 {
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:])
	}
	if len(parts) == 1 {
		sum := sha256.Sum256(parts[0])
		return hex.EncodeToString(sum[:])
	}
	h := sha256.New()
	var lenBuf [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(part)))
		_, _ = h.Write(lenBuf[:])
		_, _ = h.Write(part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func initTSRunDir(bundleBytes []byte, cache *diskCache) (scriptPath, runDir string, cleanup func(), err error) {
	baseTmp := ""
	if cache != nil && cache.dir != "" {
		if baseTmp, err = filepath.Abs(cache.dir); err != nil {
			return "", "", nil, err
		}
		if err = os.MkdirAll(baseTmp, 0700); err != nil {
			return "", "", nil, err
		}
		if baseTmp, err = resolveLinkTarget(baseTmp); err != nil {
			return "", "", nil, fmt.Errorf("resolve TS cache directory: %w", err)
		}
		if scriptPath, err = newDiskCache(baseTmp).publishTool("ts-analyzer", ".mjs", bundleBytes); err != nil {
			return "", "", nil, err
		}
	}
	if runDir, err = os.MkdirTemp(baseTmp, "ts-run-*"); err != nil {
		return "", "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(runDir) }
	if runDir, err = filepath.Abs(runDir); err != nil {
		cleanup()
		return "", "", nil, err
	}
	// Snapshot and runner identities must agree, including Windows short-path aliases.
	physicalRun, err := resolveLinkTarget(runDir)
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("resolve TS runner directory: %w", err)
	}
	runDir = physicalRun
	if scriptPath == "" {
		scriptPath = filepath.Join(runDir, "ts_analyzer.mjs")
		if err = fileio.WriteFile(scriptPath, bundleBytes, 0600); err != nil {
			cleanup()
			return "", "", nil, err
		}
	}
	return scriptPath, runDir, cleanup, nil
}
