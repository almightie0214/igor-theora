package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/almightie0214/igor-theora/core/codex"
)

// ErrAssetDiffers marks an existing candidate whose files do not match the requested ones.
var ErrAssetDiffers = errors.New("asset content differs")

type assetFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type assetOps struct {
	write  func(*os.Root, string, []byte) error
	rename func(*os.Root, string, string) error
}

type assetInput struct {
	Role        string      `json:"role"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Body        string      `json:"body"`
	Files       []assetFile `json:"files"`
}

func assetSchemas() []codex.ToolSpec {
	return []codex.ToolSpec{
		toolSchema("save_skill", "Save a complete author-owned skill candidate, without publishing it.", "role name description body", map[string]any{"role": field("string"), "name": field("string"), "description": field("string"), "body": field("string")}),
		toolSchema("save_tool", "Save a complete author-owned development tool candidate, without publishing it.", "name description files", map[string]any{"name": field("string"), "description": field("string"), "files": array(object("path content", map[string]any{"path": field("string"), "content": field("string")}))}),
	}
}

func (l *loop) saveAsset(call codex.Item) (bool, string, error) {
	files, target, input, err := assetContents(l.spec, call)
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	if l.spec.Sink == nil {
		return false, "tool_error: candidate recording is unavailable", nil
	}
	digest := assetDigest(files)
	created, err := WriteAsset(l.spec.AssetRoot, target, digest, files, l.spec.assetOps)
	if err != nil {
		return false, "tool_error: " + err.Error(), nil
	}
	note := map[string]any{"asset_candidate": map[string]string{"owner": filepath.Base(l.spec.AssetRoot), "kind": strings.TrimPrefix(call.Name, "save_"), "role": input.Role, "name": input.Name, "digest": digest}}
	if err := l.emit(Note, note); err != nil {
		if created {
			file := filepath.Join(l.spec.AssetRoot, filepath.FromSlash(target), digest)
			if check := InspectAssetPath(file); check != nil {
				return false, "", errors.Join(err, check)
			}
			return false, "", errors.Join(err, os.RemoveAll(file))
		}
		return false, "", err
	}
	output := fmt.Sprintf("saved %s %s sha256:%s", call.Name, input.Name, digest)
	if call.Name == "save_skill" {
		output += "\n" + input.Body
	}
	return false, output, nil
}

func assetContents(spec Spec, call codex.Item) (map[string][]byte, string, assetInput, error) {
	input, raw, err := parseAssetInput(call)
	if err != nil {
		return nil, "", input, err
	}
	if call.Name == "save_skill" {
		return skillAsset(spec, input)
	}
	files, err := toolFiles(raw["files"], input)
	return files, path.Join("tools", input.Name), input, err
}

func parseAssetInput(call codex.Item) (assetInput, map[string]json.RawMessage, error) {
	var input assetInput
	if !utf8.ValidString(call.Arguments) {
		return input, nil, errors.New("arguments must be UTF-8")
	}
	var raw map[string]json.RawMessage
	if err := decodeArguments(call.Arguments, &raw); err != nil {
		return input, nil, err
	}
	required := []string{"name", "description", "files"}
	if call.Name == "save_skill" {
		required = []string{"role", "name", "description", "body"}
	}
	for key, value := range raw {
		if !slices.Contains(required, key) || string(value) == "null" {
			return input, nil, fmt.Errorf("invalid argument %q", key)
		}
	}
	for _, key := range required {
		if _, ok := raw[key]; !ok {
			return input, nil, fmt.Errorf("missing argument %q", key)
		}
	}
	if err := decodeArguments(call.Arguments, &input); err != nil {
		return input, nil, err
	}
	if !skillNameValid(input.Name) {
		return input, nil, errors.New("invalid skill name")
	}
	if n := utf8.RuneCountInString(input.Description); !utf8.ValidString(input.Description) || n < 1 || n > 200 || strings.ContainsAny(input.Description, "\r\n\x00") {
		return input, nil, errors.New("description must be one line of 1–200 characters")
	}
	return input, raw, nil
}

func skillAsset(spec Spec, input assetInput) (map[string][]byte, string, assetInput, error) {
	if !slices.Contains([]string{"implementer", "reviewer", "cause", "curator", "designer", "retro", "checker", "librarian"}, input.Role) {
		return nil, "", input, errors.New("unknown role")
	}
	if n := utf8.RuneCountInString(input.Body); !utf8.ValidString(input.Body) || n < 1 || n > 16000 || strings.ContainsRune(input.Body, 0) {
		return nil, "", input, errors.New("body must contain 1–16000 text characters")
	}
	data := []byte("---\ndescription: " + input.Description + "\n---\n" + input.Body)
	if err := skillConflict(spec, input, data); err != nil {
		return nil, "", input, err
	}
	return map[string][]byte{input.Name + ".md": data}, path.Join("skills", input.Role, input.Name), input, nil
}

func skillConflict(spec Spec, input assetInput, data []byte) error {
	base, _, _, err := spec.ContractPath(filepath.Join("roles", input.Role))
	if err != nil {
		return err
	}
	if base != "" {
		file := filepath.Join(base, "skills", input.Name+".md")
		if err := InspectAssetPath(file); err != nil {
			return err
		}
		if _, err := os.Lstat(file); err == nil {
			return errors.New("skill name conflicts with role contract")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if spec.AssetHome == "" || !filepath.IsAbs(spec.AssetHome) {
		return errors.New("asset home is unavailable")
	}
	file := filepath.Join(spec.AssetHome, "skills", input.Role, input.Name+".md")
	if err := InspectAssetPath(file); err != nil {
		return err
	}
	info, err := os.Lstat(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("home skill is not a regular file")
	}
	existing, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !bytes.Equal(existing, data) {
		return errors.New("skill name conflicts with home skill")
	}
	return nil
}

func toolFiles(raw json.RawMessage, input assetInput) (map[string][]byte, error) {
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) == 0 {
		return nil, errors.New("files must be a nonempty array")
	}
	files := make(map[string][]byte)
	folded := make(map[string]string)
	for i, entry := range entries {
		if err := assetEntry(entry); err != nil {
			return nil, err
		}
		file := input.Files[i]
		if err := assetFilePath(file.Path); err != nil {
			return nil, err
		}
		if !utf8.ValidString(file.Content) || strings.ContainsRune(file.Content, 0) {
			return nil, errors.New("file content must be UTF-8 text")
		}
		if err := checkAssetAlias(folded, file.Path); err != nil {
			return nil, err
		}
		folded[strings.ToLower(file.Path)] = file.Path
		files[file.Path] = []byte(file.Content)
	}
	var list []map[string]string
	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	slices.Sort(paths)
	for _, name := range paths {
		sum := sha256.Sum256(files[name])
		list = append(list, map[string]string{"path": name, "digest": hex.EncodeToString(sum[:])})
	}
	metadata, err := json.Marshal(map[string]any{"name": input.Name, "description": input.Description, "files": list})
	if err != nil {
		return nil, err
	}
	files["tool.json"] = metadata
	return files, nil
}

func checkAssetAlias(paths map[string]string, name string) error {
	key := strings.ToLower(name)
	for existing, original := range paths {
		if existing == key || strings.HasPrefix(existing, key+"/") || strings.HasPrefix(key, existing+"/") {
			return errors.New("duplicate or conflicting file path")
		}
		left, right := strings.Split(original, "/"), strings.Split(name, "/")
		for i := 0; i < len(left) && i < len(right); i++ {
			if !strings.EqualFold(left[i], right[i]) {
				break
			}
			if left[i] != right[i] {
				return errors.New("case-aliased directory")
			}
		}
	}
	return nil
}

func assetEntry(entry map[string]json.RawMessage) error {
	if len(entry) != 2 || entry["path"] == nil || entry["content"] == nil || string(entry["path"]) == "null" || string(entry["content"]) == "null" {
		return errors.New("each file needs path and content")
	}
	return nil
}

func assetFilePath(name string) error {
	if name == "" || !utf8.ValidString(name) || strings.ContainsAny(name, "\\:\x00<>\"|?*") || strings.ContainsFunc(name, func(r rune) bool { return r < 32 || r == 127 }) || path.Clean(name) != name || strings.HasPrefix(name, "/") {
		return errors.New("invalid file path")
	}
	for _, part := range strings.Split(name, "/") {
		fold := strings.ToLower(strings.TrimRight(part, " ."))
		if part == ".." || part != strings.TrimRight(part, " .") || fold == ".git" || fold == ".theora" || fold == "tool.json" || fold == "go.mod" {
			return errors.New("reserved file path")
		}
	}
	return nil
}

func assetDigest(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	slices.Sort(paths)
	h := sha256.New()
	var size [8]byte
	for _, name := range paths {
		binary.BigEndian.PutUint64(size[:], uint64(len(name)))
		h.Write(size[:])
		h.Write([]byte(name))
		binary.BigEndian.PutUint64(size[:], uint64(len(files[name])))
		h.Write(size[:])
		h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Refuse links and special files before opening either the home or candidate tree.
func InspectAssetPath(name string) error {
	if !filepath.IsAbs(name) {
		return errors.New("asset path must be absolute")
	}
	name = filepath.Clean(name)
	var parts []string
	for current := name; filepath.Dir(current) != current; current = filepath.Dir(current) {
		parts = append(parts, current)
	}
	for i := len(parts) - 1; i >= 0; i-- {
		info, err := os.Lstat(parts[i])
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !assetModeAllowed(info.Mode()) {
			return errors.New("asset path contains a link or special file")
		}
		if i != 0 && !info.IsDir() {
			return errors.New("asset parent is not a directory")
		}
	}
	return nil
}

func assetModeAllowed(mode os.FileMode) bool {
	return mode.IsRegular() || mode.Type() == os.ModeDir
}

// WriteAsset publishes the exact files under base/target/digest or reuses an identical digest.
func WriteAsset(base, target, digest string, files map[string][]byte, ops *assetOps) (bool, error) {
	if base == "" || !filepath.IsAbs(base) {
		return false, errors.New("asset root is unavailable")
	}
	dir := filepath.Join(base, filepath.FromSlash(target))
	if err := InspectAssetPath(dir); err != nil {
		return false, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return false, err
	}
	if err := InspectAssetPath(dir); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer root.Close()
	staging, err := os.MkdirTemp(dir, ".asset-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(staging)
	if err := InspectAssetPath(staging); err != nil {
		return false, err
	}
	if err := writeAssetFiles(staging, files, ops); err != nil {
		return false, err
	}
	if err := InspectAssetPath(dir); err != nil {
		return false, err
	}
	if _, err := root.Lstat(digest); err == nil {
		return false, MatchAsset(filepath.Join(dir, digest), files)
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := ops.publish(root, filepath.Base(staging), digest); err != nil {
		return false, fmt.Errorf("publish candidate: %w", err)
	}
	return true, nil
}

func (ops *assetOps) publish(root *os.Root, old, next string) error {
	if ops != nil && ops.rename != nil {
		return ops.rename(root, old, next)
	}
	return root.Rename(old, next)
}

// MatchAsset compares one candidate directory with the requested files.
func MatchAsset(dir string, files map[string][]byte) error {
	if err := InspectAssetPath(dir); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	seen := 0
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !assetModeAllowed(entry.Type()) {
			return errors.New("candidate contains a special file")
		}
		if entry.IsDir() {
			return nil
		}
		want, ok := files[name]
		if !ok {
			return fmt.Errorf("candidate contains an unexpected file: %w", ErrAssetDiffers)
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, want) {
			return fmt.Errorf("candidate content differs: %w", ErrAssetDiffers)
		}
		seen++
		return nil
	})
	if err != nil {
		return err
	}
	if seen != len(files) {
		return fmt.Errorf("candidate is incomplete: %w", ErrAssetDiffers)
	}
	return nil
}

func writeAssetFiles(staging string, files map[string][]byte, ops *assetOps) error {
	tmp, err := os.OpenRoot(staging)
	if err != nil {
		return err
	}
	defer tmp.Close()
	write := func(root *os.Root, name string, data []byte) error { return root.WriteFile(name, data, 0600) }
	if ops != nil && ops.write != nil {
		write = ops.write
	}
	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	slices.Sort(paths)
	for _, name := range paths {
		if err := tmp.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		if err := write(tmp, name, files[name]); err != nil {
			return err
		}
	}
	return tmp.Close()
}
