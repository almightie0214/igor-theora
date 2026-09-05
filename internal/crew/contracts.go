package crew

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const MaxRoleContractBytes = 64 * 1024

// RoleContract preserves exact bytes and source provenance, not Tool authority.
// Repository is the absolute repository root; Path is repository-relative.
type RoleContract struct {
	Role       RoleID
	Repository string
	Path       string
	Content    string
	Digest     Digest
}

func roleContractPath(role RoleID) (string, error) {
	if err := addIdentity(map[RoleID]struct{}{}, role, struct{}{}, "contract role"); err != nil {
		return "", err
	}
	if strings.ContainsAny(string(role), `/\:`) || role == "." || role == ".." {
		return "", fmt.Errorf("invalid contract role path %q", role)
	}
	return "roles/" + string(role) + "/agent.md", nil
}

// LoadRoleContracts reads only selected Roles. os.Root confines resolution even
// through symlinks and concurrent renames. The caller supplies the trusted root.
// Snapshot once and retain this value when retrying Publish; never reload on retry.
func LoadRoleContracts(repository string, roles []RoleID) ([]RoleContract, error) {
	absolute, err := filepath.Abs(repository)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("contract repository: %w", err)
	}
	defer root.Close()
	contracts := make([]RoleContract, 0, len(roles))
	seen := make(map[RoleID]struct{})
	for _, role := range roles {
		path, err := roleContractPath(role)
		if err != nil {
			return nil, err
		}
		if _, ok := seen[role]; ok {
			return nil, fmt.Errorf("duplicate contract role %q", role)
		}
		seen[role] = struct{}{}
		body, err := readRoleContract(root, path)
		if err != nil {
			return nil, fmt.Errorf("contract %q: %w", role, err)
		}
		contracts = append(contracts, RoleContract{role, absolute, path, string(body), sha256.Sum256(body)})
	}
	return contracts, nil
}

func readRoleContract(root *os.Root, path string) ([]byte, error) {
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	body, err := io.ReadAll(io.LimitReader(f, MaxRoleContractBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxRoleContractBytes {
		return nil, fmt.Errorf("exceeds %d bytes", MaxRoleContractBytes)
	}
	if !utf8.Valid(body) {
		return nil, fmt.Errorf("invalid UTF-8")
	}
	return body, nil
}

func validateContracts(contracts []RoleContract, registry Registry) error {
	roles := make(map[RoleID]bool, len(registry.Roles))
	for _, role := range registry.Roles {
		roles[role.ID] = true
	}
	seen := make(map[RoleID]bool, len(contracts))
	for _, c := range contracts {
		path, err := roleContractPath(c.Role)
		if err != nil {
			return err
		}
		if !roles[c.Role] || seen[c.Role] {
			return fmt.Errorf("unknown or duplicate contract role %q", c.Role)
		}
		seen[c.Role] = true
		if c.Path != path || !utf8.ValidString(c.Repository) || !filepath.IsAbs(c.Repository) || strings.ContainsRune(c.Repository, 0) {
			return fmt.Errorf("invalid contract provenance for %q", c.Role)
		}
		if len(c.Content) > MaxRoleContractBytes || !utf8.ValidString(c.Content) || sha256.Sum256([]byte(c.Content)) != c.Digest {
			return fmt.Errorf("invalid contract content for %q", c.Role)
		}
	}
	return nil
}
