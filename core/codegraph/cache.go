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
	if err := json.Unmarshal(data, dst); err != nil {
		// Corrupted cache entries degrade to a miss and are removed so the next publish replaces them.
		_ = os.Remove(target)
		return false
	}
	return true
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
	return fileio.PublishFile(target, data, 0600)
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
	if existing, err := fileio.ReadFile(target); err == nil {
		if bytes.Equal(existing, data) {
			return target, nil
		}
		_ = os.Remove(target)
	}
	if err := fileio.PublishFile(target, data, 0600); err != nil {
		return "", err
	}
	return target, nil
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
