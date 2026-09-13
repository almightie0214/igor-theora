// Package maestro owns Bridge child process lifecycle and restart policy.
// It does not import or make decisions for Bridge's in-process subsystems.
package maestro

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Config contains fixed absolute paths needed to start the supervisor.
type Config struct {
	BridgeBin string
	DataDir   string
	API       *APIConfig
}

// ResolveConfig fixes and validates process paths before supervisor startup.
func ResolveConfig(bridgeBin, dataDir string) (Config, error) {
	executable := ""
	if bridgeBin == "" {
		var err error
		executable, err = os.Executable()
		if err != nil {
			return Config{}, fmt.Errorf("resolve maestro executable: %w", err)
		}
	}
	resolvedBridge, err := resolveBridgePath(bridgeBin, executable)
	if err != nil {
		return Config{}, err
	}
	resolvedData, err := resolveDataDir(dataDir)
	if err != nil {
		return Config{}, err
	}
	return Config{BridgeBin: resolvedBridge, DataDir: resolvedData}, nil
}

func resolveBridgePath(bridgeBin, executable string) (string, error) {
	candidate := bridgeBin
	if candidate == "" {
		name := "bridge"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		candidate = filepath.Join(filepath.Dir(executable), name)
	}
	absolute, err := absolutePath(candidate, "bridge binary")
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("inspect bridge binary: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("bridge binary is not a regular file")
	}
	return absolute, nil
}

func resolveDataDir(dataDir string) (string, error) {
	candidate := dataDir
	if candidate == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve user config directory: %w", err)
		}
		candidate = filepath.Join(configDir, "igor-theora")
	}
	return absolutePath(candidate, "data directory")
}

func absolutePath(path, label string) (string, error) {
	if strings.IndexByte(path, 0) >= 0 {
		return "", fmt.Errorf("%s contains a null byte", label)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", label, err)
	}
	return filepath.Clean(absolute), nil
}
