package config

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/almightie0214/igor-theora"
)

// BuildSourceRoot is set with -X to keep contract lookup independent of compiler paths.
var BuildSourceRoot string

type contractFile struct {
	name string
	data []byte
}

func DefaultRoles(projectPath string) string {
	return defaultContract(sourceCheckout(), "roles")
}

// The target project's AGENTS.md is not Theora's harness contract.
func DefaultHarness() string {
	return defaultContract(sourceCheckout(), "AGENTS.md")
}

func defaultContract(source, name string) string {
	// Callers of the string-only defaults still cannot run without contracts; config loads preserve the error.
	path, _ := contractPath(source, name)
	return path
}

func contractPath(source, name string) (string, error) {
	root, err := contractsRoot(source)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, name), nil
}

func sourceCheckout() string {
	if BuildSourceRoot != "" {
		if !filepath.IsAbs(BuildSourceRoot) {
			return ""
		}
		return filepath.Clean(BuildSourceRoot)
	}
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	return checkoutOf(source)
}

func checkoutOf(source string) string {
	if !filepath.IsAbs(source) {
		return ""
	}
	return filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
}

func bundledFiles() ([]contractFile, string, error) {
	var files []contractFile
	digest := sha256.New()
	err := fs.WalkDir(theora.Contracts, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := theora.Contracts.ReadFile(name)
		if err != nil {
			return err
		}
		files = append(files, contractFile{name, data})
		fmt.Fprintf(digest, "%s\x00%d\x00", name, len(data))
		digest.Write(data)
		return nil
	})
	return files, fmt.Sprintf("%x", digest.Sum(nil))[:12], err
}

func contractsRoot(source string) (string, error) {
	files, digest, err := bundledFiles()
	if err != nil {
		return "", fmt.Errorf("read bundled contracts: %w", err)
	}
	if completeContracts(source, files) {
		return source, nil
	}
	home, err := HomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "contracts", digest)
	if completeContracts(dir, files) {
		return dir, nil
	}
	return publishContracts(dir, files)
}

func completeContracts(root string, files []contractFile) bool {
	if root == "" {
		return false
	}
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file.name))
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		if _, err := os.ReadFile(path); err != nil {
			return false
		}
	}
	return true
}

func publishContracts(dir string, files []contractFile) (string, error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return "", fmt.Errorf("create contracts directory: %w", err)
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".contracts-*")
	if err != nil {
		return "", fmt.Errorf("create contracts temporary directory: %w", err)
	}
	defer os.RemoveAll(tmp)
	for _, file := range files {
		path := filepath.Join(tmp, filepath.FromSlash(file.name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return "", fmt.Errorf("create role directory: %w", err)
		}
		if err := os.WriteFile(path, file.data, 0600); err != nil {
			return "", fmt.Errorf("write bundled contract: %w", err)
		}
	}
	if err := os.Rename(tmp, dir); err != nil && !completeContracts(dir, files) {
		return "", fmt.Errorf("publish bundled contracts: %w", err)
	}
	return dir, nil
}
