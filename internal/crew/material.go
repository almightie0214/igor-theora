package crew

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"unicode/utf8"
)

// ProfileMaterial binds already resolved inert Skills and trusted Tool policy to
// a Profile in the enclosing Project revision. Only configuration writers publish it.
type ProfileMaterial struct {
	Profile     ProfileID
	Skills      SkillResolution
	ToolCatalog []ToolID
	Authority   ToolAuthority
	Scopes      ToolScopes
}

func validateMaterials(materials []ProfileMaterial, registry Registry) error {
	profiles := make(map[ProfileID]AgentProfile)
	for _, p := range registry.Profiles {
		profiles[p.ID] = p
	}
	seen := make(map[ProfileID]bool)
	for _, m := range materials {
		if err := addIdentity(seen, m.Profile, true, "material profile"); err != nil {
			return err
		}
		p, ok := profiles[m.Profile]
		if !ok {
			return fmt.Errorf("unknown material profile %q", m.Profile)
		}
		if err := validateStoredSkills(m.Skills); err != nil {
			return err
		}
		if _, err := ResolveEffectiveTools(p.Role, m.ToolCatalog, m.Authority, m.Scopes); err != nil {
			return err
		}
	}
	return nil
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

func canonicalMaterials(ms []ProfileMaterial) []ProfileMaterial {
	ms = append([]ProfileMaterial(nil), ms...)
	for i := range ms {
		m := &ms[i]
		m.Skills.Catalog = append([]SkillMetadata{}, m.Skills.Catalog...)
		for j := range m.Skills.Catalog {
			s := &m.Skills.Catalog[j]
			s.Triggers = append([]string{}, s.Triggers...)
			s.RequiredCapabilities = canonicalCapabilities(s.RequiredCapabilities)
		}
		bodies := make([]SkillBody, 0, len(m.Skills.Bodies))
		for _, s := range m.Skills.Catalog {
			for _, b := range m.Skills.Bodies {
				if b.Reference == s.Reference {
					bodies = append(bodies, b)
				}
			}
		}
		m.Skills.Bodies = bodies
		m.ToolCatalog = canonicalToolIDs(m.ToolCatalog)
		a, s := &m.Authority, &m.Scopes
		for _, list := range []*[]ToolID{&a.Common, &a.Role, &a.Agent, &a.Deny, &s.Project, &s.RoomVisibility, &s.Origin, &s.ActiveCapabilities, &s.Deny} {
			*list = canonicalToolIDs(*list)
		}
	}
	slices.SortFunc(ms, func(a, b ProfileMaterial) int { return cmp.Compare(a.Profile, b.Profile) })
	return ms
}
