package gate

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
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

type prepareManifest struct {
	Outputs map[string][]prepareWorkspaceLink `json:"outputs,omitempty"`
}

type internalAbsDirLink struct {
	linkRel         string
	targetInsideRel string
}

type pendingOverlayLink struct {
	relInside string
	srcPath   string
	dstPath   string
}

func archiveOnePreparedOutput(absDir, cacheDir, out, src string, manifest *prepareManifest) error {
	wsLinks, internalAbs, err := extractOutputWorkspaceLinks(absDir, src)
	if err != nil {
		return fmt.Errorf("extract prepare workspace links for %q: %w", out, err)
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
			manifest.Outputs = make(map[string][]prepareWorkspaceLink)
		}
		manifest.Outputs[out] = wsLinks
	}
	return nil
}

func mountOnePreparedOutput(state *prepareState, cacheDir, out string, wsLinks []prepareWorkspaceLink) error {
	if len(wsLinks) > 0 {
		return mountPreparedOverlay(state, cacheDir, out, wsLinks)
	}
	link, err := verifyWorktreeParent(state.absDir, out)
	if err != nil {
		return err
	}
	target := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
	if err := fileio.LinkDir(target, link); err != nil {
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
			continue
		}
		if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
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
		full := filepath.Join(curDir, name)
		relInside := name
		if curRel != "" {
			relInside = curRel + "/" + name
		}
		if !isPrepareLinkEntry(full, entry.Type()) {
			if entry.IsDir() {
				if err := scanOutputLinks(realWorktree, realOutput, full, relInside, wsLinks, internalAbs); err != nil {
					return err
				}
			}
			continue
		}
		classifyOutputLink(realWorktree, realOutput, full, relInside, wsLinks, internalAbs)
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
		return
	}
	targetRel, ok := relWithinDir(realWorktree, eval)
	if !ok || targetRel == "." || hasPrepareForbiddenSegment(targetRel) {
		return
	}
	*wsLinks = append(*wsLinks, prepareWorkspaceLink{LinkRel: relInside, TargetRel: targetRel, IsDir: info.IsDir()})
}

