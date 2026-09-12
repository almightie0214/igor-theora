package crew

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"unicode/utf8"
)

// ToolPolicy belongs directly to an Agent. Skills and output belong to its Role.
// Only trusted Crew configuration writers publish these grants and ceilings.
type ToolPolicy struct {
	ToolCatalog []ToolID
	Authority   ToolAuthority
	Scopes      ToolScopes
}

func validateStoredSkills(s SkillResolution) error {
	index, err := indexSkills(s.Catalog)
	if err != nil {
		return err
	}
	refs := SkillReferences{}
	for _, m := range s.Catalog {
		refs.Common = append(refs.Common, m.Reference)
	}
	if _, err := resolveSkillReferences(index, refs); err != nil {
		return err
	}
	seen := make(map[SkillReference]bool)
	for _, b := range s.Bodies {
		m, ok := index[b.Reference]
		if !ok || seen[b.Reference] {
			return fmt.Errorf("invalid stored skill reference %+v", b.Reference)
		}
		seen[b.Reference] = true
		if !filepath.IsAbs(b.Repository) || !utf8.ValidString(b.Repository) || b.Path != m.Path {
			return fmt.Errorf("invalid stored skill provenance %+v", b.Reference)
		}
		if !utf8.ValidString(b.Content) || len(b.Content) > MaxSkillBodyBytes || sha256.Sum256([]byte(b.Content)) != b.Digest || b.Digest != m.BodyDigest {
			return fmt.Errorf("invalid stored skill body %+v", b.Reference)
		}
	}
	return nil
}

func canonicalToolIDs(ids []ToolID) []ToolID {
	ids = append([]ToolID{}, ids...)
	slices.Sort(ids)
	return slices.Compact(ids)
}

func canonicalSkills(skills SkillResolution) SkillResolution {
	skills.Catalog = append([]SkillMetadata{}, skills.Catalog...)
	for j := range skills.Catalog {
		s := &skills.Catalog[j]
		s.Triggers = append([]string{}, s.Triggers...)
		s.RequiredCapabilities = canonicalCapabilities(s.RequiredCapabilities)
	}
	bodies := make([]SkillBody, 0, len(skills.Bodies))
	for _, s := range skills.Catalog {
		for _, b := range skills.Bodies {
			if b.Reference == s.Reference {
				bodies = append(bodies, b)
			}
		}
	}
	skills.Bodies = bodies
	return skills
}

func canonicalToolPolicy(m ToolPolicy) ToolPolicy {
	m.ToolCatalog = canonicalToolIDs(m.ToolCatalog)
	a, s := &m.Authority, &m.Scopes
	for _, list := range []*[]ToolID{&a.Common, &a.Role, &a.Agent, &a.Deny, &s.Project, &s.RoomVisibility, &s.Origin, &s.ActiveCapabilities, &s.Deny} {
		*list = canonicalToolIDs(*list)
	}
	return m
}
