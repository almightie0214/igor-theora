package main

import (
	"os"
	"path"
	"slices"
	"strings"
)

type changedInput struct {
	Modified []string
	Deleted  []string
	Units    []string
}

type triagedInput struct {
	FullReason   string
	ForcedSpecs  map[string]bool
	ChangedFiles []string
	ModifiedSet  map[string]bool
	DeletedSet   map[string]bool
}

var commonFullTriggerFiles = map[string]bool{
	"theora.gate.json":      true,
	"theora.check.json":     true,
	"go.mod":                true,
	"go.sum":                true,
	"web/package.json":      true,
	"web/package-lock.json": true,
	"web/vite.config.ts":    true,
	"web/tsconfig.json":     true,
	"web/index.html":        true,
	"web/fixture-proxy.ts":  true,
}

var e2eFullTriggerFiles = map[string]bool{
	"web/playwright.config.ts": true,
	"web/e2e/owners.json":      true,
	"web/e2e/global-setup.ts":  true,
	"web/e2e/chromium.ts":      true,
}

func readChangedFile(filePath string) (changedInput, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return changedInput{}, err
	}
	return parseChangedInput(string(data)), nil
}

func parseChangedInput(text string) changedInput {
	var in changedInput
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if len(raw) < 3 || (raw[1] != '\t' && raw[1] != ' ') {
			continue
		}
		op := raw[0]
		value := strings.TrimSpace(raw[2:])
		if value == "" {
			continue
		}
		switch op {
		case 'M':
			if cleaned := cleanRepoPath(value); cleaned != "" {
				in.Modified = append(in.Modified, cleaned)
			}
		case 'D':
			if cleaned := cleanRepoPath(value); cleaned != "" {
				in.Deleted = append(in.Deleted, cleaned)
			}
		case 'U':
			in.Units = append(in.Units, value)
		}
	}
	return in
}

func cleanRepoPath(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if s == "" {
		return ""
	}
	cleaned := strings.TrimPrefix(path.Clean(s), "./")
	if cleaned == "." || cleaned == "" {
		return ""
	}
	return strings.TrimPrefix(cleaned, "/")
}

func isIgnoredDocFile(rel string) bool {
	if rel == "roles" || strings.HasPrefix(rel, "roles/") {
		return false
	}
	return strings.HasSuffix(rel, ".md") || rel == "docs" || strings.HasPrefix(rel, "docs/")
}

// isIgnoredTestFile excludes Go tests, Node tests, and web/src test-only files
// matching web/eslint.config.js testOnlyFiles globs, while keeping web/e2e/**.
func isIgnoredTestFile(rel string) bool {
	if strings.HasPrefix(rel, "web/e2e/") {
		return false
	}
	if strings.HasSuffix(rel, "_test.go") || strings.HasSuffix(rel, ".test.mjs") {
		return true
	}
	if !strings.HasPrefix(rel, "web/src/") {
		return false
	}
	if rel == "web/src/test-setup.ts" {
		return true
	}
	base := path.Base(rel)
	return strings.Contains(base, ".test.") ||
		strings.Contains(base, "-fixture.") ||
		strings.Contains(base, "test-helpers") ||
		strings.HasPrefix(base, "test-harness") ||
		strings.HasPrefix(base, "testData")
}

func isCommonFullTrigger(rel string) bool {
	if commonFullTriggerFiles[rel] {
		return true
	}
	return strings.HasPrefix(rel, "web/public/") ||
		strings.HasPrefix(rel, "web/src/styles/") ||
		strings.HasPrefix(rel, "web/scripts/") ||
		strings.HasPrefix(rel, "cmd/e2eselect/")
}

func isE2EFullTrigger(rel string) bool {
	return e2eFullTriggerFiles[rel]
}

