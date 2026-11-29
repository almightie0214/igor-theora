package codegraph

import "slices"

// ChangedDeclsUnread computes declarations impacted between baseGraph and candGraph for changedFiles,
// skipping asset_imports owners whose only matched changed files are listed in unreadFiles.
func ChangedDeclsUnread(baseGraph, candGraph *Graph, changedFiles, unreadFiles []string) []DeclID {
	if baseGraph == nil && candGraph == nil {
		return nil
	}
	base, cand := nonNilGraph(baseGraph), nonNilGraph(candGraph)
	changedSet := normalizeFileSet(changedFiles)
	unreadSet := normalizeFileSet(unreadFiles)
	affected := make(map[DeclID]bool)
	implicitFiles := make(map[string]bool)

	collectChangedBodies(base, cand, changedSet, affected, implicitFiles)
	collectChangedJSONRefs(base, cand, changedSet, affected, implicitFiles)
	patternFiles := changedSet
	if len(patternFiles) == 0 {
		patternFiles = implicitFiles
	}
	collectChangedFilePatterns(base, cand, patternFiles, affected)
	collectChangedAssetImports(base, cand, patternFiles, unreadSet, affected)

	out := make([]DeclID, 0, len(affected))
	for id := range affected {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func collectChangedAssetImports(base, cand *Graph, changedFiles, unreadFiles map[string]bool, affected map[DeclID]bool) {
	assetFiles := filterUnreadFiles(changedFiles, unreadFiles)
	if len(assetFiles) == 0 {
		return
	}
	for owner, paths := range cand.assetImports {
		if anyAssetPathMatches(paths, assetFiles) {
			affected[owner] = true
		}
	}
	for owner, paths := range base.assetImports {
		if _, alive := cand.Decls[owner]; alive && anyAssetPathMatches(paths, assetFiles) {
			affected[owner] = true
		}
	}
}

func filterUnreadFiles(changedFiles, unreadFiles map[string]bool) map[string]bool {
	if len(changedFiles) == 0 || len(unreadFiles) == 0 {
		return changedFiles
	}
	out := make(map[string]bool, len(changedFiles))
	for f := range changedFiles {
		if !unreadFiles[f] {
			out[f] = true
		}
	}
	return out
}

func anyAssetPathMatches(paths []string, files map[string]bool) bool {
	for _, p := range paths {
		if f := cleanSlashPath(p); f != "" && f != "." && files[f] {
			return true
		}
	}
	return false
}
