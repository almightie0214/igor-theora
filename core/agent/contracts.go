package agent

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const repositoryRoles = "implementer reviewer cause advisor designer"

const repositoryInstructions = "# Harness instructions"

// An invalid project entry must not silently select a different Theora contract.
func (s Spec) ContractPath(relative string) (path, source, root string, err error) {
	if relative == "AGENTS.md" {
		return s.HarnessContract, "theora", "", nil
	}
	if relative == "project_rules" {
		if s.ProjectContracts == "" {
			return "", "", "", nil
		}
		file, err := projectContractPath(s.ProjectContracts, "AGENTS.md")
		if errors.Is(err, os.ErrNotExist) {
			return "", "", "", nil
		}
		if err == nil {
			err = checkProjectContract(s.ProjectContracts, "AGENTS.md", s.roleContractFile())
		}
		return file, "project", s.ProjectContracts, err
	}
	role := strings.TrimPrefix(relative, "roles"+string(filepath.Separator))
	if role == relative || role == "" || strings.ContainsAny(role, `/\`) || strings.Contains(role, "..") {
		return "", "", "", errors.New("invalid contract selector")
	}
	for _, entry := range []struct{ root, source string }{{s.ArmContracts, "arm"}, {s.ProjectContracts, "project"}} {
		if entry.root == "" {
			continue
		}
		file, err := projectContractPath(entry.root, relative)
		if err == nil {
			return file, entry.source, entry.root, checkProjectContract(entry.root, relative, s.roleContractFile())
		}
		if !errors.Is(err, os.ErrNotExist) {
			return file, entry.source, entry.root, err
		}
	}
	if s.RoleContracts == "" {
		return "", "theora", "", nil
	}
	return filepath.Join(s.RoleContracts, role), "theora", s.RoleContracts, nil
}

func projectContractPath(root, relative string) (string, error) {
	file := root
	parts := append([]string{""}, strings.Split(relative, string(filepath.Separator))...)
	for i, part := range parts {
		file = filepath.Join(file, part)
		info, err := os.Lstat(file)
		if err != nil {
			return file, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return file, fmt.Errorf("%s is not a regular contract file or directory", file)
		}
		if i < len(parts)-1 && !info.IsDir() {
			return file, fmt.Errorf("%s is not a contract directory", file)
		}
	}
	return file, nil
}

func checkProjectContract(root, relative, filename string) error {
	if relative != "AGENTS.md" {
		relative = filepath.Join(relative, filename)
	}
	file, err := projectContractPath(root, relative)
	if err != nil {
		return err
	}
	_, err = readRepositoryFile(file)
	return err
}

func (s Spec) roleContractFile() string {
	if s.Role == "retro" && s.Stage == "curate" {
		return "digest.md"
	}
	return "agent.md"
}

func readRoleContract(s *Spec) (string, error) {
	dir, source, _, err := s.ContractPath(filepath.Join("roles", s.Role))
	if err != nil {
		return source, fmt.Errorf("role contract unreadable: %w", err)
	}
	if dir == "" {
		return source, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, s.roleContractFile()))
	if err != nil {
		return source, fmt.Errorf("role contract unreadable: %w", err)
	}
	s.Instructions = string(data)
	return source, nil
}

func addTheoraRules(s *Spec, source string) error {
	if !s.TheoraRules || source != "theora" || s.RoleContracts == "" || s.Role == "cause" {
		return nil
	}
	file := filepath.Join(s.RoleContracts, s.Role, "theora.md")
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s is not a regular contract file", file)
	}
	if err != nil {
		return fmt.Errorf("role contract unreadable: %w", err)
	}
	data, err := readRepositoryFile(file)
	if err != nil {
		return fmt.Errorf("role contract unreadable: %w", err)
	}
	s.Instructions += "\n\n# Theora repository rules\n\n" + string(data)
	return nil
}

func addSharedTools(s *Spec) error {
	if !strings.Contains(" "+repositoryRoles+" ", " "+s.Role+" ") {
		return nil
	}
	if s.RoleContracts == "" {
		return errors.New("role contract unreadable: tool directory is not configured")
	}
	text := "\n\n# Tools"
	files := []string{filepath.Join(s.Role, "tools.md")}
	if s.Role != "designer" && s.Role != "advisor" {
		files = append([]string{"tools.md"}, files...)
	}
	for _, relative := range files {
		file := filepath.Join(s.RoleContracts, relative)
		info, err := os.Lstat(file)
		if err == nil && !info.Mode().IsRegular() {
			err = fmt.Errorf("%s is not a regular contract file", file)
		}
		if err != nil {
			return fmt.Errorf("role contract unreadable: %w", err)
		}
		data, err := readRepositoryFile(file)
		if err != nil {
			return fmt.Errorf("role contract unreadable: %w", err)
		}
		text += "\n\n" + string(data)
	}
	s.Instructions += text
	return nil
}

func assembleContracts(s Spec) (Spec, error) {
	roleSource, err := readRoleContract(&s)
	if err != nil {
		return s, err
	}
	if utf8.RuneCountInString(s.Instructions) < 4000 || len(s.Instructions) > 64<<10 {
		return s, errors.New("role contract must contain at least 4000 characters and at most 64 KiB")
	}
	if err := addTheoraRules(&s, roleSource); err != nil {
		return s, err
	}
	if err := addSharedTools(&s); err != nil {
		return s, err
	}
	if guidance := toolGuidance(s); guidance != "" {
		s.Instructions += "\n\n" + guidance
	}
	s, err = addGuidance(s)
	if err != nil {
		return s, err
	}
	return prependCommonContracts(s, roleSource)
}

func prependCommonContracts(s Spec, roleSource string) (Spec, error) {
	prefix := ""
	attrs := []any{"agent_run", s.RunID, "role", s.Role, s.Role, roleSource}
	for _, layer := range []struct{ selector, heading, sourceKey string }{
		{"AGENTS.md", repositoryInstructions, "harness"},
		{"project_rules", "# Project rules (.theora/AGENTS.md)", "project_rules"},
	} {
		file, source, _, err := s.ContractPath(layer.selector)
		if err != nil {
			return s, fmt.Errorf("role contract unreadable: %w", err)
		}
		if file == "" && layer.selector == "project_rules" {
			continue
		}
		data, err := readRepositoryFile(file)
		if err == nil && utf8.RuneCount(data) > 16000 {
			err = errors.New("more than 16000 characters")
		}
		if err != nil {
			return s, fmt.Errorf("role contract unreadable: %w", err)
		}
		prefix += layer.heading + "\n\n" + string(data) + "\n\n"
		attrs = append(attrs, layer.sourceKey, source)
	}
	s.Instructions = prefix + s.Instructions
	// Log the sources actually read, without another filesystem probe.
	logger := s.Logger
	if logger == nil {
		logger = slog.Default().With("run", s.RunID, "stage", s.Role)
	}
	logger.Info("contracts", attrs...)
	return s, nil
}

func readRepositoryFile(file string) ([]byte, error) {
	if file == "" {
		return nil, errors.New("contract file is not configured")
	}
	root, path, err := checkedPath(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readText(root, path)
}
