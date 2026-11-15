package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// AssetDigest identifies the exact files of a candidate or review snapshot.
func AssetDigest(files map[string][]byte) string { return assetDigest(files) }

// AssetNameValid applies the candidate name contract at the review boundary.
func AssetNameValid(name string) bool { return skillNameValid(name) }

func assetAlias(name string) bool {
	return name == "{assets}" || strings.HasPrefix(name, "{assets}/") || name == "{tools}" || strings.HasPrefix(name, "{tools}/")
}

func assetRelative(name, prefix string) (string, error) {
	rel := strings.TrimPrefix(name, prefix)
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" {
		return ".", nil
	}
	if strings.Contains(rel, "\\") {
		return "", pathDenial("invalid asset path")
	}
	if err := pathSyntax(rel); err != nil {
		return "", err
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "." || part == "" {
			return "", pathDenial("invalid asset path")
		}
	}
	return rel, nil
}

// The engine injects the author root or a fixed review snapshot, never a shared asset parent.
func assetPath(spec Spec, name string) (string, string, error) {
	if strings.HasPrefix(name, "{assets}") {
		if spec.Role != "implementer" && spec.Role != "reviewer" {
			return "", "", pathDenial("candidate access is unavailable for this role")
		}
		rel, err := assetRelative(name, "{assets}")
		if err == nil && assetStagePath(rel) {
			return "", "", pathDenial("candidate staging is unavailable")
		}
		return spec.AssetRoot, rel, err
	}
	rel, err := assetRelative(name, "{tools}")
	if err != nil || rel == "." {
		return "", rel, err
	}
	parts := strings.Split(rel, "/")
	if !skillNameValid(parts[0]) {
		return "", "", pathDenial("invalid tool name")
	}
	base, rest, err := toolAssetDir(spec, parts)
	return base, rest, err
}

func assetStageParent(parts []string) bool {
	if len(parts) != 2 && len(parts) != 3 {
		return false
	}
	kind := strings.TrimRight(parts[0], " .")
	return len(parts) == 2 && strings.EqualFold(kind, "tools") ||
		len(parts) == 3 && strings.EqualFold(kind, "skills")
}

func assetStagePath(rel string) bool {
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if assetStageParent(parts[:i]) && strings.HasPrefix(strings.ToLower(part), ".asset-") {
			return true
		}
	}
	return false
}

func toolAssetDir(spec Spec, parts []string) (string, string, error) {
	name := parts[0]
	own := filepath.Join(spec.AssetRoot, "tools", name)
	if spec.Role == "implementer" && spec.AssetRoot != "" {
		if err := InspectAssetPath(own); err != nil {
			return "", "", pathDenial(err.Error())
		}
		versions, err := assetVersions(own)
		if err != nil {
			return "", "", err
		}
		if len(parts) > 1 && slices.Contains(versions, parts[1]) {
			return filepath.Join(own, parts[1]), strings.Join(parts[2:], "/"), nil
		}
		if len(versions) == 1 {
			return filepath.Join(own, versions[0]), strings.Join(parts[1:], "/"), nil
		}
		if len(versions) > 1 {
			return "", "", errors.New("multiple tool candidates: select a digest")
		}
	}
	if spec.AssetHome == "" {
		return "", "", errors.New("asset home is unavailable")
	}
	return filepath.Join(spec.AssetHome, "tools", name), strings.Join(parts[1:], "/"), nil
}

func assetVersions(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var versions []string
	for _, entry := range entries {
		if entry.IsDir() && assetVersion(entry.Name()) {
			versions = append(versions, entry.Name())
		}
	}
	return versions, nil
}

