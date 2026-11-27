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
	"strings"

	"github.com/almightie0214/igor-theora/core/fileio"
)

const prepareWorkspaceManifestFile = "workspaces.json"

type prepareWorkspaceLink struct {
	LinkRel   string `json:"link_rel"`
	TargetRel string `json:"target_rel"`
	IsDir     bool   `json:"is_dir"`
}
type prepareWorkspaceOutput struct {
	Links       []prepareWorkspaceLink `json:"links,omitempty"`
	Materialize []string               `json:"materialize,omitempty"`
	ExpandDirs  []string               `json:"expand_dirs,omitempty"`
}
type prepareManifest struct {
	Outputs map[string]prepareWorkspaceOutput `json:"outputs,omitempty"`
}
type internalOutputLink struct {
	linkRel, targetInsideRel string
	isAbs, isDir             bool
}
type pendingOverlayLink struct{ relInside, srcPath, dstPath string }
type pkgJSONDeps struct {
	Name                 string            `json:"name"`
	Dependencies         map[string]string `json:"dependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}
type overlayMountSpec struct {
	cacheOut, realCacheOut, dstRoot, out string
	wsByRel                              map[string]prepareWorkspaceLink
	matSet, ancestors                    map[string]bool
}

func archiveOnePreparedOutput(absDir, cacheDir, out, src string, manifest *prepareManifest) error {
	wsLinks, internalLinks, err := extractOutputWorkspaceLinks(absDir, src)
	if err != nil {
		return fmt.Errorf("extract prepare workspace links for %q: %w", out, err)
	}
	var materialize, expandDirs []string
	if len(wsLinks) > 0 {
		materialize = computeMaterializedPackages(absDir, src, wsLinks)
		expandDirs = computeOverlayExpandDirs(src, internalLinks, materialize)
	}
	dst := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := fileio.Rename(src, dst); err != nil {
		return fmt.Errorf("store prepare output %q: %w", out, err)
	}
	if err := retargetInternalOutputLinks(dst, internalLinks); err != nil {
		return fmt.Errorf("retarget prepare output %q links: %w", out, err)
	}
	if len(wsLinks) > 0 {
		if manifest.Outputs == nil {
			manifest.Outputs = make(map[string]prepareWorkspaceOutput)
		}
		manifest.Outputs[out] = prepareWorkspaceOutput{Links: wsLinks, Materialize: materialize, ExpandDirs: expandDirs}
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

func extractOutputWorkspaceLinks(absDir, outputSrc string) ([]prepareWorkspaceLink, []internalOutputLink, error) {
	realWorktree, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve worktree root: %w", err)
	}
	realOutput, err := filepath.EvalSymlinks(outputSrc)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve prepare output %q: %w", outputSrc, err)
	}
	var wsLinks []prepareWorkspaceLink
	var internalLinks []internalOutputLink
	if err := scanOutputLinks(realWorktree, realOutput, outputSrc, "", &wsLinks, &internalLinks); err != nil {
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
	return wsLinks, internalLinks, nil
}

func scanOutputLinks(realWorktree, realOutput, curDir, curRel string, wsLinks *[]prepareWorkspaceLink, internalLinks *[]internalOutputLink) error {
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
			classifyOutputLink(realWorktree, realOutput, full, relInside, wsLinks, internalLinks)
		} else if entry.IsDir() {
			if err := scanOutputLinks(realWorktree, realOutput, full, relInside, wsLinks, internalLinks); err != nil {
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

func evalLinkTarget(linkPath, rawTarget string) (string, string, error) {
	resolved := rawTarget
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(linkPath), resolved)
	}
	eval, err := filepath.EvalSymlinks(resolved)
	return resolved, eval, err
}

func classifyOutputLink(realWorktree, realOutput, full, relInside string, wsLinks *[]prepareWorkspaceLink, internalLinks *[]internalOutputLink) {
	rawTarget, err := os.Readlink(full)
	if err != nil {
		return
	}
	_, eval, err := evalLinkTarget(full, rawTarget)
	if err != nil {
		return
	}
	info, err := os.Stat(eval)
	if err != nil {
		return
	}
	if insideRel, ok := relWithinDir(realOutput, eval); ok && insideRel != "." {
		*internalLinks = append(*internalLinks, internalOutputLink{linkRel: relInside, targetInsideRel: insideRel, isAbs: filepath.IsAbs(rawTarget), isDir: info.IsDir()})
	} else if targetRel, ok := relWithinDir(realWorktree, eval); ok && targetRel != "." {
		if _, vErr := cleanPreparePaths([]string{targetRel}); vErr == nil {
			*wsLinks = append(*wsLinks, prepareWorkspaceLink{LinkRel: relInside, TargetRel: targetRel, IsDir: info.IsDir()})
		}
	}
}

// computeMaterializedPackages returns sorted top-level installed package paths in outputSrc in the
// reverse dependency closure (dependencies, peerDependencies, optionalDependencies in package.json,
// including nested node_modules at arbitrary depth) of any workspace package.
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

// computeOverlayExpandDirs lists directories inside outputSrc that must be mounted as real overlay
// directories (not shared cache dir links) so internal links or .bin entry points into materialized
// packages resolve inside the current checkout instead of into the shared cache.
func computeOverlayExpandDirs(outputSrc string, internalLinks []internalOutputLink, materialize []string) []string {
	if len(materialize) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	for _, l := range internalLinks {
		dir := path.Dir(l.linkRel)
		if dir != "." && dir != "/" && slices.ContainsFunc(materialize, func(m string) bool { return l.targetInsideRel == m || strings.HasPrefix(l.targetInsideRel, m+"/") }) {
			seen[dir] = true
		}
	}
	if info, err := os.Lstat(filepath.Join(outputSrc, ".bin")); err == nil && info.IsDir() {
		seen[".bin"] = true
	}
	return slices.Sorted(maps.Keys(seen))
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
	slices.Sort(out)
	return out
}

func collectPackageDeclaredDeps(pkgDir string) (string, map[string]bool) {
	deps := make(map[string]bool)
	name := collectPkgDeps(pkgDir, deps)
	delete(deps, "")
	return name, deps
}

func collectPkgDeps(pkgDir string, deps map[string]bool) string {
	pkg, ok := readPkgJSONDeps(filepath.Join(pkgDir, "package.json"))
	if ok {
		for _, m := range []map[string]string{pkg.Dependencies, pkg.PeerDependencies, pkg.OptionalDependencies} {
			for dep := range m {
				deps[dep] = true
			}
		}
	}
	nmDir := filepath.Join(pkgDir, "node_modules")
	if info, err := os.Lstat(nmDir); err == nil && info.IsDir() && !isPrepareLinkEntry(nmDir, info.Mode()) {
		for _, rel := range listTopLevelPackages(nmDir) {
			collectPkgDeps(filepath.Join(nmDir, filepath.FromSlash(rel)), deps)
		}
	}
	return pkg.Name
}

func readPkgJSONDeps(file string) (pkgJSONDeps, bool) {
	data, err := os.ReadFile(file)
	var pkg pkgJSONDeps
	return pkg, err == nil && json.Unmarshal(data, &pkg) == nil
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

func retargetInternalOutputLinks(dstDir string, links []internalOutputLink) error {
	for _, l := range links {
		if !l.isAbs {
			continue
		}
		linkPath, target := filepath.Join(dstDir, filepath.FromSlash(l.linkRel)), filepath.Join(dstDir, filepath.FromSlash(l.targetInsideRel))
		if l.isDir {
			if err := fileio.UnlinkDir(linkPath); err != nil {
				return err
			}
			if err := fileio.LinkDir(target, linkPath); err != nil {
				return err
			}
		} else if err := os.Remove(linkPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		} else if err := os.Symlink(target, linkPath); err != nil {
			return err
		}
	}
	return nil
}

func relWithinDir(base, target string) (string, bool) {
	rel, err := filepath.Rel(base, target)
	return path.Clean(filepath.ToSlash(rel)), err == nil && filepath.IsLocal(rel)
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
		rels = append(append(rels, wsOut.Materialize...), wsOut.ExpandDirs...)
		if len(rels) > 0 {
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
	for _, dir := range wsOut.ExpandDirs {
		spec.ancestors[dir] = true
		mark(dir)
	}
	return spec
}

func mountOverlayDir(state *prepareState, spec overlayMountSpec, curRel string, materializeAll bool, internalLinks *[]pendingOverlayLink) error {
	sub := filepath.FromSlash(curRel)
	srcDir, dstDir := filepath.Join(spec.cacheOut, sub), filepath.Join(spec.dstRoot, sub)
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
		retargeted := resolveOverlayInternalTarget(realCacheOut, dstRoot, l.srcPath, rawTarget)
		if st, statErr := os.Stat(l.srcPath); statErr == nil && st.IsDir() {
			if err := fileio.LinkDir(retargeted, l.dstPath); err != nil {
				return err
			}
			state.linked = append(state.linked, rel)
			continue
		}
		linkTarget := rawTarget
		if filepath.IsAbs(rawTarget) {
			linkTarget = retargeted
		}
		if err := mountFileLink(state, rel, linkTarget, retargeted, l.dstPath); err != nil {
			return err
		}
	}
	return nil
}

func resolveOverlayInternalTarget(realCacheOut, dstRoot, srcPath, rawTarget string) string {
	resolved, eval, err := evalLinkTarget(srcPath, rawTarget)
	if err != nil {
		return resolved
	}
	if insideRel, ok := relWithinDir(realCacheOut, eval); ok {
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
		if info, err := os.Lstat(target); err != nil {
			return fmt.Errorf("workspace target %q for %q: %w", wl.TargetRel, out+"/"+wl.LinkRel, err)
		} else if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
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
		} else if err := mountFileLink(state, rel, target, target, dstPath); err != nil {
			return err
		}
	}
	return nil
}

func mountFileLink(state *prepareState, rel, linkTarget, fallbackSrc, dstPath string) error {
	if err := os.Symlink(linkTarget, dstPath); err == nil {
		state.linkedFiles = append(state.linkedFiles, rel)
		return nil
	}
	if eval, err := filepath.EvalSymlinks(fallbackSrc); err == nil {
		fallbackSrc = eval
	}
	return hardlinkOrCopyFile(fallbackSrc, dstPath)
}

func hardlinkOrCopyFile(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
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
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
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
