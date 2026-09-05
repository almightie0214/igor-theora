package crew

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextDescriptorBoundary(t *testing.T) {
	repository := t.TempDir()
	root, err := os.OpenRoot(repository)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.Mkdir(filepath.Join(repository, "directory"), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := openTextFile(root, "directory")
	if f != nil {
		f.Close()
		t.Fatal("returned directory descriptor")
	}
	if !errors.Is(err, ErrNotRegularFile) {
		t.Fatalf("directory: %v", err)
	}
	if f, err := openTextFile(root, "missing"); f != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v, %v", f, err)
	}
}

func TestSkillExactSizeBoundary(t *testing.T) {
	repository := t.TempDir()
	body := strings.Repeat("x", MaxSkillBodyBytes)
	if err := os.WriteFile(filepath.Join(repository, "SKILL.md"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	ref := SkillReference{ID: "review", Revision: "v1"}
	digest := sha256.Sum256([]byte(body))
	catalog := []SkillMetadata{{Reference: ref, Description: "Review", Path: "SKILL.md", BodyDigest: digest}}
	got, err := ResolveSkills(repository, catalog, SkillReferences{Common: []SkillReference{ref}}, []SkillReference{ref})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Bodies) != 1 || got.Bodies[0].Content != body || got.Bodies[0].Digest != digest {
		t.Fatal("size-boundary bytes changed")
	}
}