func retargetInternalOutputLinks(dstDir string, links []internalAbsDirLink) error {
	for _, l := range links {
		linkPath := filepath.Join(dstDir, filepath.FromSlash(l.linkRel))
		targetPath := filepath.Join(dstDir, filepath.FromSlash(l.targetInsideRel))
		if err := fileio.UnlinkDir(linkPath); err != nil {
			return err
		}
		if err := fileio.LinkDir(targetPath, linkPath); err != nil {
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

func hasPrepareForbiddenSegment(rel string) bool {
	for seg := range strings.SplitSeq(rel, "/") {
		if strings.EqualFold(seg, ".git") || strings.EqualFold(seg, ".theora") {
			return true
		}
	}
	return false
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
	for out, links := range m.Outputs {
		for _, wl := range links {
			if err := validateManifestRel(wl.LinkRel); err != nil {
				return prepareManifest{}, fmt.Errorf("prepare manifest %q link_rel: %w", out, err)
			}
			if err := validateManifestRel(wl.TargetRel); err != nil {
				return prepareManifest{}, fmt.Errorf("prepare manifest %q target_rel: %w", out, err)
			}
		}
	}
	return m, nil
}

func validateManifestRel(rel string) error {
	if rel == "" || strings.ContainsRune(rel, 0) || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return fmt.Errorf("invalid relative path %q", rel)
	}
	clean := path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || hasPrepareForbiddenSegment(clean) {
		return fmt.Errorf("invalid relative path %q", rel)
	}
	return nil
}

func prepareManifestValid(cacheDir string) bool {
	_, err := loadPrepareManifest(cacheDir)
	return err == nil
}

// mountPreparedOverlay materializes an output containing workspace links as a real directory tree
// of hardlinked files inside the current checkout plus checkout-local workspace links. Keeping each
// installed package's realpath inside the checkout ensures peer dependencies (require/import of a
// workspace package from an installed package) resolve to the current checkout rather than the cache.
func mountPreparedOverlay(state *prepareState, cacheDir, out string, wsLinks []prepareWorkspaceLink) error {
	dstRoot, err := verifyWorktreeParent(state.absDir, out)
	if err != nil {
		return err
	}
	cacheOut := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
	realCacheOut, err := filepath.EvalSymlinks(cacheOut)
	if err != nil {
		return fmt.Errorf("resolve prepared archive %q: %w", out, err)
	}
	wsByRel := make(map[string]prepareWorkspaceLink, len(wsLinks))
	for _, wl := range wsLinks {
		wsByRel[wl.LinkRel] = wl
	}
	if err := os.MkdirAll(dstRoot, 0755); err != nil {
		return fmt.Errorf("create prepare overlay %q: %w", out, err)
	}
	state.overlays = append(state.overlays, out)
	var internalLinks []pendingOverlayLink
	if err := materializeOverlayTree(cacheOut, dstRoot, "", wsByRel, &internalLinks); err != nil {
		return err
	}
	if err := mountOverlayWorkspaceLinks(state, out, wsLinks); err != nil {
		return err
	}
	return mountOverlayInternalLinks(state, realCacheOut, dstRoot, out, internalLinks)
}

func materializeOverlayTree(cacheOut, dstRoot, curRel string, wsByRel map[string]prepareWorkspaceLink, internalLinks *[]pendingOverlayLink) error {
	srcDir, dstDir := cacheOut, dstRoot
	if curRel != "" {
		srcDir = filepath.Join(cacheOut, filepath.FromSlash(curRel))
		dstDir = filepath.Join(dstRoot, filepath.FromSlash(curRel))
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("read prepared archive %q: %w", curRel, err)
	}
	for _, entry := range entries {
		childInside := entry.Name()
		if curRel != "" {
			childInside = curRel + "/" + entry.Name()
		}
		if _, isWS := wsByRel[childInside]; isWS {
			continue
		}
		srcPath := filepath.Join(srcDir, entry.Name())
		dstPath := filepath.Join(dstDir, entry.Name())
		if isPrepareLinkEntry(srcPath, entry.Type()) {
			*internalLinks = append(*internalLinks, pendingOverlayLink{relInside: childInside, srcPath: srcPath, dstPath: dstPath})
			continue
		}
		if entry.IsDir() {
			if err := os.MkdirAll(dstPath, 0755); err != nil {
				return err
			}
			if err := materializeOverlayTree(cacheOut, dstRoot, childInside, wsByRel, internalLinks); err != nil {
				return err
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if err := hardlinkOrCopyFile(srcPath, dstPath, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

func mountOverlayInternalLinks(state *prepareState, realCacheOut, dstRoot, out string, links []pendingOverlayLink) error {
	for _, l := range links {
		rel := out + "/" + l.relInside
		rawTarget, err := os.Readlink(l.srcPath)
		if err != nil {
			return err
		}
		st, statErr := os.Stat(l.srcPath)
		if statErr == nil && st.IsDir() {
			target, err := resolveOverlayInternalTarget(realCacheOut, dstRoot, l.srcPath, rawTarget)
			if err != nil {
				return err
			}
			if err := fileio.LinkDir(target, l.dstPath); err != nil {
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

func resolveOverlayInternalTarget(realCacheOut, dstRoot, srcPath, rawTarget string) (string, error) {
	resolved := rawTarget
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(srcPath), resolved)
	}
	eval, err := filepath.EvalSymlinks(resolved)
	if err != nil {
		return resolved, nil
	}
	if insideRel, ok := relWithinDir(realCacheOut, eval); ok {
		if insideRel == "." {
			return dstRoot, nil
		}
		return filepath.Join(dstRoot, filepath.FromSlash(insideRel)), nil
	}
	return eval, nil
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
			continue
		}
		if err := mountFileLink(state, rel, target, dstPath, false); err != nil {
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
	// On platforms without unprivileged file symlinks, fall back to hardlink/copy of the resolved file.
	resolved := srcOrTarget
	if readExistingLink {
		if eval, err := filepath.EvalSymlinks(srcOrTarget); err == nil {
			resolved = eval
		}
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return err
	}
	return hardlinkOrCopyFile(resolved, dstPath, info.Mode().Perm())
}

func hardlinkOrCopyFile(src, dst string, perm fs.FileMode) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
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
	info, err := os.Lstat(dst)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// removeTreeNoFollow deletes a worktree directory tree without descending into any symlink or junction.
func removeTreeNoFollow(p string) error {
	isLink, err := fileio.IsDirLink(p)
	if err != nil {
		return err
	}
	if isLink {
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
		if err := removeTreeNoFollow(filepath.Join(p, entry.Name())); err != nil {
			firstErr = errors.Join(firstErr, err)
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return os.Remove(p)
}