func assetVersion(name string) bool {
	if len(name) != 64 {
		return false
	}
	for _, c := range name {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func checkedAsset(base, rel string) (*os.Root, string, error) {
	if base == "" || !filepath.IsAbs(base) {
		return nil, "", errors.New("asset root is unavailable")
	}
	if rel == "" {
		rel = "."
	}
	if err := InspectAssetPath(filepath.Join(base, filepath.FromSlash(rel))); err != nil {
		return nil, "", pathDenial(err.Error())
	}
	root, err := os.OpenRoot(base)
	return root, filepath.FromSlash(rel), err
}

func assetFileTool(spec Spec, args toolArguments, name string, budget int) (string, error) {
	if name != "read_file" && name != "list_dir" {
		return "", pathDenial("assets are read-only")
	}
	base, rel, err := assetPath(spec, args.Path)
	if err != nil {
		return "", err
	}
	if args.Path == "{tools}" || args.Path == "{tools}/" {
		if name != "list_dir" {
			return "", errors.New("tool list is a directory")
		}
		return listAssetTools(spec)
	}
	root, rel, err := checkedAsset(base, rel)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if name == "list_dir" {
		names, err := dirNames(root, rel, true)
		if err != nil {
			return "", err
		}
		filtered := names[:0]
		stageParent := strings.HasPrefix(args.Path, "{assets}/") && assetStageParent(strings.Split(filepath.ToSlash(rel), "/"))
		for _, n := range names {
			if !stageParent || !strings.HasPrefix(strings.ToLower(n), ".asset-") {
				filtered = append(filtered, listName(n))
			}
		}
		return strings.Join(filtered, "\n"), nil
	}
	data, err := readText(root, rel)
	if err != nil {
		return "", err
	}
	return numberedOutput(args.Path, string(data), args.Offset, args.Limit, budget)
}

func listAssetTools(spec Spec) (string, error) {
	var lines []string
	for _, source := range []struct{ base, label string }{{spec.AssetRoot, "candidate"}, {spec.AssetHome, "home"}} {
		if source.base == "" || source.label == "candidate" && spec.Role != "implementer" {
			continue
		}
		dir := filepath.Join(source.base, "tools")
		if err := InspectAssetPath(dir); err != nil {
			return "", pathDenial(err.Error())
		}
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		for _, entry := range entries {
			if !entry.IsDir() || !skillNameValid(entry.Name()) {
				continue
			}
			base := filepath.Join(dir, entry.Name())
			versions := []string{""}
			if source.label == "candidate" {
				versions, err = assetVersions(base)
				if err != nil {
					return "", err
				}
			}
			for _, version := range versions {
				line, err := assetToolLine(filepath.Join(base, version), entry.Name(), source.label, version)
				if err != nil {
					return "", err
				}
				lines = append(lines, line)
			}
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n"), nil
}

func assetToolLine(dir, name, source, version string) (string, error) {
	root, rel, err := checkedAsset(dir, "tool.json")
	if err != nil {
		return "", err
	}
	defer root.Close()
	data, err := root.ReadFile(rel)
	if err != nil {
		return "", err
	}
	var meta struct{ Name, Description string }
	if err := json.Unmarshal(data, &meta); err != nil || meta.Name != name || strings.TrimSpace(meta.Description) == "" || strings.ContainsAny(meta.Description, "\r\n\x00") {
		return "", fmt.Errorf("invalid tool metadata: %s", name)
	}
	if version != "" {
		source += ":" + version
	}
	return fmt.Sprintf("%s/ — %s — %s", name, meta.Description, source), nil
}

func expandAssetArg(spec Spec, arg string) (string, error) {
	if spec.Role != "implementer" && spec.Role != "checker" {
		return "", pathDenial("tool execution is unavailable for this role")
	}
	base, rel, err := assetPath(spec, arg)
	if err != nil {
		return "", err
	}
	if rel == "" || rel == "." {
		return "", fmt.Errorf("tool argument must name an existing file or directory")
	}
	root, rel, err := checkedAsset(base, rel)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if _, err := root.Stat(rel); err != nil {
		return "", err
	}
	return filepath.Join(base, rel), nil
}
