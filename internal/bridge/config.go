package bridge

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Config contains the required Maestro-to-Bridge boot arguments.
type Config struct {
	DataDir string
	SpawnID string
}

// ResolveConfig validates the child contract and fixes the data path at startup.
func ResolveConfig(dataDir, spawnID string) (Config, error) {
	if dataDir == "" {
		return Config{}, errors.New("data directory is required")
	}
	if strings.IndexByte(dataDir, 0) >= 0 {
		return Config{}, errors.New("data directory contains a null byte")
	}
	if !validSpawnID(spawnID) {
		return Config{}, errors.New("spawn identity must be 32 lowercase hexadecimal characters")
	}
	absoluteDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve data directory: %w", err)
	}
	return Config{DataDir: filepath.Clean(absoluteDataDir), SpawnID: spawnID}, nil
}

func validSpawnID(spawnID string) bool {
	if len(spawnID) != 32 {
		return false
	}
	for _, character := range spawnID {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}
