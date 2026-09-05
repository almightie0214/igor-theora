package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const leaseMetadataLimit = 256

type runtimeLease struct {
	file *os.File
}

type leaseMetadata struct {
	SpawnID string `json:"spawn_id"`
	PID     int    `json:"pid"`
}

func acquireRuntimeLease(dataDir, spawnID string) (*runtimeLease, error) {
	lockPath := filepath.Join(dataDir, "bridge.lock")
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open runtime lock %q: %w", lockPath, err)
	}
	if err := tryLockFile(file); err != nil {
		_ = file.Close()
		if errors.Is(err, errLockContended) {
			return nil, fmt.Errorf("%w: %q", errDataDirectoryInUse, dataDir)
		}
		return nil, fmt.Errorf("lock runtime lease %q: %w", lockPath, err)
	}
	lease := &runtimeLease{file: file}
	if err := lease.writeMetadata(spawnID); err != nil {
		_ = lease.Close()
		return nil, fmt.Errorf("write runtime lease metadata %q: %w", lockPath, err)
	}
	return lease, nil
}

func (lease *runtimeLease) writeMetadata(spawnID string) error {
	metadata, err := json.Marshal(leaseMetadata{SpawnID: spawnID, PID: os.Getpid()})
	if err != nil {
		return err
	}
	metadata = append(metadata, '\n')
	if len(metadata) > leaseMetadataLimit {
		return errors.New("runtime lease metadata exceeds size limit")
	}
	if err := lease.file.Truncate(0); err != nil {
		return err
	}
	if _, err := lease.file.WriteAt(metadata, 0); err != nil {
		return err
	}
	return lease.file.Sync()
}

func (lease *runtimeLease) Close() error {
	unlockErr := unlockFile(lease.file)
	closeErr := lease.file.Close()
	return errors.Join(unlockErr, closeErr)
}
