package bridge

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/almightie0214/igor-theora/internal/bridgewire"
)

// Config contains the required Maestro-to-Bridge boot arguments.
type Config struct {
	DataDir string
	SpawnID string
	// ExecutionCapacity is explicit NodeRun capacity, independent of provider slots.
	// Zero preserves the serial foreground default.
	ExecutionCapacity int
}

// ErrInvalidConfiguration marks trusted launch configuration that cannot
// become healthy until its owner changes the input and restarts Maestro.
var ErrInvalidConfiguration = errors.New("invalid Bridge configuration")

func invalidConfiguration(err error) error {
	return fmt.Errorf("%w: %v", ErrInvalidConfiguration, err)
}

// ResolveConfig validates the child contract and fixes the data path at startup.
func ResolveConfig(dataDir, spawnID string) (Config, error) {
	if dataDir == "" {
		return Config{}, errors.New("data directory is required")
	}
	if strings.IndexByte(dataDir, 0) >= 0 {
		return Config{}, errors.New("data directory contains a null byte")
	}
	if !bridgewire.ValidSpawnID(spawnID) {
		return Config{}, errors.New("spawn identity must be 32 lowercase hexadecimal characters")
	}
	absoluteDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve data directory: %w", err)
	}
	return Config{DataDir: filepath.Clean(absoluteDataDir), SpawnID: spawnID}, nil
}
