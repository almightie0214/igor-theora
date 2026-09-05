package crew

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const MaxSkillBodyBytes = 64 * 1024

type SkillID string

// SkillReference pins an opaque revision, never a mutable latest alias.
type SkillReference struct {
	ID       SkillID
	Revision string
}

// SkillMetadata is inert catalog data. Capabilities are requirements, not grants.
// BodyDigest pins exact UTF-8 bytes; Path is relative to the trusted repository.
type SkillMetadata struct {
	Reference            SkillReference
	Description          string
	Triggers             []string
	RequiredCapabilities []Capability
	Path                 string
	BodyDigest           Digest
}

// SkillReferences contains the applicable scopes selected by the trusted caller.
// Resolution orders Common, Role, Agent, Project, preserving order within each.
// Repeated exact references collapse at their first position; revisions conflict.
type SkillReferences struct {
	Common  []SkillReference
	Role    []SkillReference
	Agent   []SkillReference
	Project []SkillReference
}

type SkillBody struct {
	Reference  SkillReference
	Repository string
	Path       string
	Content    string
	Digest     Digest
}

type SkillResolution struct {
	Catalog []SkillMetadata
	Bodies  []SkillBody
}

// ResolveSkills returns detached metadata and only explicitly selected bodies.
// Selection cannot add to the applicable catalog. No scripts/resources execute,
// no instructions are interpreted, and no Tool Authority is accepted or returned.
// Any failure returns no partial result. Retain exact results for later snapshots.
func ResolveSkills(repository string, catalog []SkillMetadata, refs SkillReferences, selected []SkillReference) (SkillResolution, error) {
	index, err := indexSkills(catalog)
	if err != nil {
		return SkillResolution{}, err
	}
	metadata, err := resolveSkillReferences(index, refs)
	if err != nil {
		return SkillResolution{}, err
	}
	bodies, err := loadSkillBodies(repository, metadata, selected)
	if err != nil {
		return SkillResolution{}, err
	}
	return SkillResolution{Catalog: metadata, Bodies: bodies}, nil
}

func indexSkills(catalog []SkillMetadata) (map[SkillReference]SkillMetadata, error) {
	index := make(map[SkillReference]SkillMetadata, len(catalog))
	for _, m := range catalog {
		if err := validateSkillMetadata(m); err != nil {
			return nil, err
		}
		if _, exists := index[m.Reference]; exists {
			return nil, fmt.Errorf("duplicate skill reference %+v", m.Reference)
		}
		m.Triggers = append([]string(nil), m.Triggers...)
		m.RequiredCapabilities = append([]Capability(nil), m.RequiredCapabilities...)
		index[m.Reference] = m
	}
	return index, nil
}

func validateSkillMetadata(m SkillMetadata) error {
	if err := addIdentity(map[SkillID]bool{}, m.Reference.ID, true, "skill"); err != nil {
		return err
	}
	if err := addIdentity(map[string]bool{}, m.Reference.Revision, true, "skill revision"); err != nil {
		return err
	}
	if !utf8.ValidString(m.Description) || strings.TrimSpace(m.Description) == "" {
		return fmt.Errorf("invalid skill description for %q", m.Reference.ID)
	}
	for _, trigger := range m.Triggers {
		if !utf8.ValidString(trigger) || strings.TrimSpace(trigger) == "" {
			return fmt.Errorf("invalid skill trigger for %q", m.Reference.ID)
		}
	}
	caps := make(map[Capability]bool)
	for _, capability := range m.RequiredCapabilities {
		if err := addIdentity(caps, capability, true, "skill capability"); err != nil {
			return err
		}
	}
	return validateSkillPath(m.Path)
}

func validateSkillPath(path string) error {
	// Portable slash-relative paths avoid drive, UNC and alternate-stream ambiguity.
	if !utf8.ValidString(path) || strings.ContainsAny(path, "\\:\x00") || !filepath.IsLocal(path) {
		return fmt.Errorf("invalid skill path %q", path)
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("invalid skill path %q", path)
		}
	}
	return nil
}

func resolveSkillReferences(index map[SkillReference]SkillMetadata, refs SkillReferences) ([]SkillMetadata, error) {
	result := make([]SkillMetadata, 0)
	seen := make(map[SkillID]SkillReference)
	for _, scope := range [][]SkillReference{refs.Common, refs.Role, refs.Agent, refs.Project} {
		for _, ref := range scope {
			m, ok := index[ref]
			if !ok {
				return nil, fmt.Errorf("missing skill reference %+v", ref)
			}
			if previous, exists := seen[ref.ID]; exists {
				if previous != ref {
					return nil, fmt.Errorf("conflicting skill revisions for %q: %q and %q", ref.ID, previous.Revision, ref.Revision)
				}
				continue
			}
			seen[ref.ID] = ref
			result = append(result, m)
		}
	}
	return result, nil
}

func loadSkillBodies(repository string, metadata []SkillMetadata, selected []SkillReference) ([]SkillBody, error) {
	allowed := make(map[SkillReference]bool, len(metadata))
	for _, m := range metadata {
		allowed[m.Reference] = true
	}
	wanted := make(map[SkillReference]bool, len(selected))
	for _, ref := range selected {
		if !allowed[ref] {
			return nil, fmt.Errorf("skill selection outside catalog: %+v", ref)
		}
		wanted[ref] = true
	}
	bodies := make([]SkillBody, 0, len(wanted))
	if len(wanted) == 0 {
		return bodies, nil
	}
	absolute, err := filepath.Abs(repository)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("skill repository: %w", err)
	}
	defer root.Close()
	for _, m := range metadata {
		if !wanted[m.Reference] {
			continue
		}
		content, err := readBoundedText(root, m.Path, MaxSkillBodyBytes)
		if err != nil {
			return nil, fmt.Errorf("skill %+v: %w", m.Reference, err)
		}
		digest := sha256.Sum256(content)
		if digest != m.BodyDigest {
			return nil, fmt.Errorf("skill %+v: body digest mismatch", m.Reference)
		}
		bodies = append(bodies, SkillBody{m.Reference, absolute, m.Path, string(content), digest})
	}
	return bodies, nil
}
