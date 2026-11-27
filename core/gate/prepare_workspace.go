package gate

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const prepareWorkspaceManifestFile = "workspaces.json"

type (
	prepareWorkspaceLink struct {
		LinkRel   string `json:"link_rel"`
		TargetRel string `json:"target_rel"`
		IsDir     bool   `json:"is_dir"`
	}
	prepareWorkspaceOutput struct {
		Links       []prepareWorkspaceLink `json:"links,omitempty"`
		Materialize []string               `json:"materialize,omitempty"`
	}
	prepareManifest struct {
		Outputs map[string]prepareWorkspaceOutput `json:"outputs,omitempty"`
	}
	internalAbsDirLink struct{ linkRel, targetInsideRel string }
	pendingOverlayLink struct{ relInside, srcPath, dstPath string }
	pkgJSONDeps        struct {
		Name                 string            `json:"name"`
		Dependencies         map[string]string `json:"dependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	overlayMountSpec struct {
		cacheOut, realCacheOut, dstRoot, out string
		wsByRel                              map[string]prepareWorkspaceLink
		matSet, ancestors                    map[string]bool
	}
)

func archiveOnePreparedOutput(absDir, cacheDir, out, src string, manifest *prepareManifest) error {
	wsLinks, internalAbs, err := extractOutputWorkspaceLinks(absDir, src)
	if err != nil {
		return fmt.Errorf("extract prepare workspace links for %q: %w", out, err)
	}
	var materialize []string
	if len(wsLinks) > 0 {
		materialize = computeMaterializedPackages(absDir, src, wsLinks)
	}
	dst := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := fileio.Rename(src, dst); err != nil {
		return fmt.Errorf("store prepare output %q: %w", out, err)
	}
	if err := retargetInternalOutputLinks(dst, internalAbs); err != nil {
		return fmt.Errorf("retarget prepare output %q links: %w", out, err)
	}
	if len(wsLinks) > 0 {
		if manifest.Outputs == nil {
			manifest.Outputs = make(map[string]prepareWorkspaceOutput)
		}
		manifest.Outputs[out] = prepareWorkspaceOutput{Links: wsLinks, Materialize: materialize}
	}
	return nil
}

func mountOnePreparedOutput(state *prepareState, cacheDir, out string, wsOut prepareWorkspaceOutput) error {
	if len(wsOut.Links) > 0 {
		return mountPreparedOverlay(state, cacheDir, out, wsOut)
	}
	link, err := verifyWorktreeParent(state.absDir, out)
	if err != nil {
		return err
	}
	if err := fileio.LinkDir(filepath.Join(cacheDir, "out", filepath.FromSlash(out)), link); err != nil {
		return fmt.Errorf("link prepare output %q: %w", out, err)
	}
	state.linked = append(state.linked, out)
	return nil
}

func extractOutputWorkspaceLinks(absDir, outputSrc string) ([]prepareWorkspaceLink, []internalAbsDirLink, error) {
	realWorktree, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve worktree root: %w", err)
	}
	realOutput, err := filepath.EvalSymlinks(outputSrc)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve prepare output %q: %w", outputSrc, err)
	}
	var wsLinks []prepareWorkspaceLink
	var internalAbs []internalAbsDirLink
	if err := scanOutputLinks(realWorktree, realOutput, outputSrc, "", &wsLinks, &internalAbs); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(wsLinks, func(a, b prepareWorkspaceLink) int { return cmp.Compare(a.LinkRel, b.LinkRel) })
	// Unlink only after the full walk finishes so chained links (for example .bin -> ../ws/cli) still resolve.
	for _, wl := range wsLinks {
		full := filepath.Join(outputSrc, filepath.FromSlash(wl.LinkRel))
		if wl.IsDir {
			if err := fileio.UnlinkDir(full); err != nil {
				return nil, nil, fmt.Errorf("unlink workspace dir %q: %w", wl.LinkRel, err)
			}
		} else if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("unlink workspace file %q: %w", wl.LinkRel, err)
		}
	}
	return wsLinks, internalAbs, nil
}

func scanOutputLinks(realWorktree, realOutput, curDir, curRel string, wsLinks *[]prepareWorkspaceLink, internalAbs *[]internalAbsDirLink) error {
	entries, err := os.ReadDir(curDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.EqualFold(name, ".git") || strings.EqualFold(name, ".theora") {
			continue
		}
		full, relInside := filepath.Join(curDir, name), path.Join(curRel, name)
		if isPrepareLinkEntry(full, entry.Type()) {
			classifyOutputLink(realWorktree, realOutput, full, relInside, wsLinks, internalAbs)
		} else if entry.IsDir() {
			if err := scanOutputLinks(realWorktree, realOutput, full, relInside, wsLinks, internalAbs); err != nil {
				return err
			}
		}
	}
	return nil
}

func isPrepareLinkEntry(full string, mode fs.FileMode) bool {
	if mode&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return true
	}
	ok, err := fileio.IsDirLink(full)
	return err == nil && ok
}

func classifyOutputLink(realWorktree, realOutput, full, relInside string, wsLinks *[]prepareWorkspaceLink, internalAbs *[]internalAbsDirLink) {
	rawTarget, err := os.Readlink(full)
	if err != nil {
		return
	}
	resolved := rawTarget
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(full), resolved)
	}
	eval, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return
	}
	info, err := os.Stat(eval)
	if err != nil {
		return
	}
	if insideRel, ok := relWithinDir(realOutput, eval); ok {
		if info.IsDir() && filepath.IsAbs(rawTarget) && insideRel != "." {
			*internalAbs = append(*internalAbs, internalAbsDirLink{linkRel: relInside, targetInsideRel: insideRel})
		}
	} else if targetRel, ok := relWithinDir(realWorktree, eval); ok && targetRel != "." {
		if _, vErr := cleanPreparePaths([]string{targetRel}); vErr == nil {
			*wsLinks = append(*wsLinks, prepareWorkspaceLink{LinkRel: relInside, TargetRel: targetRel, IsDir: info.IsDir()})
		}
	}
}

// computeMaterializedPackages returns sorted top-level installed package paths in outputSrc in the
// reverse dependency closure (dependencies, peerDependencies, optionalDependencies in package.json)
// of any workspace package. Unrelated packages remain directory links into the shared cache.
func computeMaterializedPackages(absDir, outputSrc string, wsLinks []prepareWorkspaceLink) []string {
	wsNames, pkgRels := collectWorkspacePkgNames(absDir, wsLinks), listTopLevelPackages(outputSrc)
	if len(wsNames) == 0 || len(pkgRels) == 0 {
		return nil
	}
	dependents, aliases := make(map[string][]string), make(map[string][]string, len(pkgRels))
	for _, rel := range pkgRels {
		name, deps := collectPackageDeclaredDeps(filepath.Join(outputSrc, filepath.FromSlash(rel)))
		aliases[rel] = []string{rel}
		if name != "" && name != rel {
			aliases[rel] = append(aliases[rel], name)
		}
		for dep := range deps {
			dependents[dep] = append(dependents[dep], rel)
		}
	}
	return reverseDepClosure(wsNames, dependents, aliases)
}

func collectWorkspacePkgNames(absDir string, wsLinks []prepareWorkspaceLink) []string {
	seen := make(map[string]bool)
	for _, wl := range wsLinks {
		if !wl.IsDir || wl.LinkRel == ".bin" || strings.HasPrefix(wl.LinkRel, ".bin/") {
			continue
		}
		if name := pkgNameFromLinkRel(wl.LinkRel); name != "" {
			seen[name] = true
		}
		if pkg, ok := readPkgJSONDeps(filepath.Join(absDir, filepath.FromSlash(wl.TargetRel), "package.json")); ok && pkg.Name != "" {
			seen[pkg.Name] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

func pkgNameFromLinkRel(rel string) string {
	if idx := strings.LastIndex(rel, "/node_modules/"); idx >= 0 {
		rel = rel[idx+len("/node_modules/"):]
	}
	parts := strings.Split(rel, "/")
	if len(parts) == 1 && parts[0] != "" && !strings.HasPrefix(parts[0], ".") {
		return parts[0]
	}
	if len(parts) == 2 && strings.HasPrefix(parts[0], "@") && parts[1] != "" {
		return parts[0] + "/" + parts[1]
	}
	return ""
}

func listTopLevelPackages(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !entry.IsDir() || isPrepareLinkEntry(filepath.Join(dir, name), entry.Type()) {
			continue
		}
		if !strings.HasPrefix(name, "@") {
			out = append(out, name)
			continue
		}
		subEntries, _ := os.ReadDir(filepath.Join(dir, name))
		for _, sub := range subEntries {
			if subName := sub.Name(); !strings.HasPrefix(subName, ".") && sub.IsDir() && !isPrepareLinkEntry(filepath.Join(dir, name, subName), sub.Type()) {
				out = append(out, name+"/"+subName)
			}
		}
	}
	sort.Strings(out)
	return out
}

func collectPackageDeclaredDeps(pkgDir string) (string, map[string]bool) {
	deps := make(map[string]bool)
	add := func(p pkgJSONDeps) {
		for _, m := range []map[string]string{p.Dependencies, p.PeerDependencies, p.OptionalDependencies} {
			for dep := range m {
				deps[dep] = true
			}
		}
	}
	pkg, ok := readPkgJSONDeps(filepath.Join(pkgDir, "package.json"))
	if ok {
		add(pkg)
	}
	nestedNM := filepath.Join(pkgDir, "node_modules")
	for _, rel := range listTopLevelPackages(nestedNM) {
		if nested, nOk := readPkgJSONDeps(filepath.Join(nestedNM, filepath.FromSlash(rel), "package.json")); nOk {
			add(nested)
		}
	}
	delete(deps, "")
	return pkg.Name, deps
}

func readPkgJSONDeps(file string) (pkgJSONDeps, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return pkgJSONDeps{}, false
	}
	var pkg pkgJSONDeps
	return pkg, json.Unmarshal(data, &pkg) == nil
}

func reverseDepClosure(seeds []string, dependents, aliases map[string][]string) []string {
	visited, seenNames, queue := make(map[string]bool), make(map[string]bool, len(seeds)), slices.Clone(seeds)
	for _, s := range seeds {
		seenNames[s] = true
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, pkgRel := range dependents[cur] {
			if visited[pkgRel] {
				continue
			}
			visited[pkgRel] = true
			for _, alias := range aliases[pkgRel] {
				if !seenNames[alias] {
					seenNames[alias], queue = true, append(queue, alias)
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(visited))
}

func retargetInternalOutputLinks(dstDir string, links []internalAbsDirLink) error {
	for _, l := range links {
		linkPath := filepath.Join(dstDir, filepath.FromSlash(l.linkRel))
		if err := fileio.UnlinkDir(linkPath); err != nil {
			return err
		}
		if err := fileio.LinkDir(filepath.Join(dstDir, filepath.FromSlash(l.targetInsideRel)), linkPath); err != nil {
			return err
		}
	}
	return nil
}

func relWithinDir(base, target string) (string, bool) {
	rel, err := filepath.Rel(base, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return path.Clean(filepath.ToSlash(rel)), true
}

func writePrepareManifest(cacheDir string, m prepareManifest) error {
	if len(m.Outputs) == 0 {
		return nil
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return fileio.WriteFile(filepath.Join(cacheDir, prepareWorkspaceManifestFile), data, 0600)
}

func loadPrepareManifest(cacheDir string) (prepareManifest, error) {
	data, err := os.ReadFile(filepath.Join(cacheDir, prepareWorkspaceManifestFile))
	if errors.Is(err, os.ErrNotExist) {
		return prepareManifest{}, nil
	}
	if err != nil {
		return prepareManifest{}, err
	}
	var m prepareManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return prepareManifest{}, fmt.Errorf("decode prepare workspace manifest: %w", err)
	}
	for out, wsOut := range m.Outputs {
		var rels []string
		for _, wl := range wsOut.Links {
			rels = append(rels, wl.LinkRel, wl.TargetRel)
		}
		if rels = append(rels, wsOut.Materialize...); len(rels) > 0 {
			if _, err := cleanPreparePaths(rels); err != nil {
				return prepareManifest{}, fmt.Errorf("prepare manifest %q: %w", out, err)
			}
		}
	}
	return m, nil
}

func prepareManifestValid(cacheDir string) bool {
	_, err := loadPrepareManifest(cacheDir)
	return err == nil
}

// mountPreparedOverlay builds a shallow directory-link overlay for outputs with workspace links:
// unrelated installed packages are directory-linked directly to the shared cache, while packages
// in the declared workspace reverse dependency closure are hardlinked (or copied on fallback) into
// the checkout so their module resolution finds the current checkout's workspace packages.
func mountPreparedOverlay(state *prepareState, cacheDir, out string, wsOut prepareWorkspaceOutput) error {
	dstRoot, err := verifyWorktreeParent(state.absDir, out)
	if err != nil {
		return err
	}
	cacheOut := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
	realCacheOut, err := filepath.EvalSymlinks(cacheOut)
	if err != nil {
		return fmt.Errorf("resolve prepared archive %q: %w", out, err)
	}
	if err := os.MkdirAll(dstRoot, 0755); err != nil {
		return fmt.Errorf("create prepare overlay %q: %w", out, err)
	}
	state.overlays = append(state.overlays, out)
	var internalLinks []pendingOverlayLink
	spec := buildOverlayMountSpec(cacheOut, realCacheOut, dstRoot, out, wsOut)
	if err := mountOverlayDir(state, spec, "", false, &internalLinks); err != nil {
		return err
	}
	if err := mountOverlayWorkspaceLinks(state, out, wsOut.Links); err != nil {
		return err
	}
	return mountOverlayInternalLinks(state, realCacheOut, dstRoot, out, internalLinks)
}

func buildOverlayMountSpec(cacheOut, realCacheOut, dstRoot, out string, wsOut prepareWorkspaceOutput) overlayMountSpec {
	spec := overlayMountSpec{
		cacheOut: cacheOut, realCacheOut: realCacheOut, dstRoot: dstRoot, out: out,
		wsByRel: make(map[string]prepareWorkspaceLink, len(wsOut.Links)),
		matSet:  make(map[string]bool, len(wsOut.Materialize)), ancestors: make(map[string]bool),
	}
	mark := func(rel string) {
		for dir := path.Dir(rel); dir != "." && dir != "" && dir != "/"; dir = path.Dir(dir) {
			spec.ancestors[dir] = true
		}
	}
	for _, wl := range wsOut.Links {
		spec.wsByRel[wl.LinkRel] = wl
		mark(wl.LinkRel)
	}
	for _, mat := range wsOut.Materialize {
		spec.matSet[mat] = true
		mark(mat)
	}
	return spec
}

func mountOverlayDir(state *prepareState, spec overlayMountSpec, curRel string, materializeAll bool, internalLinks *[]pendingOverlayLink) error {
	srcDir, dstDir := spec.cacheOut, spec.dstRoot
	if curRel != "" {
		sub := filepath.FromSlash(curRel)
		srcDir, dstDir = filepath.Join(srcDir, sub), filepath.Join(dstDir, sub)
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("read prepared archive %q: %w", curRel, err)
	}
	for _, entry := range entries {
		childInside := path.Join(curRel, entry.Name())
		if _, isWS := spec.wsByRel[childInside]; isWS {
			continue
		}
		srcPath, dstPath := filepath.Join(srcDir, entry.Name()), filepath.Join(dstDir, entry.Name())
		if isPrepareLinkEntry(srcPath, entry.Type()) {
			*internalLinks = append(*internalLinks, pendingOverlayLink{relInside: childInside, srcPath: srcPath, dstPath: dstPath})
		} else if entry.IsDir() {
			if err := mountOverlaySubdir(state, spec, childInside, srcPath, dstPath, materializeAll, internalLinks); err != nil {
				return err
			}
		} else if err := hardlinkOrCopyFile(srcPath, dstPath); err != nil {
			return err
		}
	}
	return nil
}

func mountOverlaySubdir(state *prepareState, spec overlayMountSpec, childInside, srcPath, dstPath string, materializeAll bool, internalLinks *[]pendingOverlayLink) error {
	if materializeAll || spec.matSet[childInside] || spec.ancestors[childInside] {
		if err := os.MkdirAll(dstPath, 0755); err != nil {
			return err
		}
		return mountOverlayDir(state, spec, childInside, materializeAll || spec.matSet[childInside], internalLinks)
	}
	if err := fileio.LinkDir(srcPath, dstPath); err != nil {
		return fmt.Errorf("link prepared dir %q: %w", childInside, err)
	}
	state.linked = append(state.linked, spec.out+"/"+childInside)
	return nil
}

func mountOverlayInternalLinks(state *prepareState, realCacheOut, dstRoot, out string, links []pendingOverlayLink) error {
	for _, l := range links {
		rel := out + "/" + l.relInside
		rawTarget, err := os.Readlink(l.srcPath)
		if err != nil {
			return err
		}
		if st, statErr := os.Stat(l.srcPath); statErr == nil && st.IsDir() {
			if err := fileio.LinkDir(resolveOverlayInternalTarget(realCacheOut, dstRoot, l.srcPath, rawTarget), l.dstPath); err != nil {
				return err
			}
			state.linked = append(state.linked, rel)
			continue
		}
		if err := mountFileLink(state, rel, l.srcPath, l.dstPath, true); err != nil {
			return err
		}
	}
	return nil
}

func resolveOverlayInternalTarget(realCacheOut, dstRoot, srcPath, rawTarget string) string {
	resolved := rawTarget
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(srcPath), resolved)
	}
	eval, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return resolved
	}
	if insideRel, ok := relWithinDir(realCacheOut, eval); ok {
		if insideRel == "." {
			return dstRoot
		}
		return filepath.Join(dstRoot, filepath.FromSlash(insideRel))
	}
	return eval
}

func mountOverlayWorkspaceLinks(state *prepareState, out string, wsLinks []prepareWorkspaceLink) error {
	for _, wl := range wsLinks {
		target, err := verifyWorktreeParent(state.absDir, wl.TargetRel)
		if err != nil {
			return err
		}
		info, err := os.Lstat(target)
		if err != nil {
			return fmt.Errorf("workspace target %q for %q: %w", wl.TargetRel, out+"/"+wl.LinkRel, err)
		}
		if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return fmt.Errorf("workspace target %q must not be a link", wl.TargetRel)
		}
		rel := out + "/" + wl.LinkRel
		dstPath := filepath.Join(state.absDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
			return err
		}
		if wl.IsDir {
			if err := fileio.LinkDir(target, dstPath); err != nil {
				return fmt.Errorf("link workspace %q -> %q: %w", rel, wl.TargetRel, err)
			}
			state.linked = append(state.linked, rel)
		} else if err := mountFileLink(state, rel, target, dstPath, false); err != nil {
			return err
		}
	}
	return nil
}

func mountFileLink(state *prepareState, rel, srcOrTarget, dstPath string, readExistingLink bool) error {
	linkTarget := srcOrTarget
	if readExistingLink {
		raw, err := os.Readlink(srcOrTarget)
		if err != nil {
			return err
		}
		linkTarget = raw
	}
	if err := os.Symlink(linkTarget, dstPath); err == nil {
		state.linkedFiles = append(state.linkedFiles, rel)
		return nil
	}
	resolved := srcOrTarget
	if readExistingLink {
		if eval, err := filepath.EvalSymlinks(srcOrTarget); err == nil {
			resolved = eval
		}
	}
	return hardlinkOrCopyFile(resolved, dstPath)
}

func hardlinkOrCopyFile(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Close())
}

func removeWorktreeFileLink(absDir, rel string) error {
	dst, err := verifyWorktreeParent(absDir, rel)
	if err != nil {
		return err
	}
	if info, lErr := os.Lstat(dst); errors.Is(lErr, os.ErrNotExist) || (lErr == nil && info.Mode()&os.ModeSymlink == 0) {
		return nil
	} else if lErr != nil {
		return lErr
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// removeTreeNoFollow deletes a worktree directory tree without descending into any symlink or junction.
func removeTreeNoFollow(p string) error {
	if isLink, err := fileio.IsDirLink(p); err != nil {
		return err
	} else if isLink {
		return fileio.UnlinkDir(p)
	}
	info, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if err != nil {
			return err
		}
		return os.Remove(p)
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		firstErr = errors.Join(firstErr, removeTreeNoFollow(filepath.Join(p, entry.Name())))
	}
	if firstErr != nil {
		return firstErr
	}
	return os.Remove(p)
}
