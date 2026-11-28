package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type targetLayout struct {
	EntryFiles      map[string][]string // target -> entry files (e.g. boot -> [web/src/main.tsx])
	SettingsTargets []string            // sorted targets owning settings.tsx
	DetailTargets   []string            // sorted targets owning detailTab.tsx
}

func discoverTargets(root string) (targetLayout, error) {
	layout := targetLayout{
		EntryFiles: map[string][]string{
			"boot": {"web/src/main.tsx"},
		},
	}
	screensDir := filepath.Join(root, "web", "src", "screens")
	entries, err := os.ReadDir(screensDir)
	if errors.Is(err, os.ErrNotExist) {
		return layout, nil
	}
	if err != nil {
		return targetLayout{}, fmt.Errorf("read screens directory: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		dir := filepath.Join(screensDir, name)
		var files []string
		for _, kind := range []string{"route.tsx", "settings.tsx", "detailTab.tsx"} {
			if isRegularFile(filepath.Join(dir, kind)) {
				files = append(files, path.Join("web/src/screens", name, kind))
				if kind == "settings.tsx" {
					layout.SettingsTargets = append(layout.SettingsTargets, name)
				} else if kind == "detailTab.tsx" {
					layout.DetailTargets = append(layout.DetailTargets, name)
				}
			}
		}
		if len(files) > 0 {
			layout.EntryFiles[name] = files
		}
	}
	slices.Sort(layout.SettingsTargets)
	slices.Sort(layout.DetailTargets)
	return layout, nil
}

func loadAndValidateOwners(root string, layout targetLayout) (map[string][]string, error) {
	diskSpecs, err := listDiskE2ESpecs(root)
	if err != nil {
		return nil, err
	}
	rawOwners, err := readOwnersJSON(filepath.Join(root, "web", "e2e", "owners.json"))
	if err != nil {
		return nil, err
	}
	if err := validateOwnerEntries(diskSpecs, rawOwners, layout.EntryFiles); err != nil {
		return nil, err
	}
	return rawOwners, nil
}

func listDiskE2ESpecs(root string) (map[string]bool, error) {
	e2eDir := filepath.Join(root, "web", "e2e")
	entries, err := os.ReadDir(e2eDir)
	if err != nil {
		return nil, fmt.Errorf("read web/e2e directory: %w", err)
	}
	specs := make(map[string]bool)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".spec.ts") {
			continue
		}
		if isRegularFile(filepath.Join(e2eDir, name)) {
			specs[name] = true
		}
	}
	return specs, nil
}

func readOwnersJSON(ownersPath string) (map[string][]string, error) {
	data, err := os.ReadFile(ownersPath)
	if err != nil {
		return nil, fmt.Errorf("read web/e2e/owners.json: %w", err)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("web/e2e/owners.json must be a JSON object mapping spec filename to target array")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	var owners map[string][]string
	if err := dec.Decode(&owners); err != nil {
		return nil, fmt.Errorf("decode web/e2e/owners.json: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("web/e2e/owners.json must contain exactly one JSON object")
	}
	if owners == nil {
		return nil, errors.New("web/e2e/owners.json must not be null")
	}
	return owners, nil
}

func validateOwnerEntries(diskSpecs map[string]bool, owners map[string][]string, validTargets map[string][]string) error {
	var missing []string
	for spec := range diskSpecs {
		if _, ok := owners[spec]; !ok {
			missing = append(missing, spec)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("web/e2e/owners.json missing spec entries: %s", strings.Join(missing, ", "))
	}
	ownerKeys := make([]string, 0, len(owners))
	for spec := range owners {
		ownerKeys = append(ownerKeys, spec)
	}
	slices.Sort(ownerKeys)
	var stale []string
	for _, spec := range ownerKeys {
		if !diskSpecs[spec] {
			stale = append(stale, spec)
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("web/e2e/owners.json references absent spec files: %s", strings.Join(stale, ", "))
	}
	for _, spec := range ownerKeys {
		if err := validateOwnerTargetList(spec, owners[spec], validTargets); err != nil {
			return err
		}
	}
	return nil
}

func validateOwnerTargetList(spec string, targets []string, validTargets map[string][]string) error {
	if len(targets) == 0 {
		return fmt.Errorf("web/e2e/owners.json: %s must list at least one target", spec)
	}
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		if seen[target] {
			return fmt.Errorf("web/e2e/owners.json: %s lists duplicate target %q", spec, target)
		}
		seen[target] = true
		if _, ok := validTargets[target]; !ok {
			return fmt.Errorf("web/e2e/owners.json: %s references unknown target %q", spec, target)
		}
	}
	return nil
}

func expandOwnerSpecs(owners map[string][]string, reachedTargets map[string]bool, directSpecs map[string]bool) []string {
	selected := make(map[string]bool, len(directSpecs))
	for spec := range directSpecs {
		selected[spec] = true
	}
	for spec, targets := range owners {
		for _, target := range targets {
			if reachedTargets[target] {
				selected[path.Join("web/e2e", spec)] = true
				break
			}
		}
	}
	out := make([]string, 0, len(selected))
	for spec := range selected {
		out = append(out, spec)
	}
	slices.Sort(out)
	return out
}

func isRegularFile(full string) bool {
	info, err := os.Stat(full)
	return err == nil && info.Mode().IsRegular()
}