func isE2ESpecPath(rel string) bool {
	if !strings.HasPrefix(rel, "web/e2e/") {
		return false
	}
	base := strings.TrimPrefix(rel, "web/e2e/")
	return !strings.Contains(base, "/") && strings.HasSuffix(base, ".spec.ts") && base != ".spec.ts"
}

func resolveUnitSpec(unit string, owners map[string][]string) (specPath string, isSpec bool) {
	head := strings.TrimSpace(unit)
	if head == "" {
		return "", false
	}
	if before, _, ok := strings.Cut(head, " > "); ok {
		head = strings.TrimSpace(before)
	}
	if before, _, ok := strings.Cut(head, "::"); ok {
		head = strings.TrimSpace(before)
	}
	cleaned := cleanRepoPath(head)
	if cleaned == "" {
		return "", false
	}
	base := cleaned
	if strings.HasPrefix(cleaned, "web/e2e/") {
		base = strings.TrimPrefix(cleaned, "web/e2e/")
	}
	if strings.Contains(base, "/") || !strings.HasSuffix(base, ".spec.ts") || base == ".spec.ts" {
		return "", false
	}
	if _, exists := owners[base]; exists {
		return path.Join("web/e2e", base), true
	}
	// Deleted spec unit is recognized as a spec and dropped cleanly.
	return "", true
}

func triageInputs(in changedInput, uicheck bool, owners map[string][]string) triagedInput {
	out := triagedInput{
		ForcedSpecs: make(map[string]bool),
		ModifiedSet: make(map[string]bool),
		DeletedSet:  make(map[string]bool),
	}
	if reason := triageUnits(in.Units, uicheck, owners, out.ForcedSpecs); reason != "" {
		out.FullReason = reason
		return out
	}
	changedSet := make(map[string]bool)
	for _, entry := range []struct {
		files   []string
		deleted bool
	}{{in.Modified, false}, {in.Deleted, true}} {
		if reason := triageFileBatch(entry.files, entry.deleted, uicheck, owners, &out, changedSet); reason != "" {
			out.FullReason = reason
			return out
		}
	}
	out.ChangedFiles = make([]string, 0, len(changedSet))
	for f := range changedSet {
		out.ChangedFiles = append(out.ChangedFiles, f)
	}
	slices.Sort(out.ChangedFiles)
	return out
}

func triageUnits(units []string, uicheck bool, owners map[string][]string, forcedSpecs map[string]bool) string {
	for _, unit := range units {
		trimmed := strings.TrimSpace(unit)
		if trimmed == "" {
			continue
		}
		if uicheck {
			return "unresolved unit"
		}
		spec, isSpec := resolveUnitSpec(trimmed, owners)
		if !isSpec {
			return "unresolved unit: " + trimmed
		}
		if spec != "" {
			forcedSpecs[spec] = true
		}
	}
	return ""
}

func triageFileBatch(files []string, deleted, uicheck bool, owners map[string][]string, out *triagedInput, changedSet map[string]bool) string {
	for _, f := range files {
		if isIgnoredDocFile(f) || isIgnoredTestFile(f) {
			continue
		}
		if isCommonFullTrigger(f) || (!uicheck && isE2EFullTrigger(f)) {
			return f
		}
		if handleE2EPath(f, deleted, uicheck, owners, out.ForcedSpecs) {
			continue
		}
		changedSet[f] = true
		if deleted {
			out.DeletedSet[f] = true
		} else {
			out.ModifiedSet[f] = true
		}
	}
	return ""
}

func handleE2EPath(f string, deleted, uicheck bool, owners map[string][]string, forcedSpecs map[string]bool) bool {
	if !strings.HasPrefix(f, "web/e2e/") {
		return false
	}
	if uicheck {
		return true
	}
	if !isE2ESpecPath(f) {
		return false
	}
	if !deleted {
		base := strings.TrimPrefix(f, "web/e2e/")
		if _, exists := owners[base]; exists {
			forcedSpecs[f] = true
		}
	}
	return true
}
