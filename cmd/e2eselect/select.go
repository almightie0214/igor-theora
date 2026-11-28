package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/fileio"
	"github.com/almightie0214/igor-theora/core/gitops"
)

type selectResult struct {
	Decision   decision
	BuiltGraph bool
	BaseStats  codegraph.Stats
	CandStats  codegraph.Stats
}

func fullDecision(uicheck bool, reason string) decision {
	if uicheck {
		return decision{Mode: "run", Reason: reason}
	}
	return decision{Mode: "all", Reason: reason}
}

func selectChanges(ctx context.Context, opts selectOptions) (selectResult, error) {
	layout, err := discoverTargets(opts.Root)
	if err != nil {
		return selectResult{}, err
	}
	owners, err := loadAndValidateOwners(opts.Root, layout)
	if err != nil {
		return selectResult{}, err
	}
	if opts.All {
		return selectResult{Decision: fullDecision(opts.UICheck, "all")}, nil
	}
	in, err := readChangedFile(opts.ChangedFile)
	if err != nil {
		return selectResult{}, fmt.Errorf("read changed-file: %w", err)
	}
	triaged := triageInputs(in, opts.UICheck, owners)
	if triaged.FullReason != "" {
		return selectResult{Decision: fullDecision(opts.UICheck, triaged.FullReason)}, nil
	}
	if len(triaged.ChangedFiles) == 0 {
		return selectResult{Decision: emptyChangedDecision(opts.UICheck, triaged.ForcedSpecs)}, nil
	}
	return selectWithGraphs(ctx, opts, layout, owners, triaged)
}

func emptyChangedDecision(uicheck bool, forcedSpecs map[string]bool) decision {
	if uicheck || len(forcedSpecs) == 0 {
		return decision{Mode: "skip"}
	}
	specs := make([]string, 0, len(forcedSpecs))
	for s := range forcedSpecs {
		specs = append(specs, s)
	}
	slices.Sort(specs)
	return decision{Mode: "specs", Specs: specs}
}

func selectWithGraphs(ctx context.Context, opts selectOptions, layout targetLayout, owners map[string][]string, triaged triagedInput) (selectResult, error) {
	repo, mainRoot, baseCommit, err := resolveBaseCommit(ctx, opts.Root)
	if err != nil {
		return selectResult{Decision: fullDecision(opts.UICheck, "missing base commit")}, nil
	}
	spec, err := loadSourceSpec(opts.Root)
	if err != nil {
		return selectResult{}, err
	}
	cacheDir := filepath.Join(mainRoot, ".theora", "codegraph")
	baseDir, cleanupBase, basePrepared, err := extractBaseSnapshot(ctx, repo, baseCommit, opts.Root)
	if err != nil {
		return selectResult{}, err
	}
	defer cleanupBase()

	candPrepared, err := preparedDirsForRoot(opts.Root)
	if err != nil {
		return selectResult{}, err
	}
	baseGraph, err := codegraph.Build(ctx, baseDir, cacheDir, spec, codegraph.BuildOptions{Prepared: basePrepared})
	if err != nil {
		return selectResult{}, fmt.Errorf("build base graph: %w", err)
	}
	candGraph, err := codegraph.Build(ctx, opts.Root, cacheDir, spec, codegraph.BuildOptions{Prepared: candPrepared})
	if err != nil {
		return selectResult{}, fmt.Errorf("build candidate graph: %w", err)
	}
	res := selectResult{BuiltGraph: true, BaseStats: baseGraph.Stats, CandStats: candGraph.Stats}
	res.Decision, err = evaluateGraphs(opts.Root, baseDir, opts.UICheck, layout, owners, triaged, baseGraph, candGraph)
	return res, err
}

func resolveBaseCommit(ctx context.Context, candRoot string) (*gitops.Repo, string, string, error) {
	repo, mainRoot, err := gitops.OpenWorktree(ctx, candRoot, "main")
	if err != nil {
		return nil, "", "", err
	}
	if branch := configuredBranch(mainRoot); branch != "" && branch != "main" {
		if switched, switchErr := repo.WithBranch(ctx, branch); switchErr == nil {
			repo = switched
		}
	}
	baseCommit, err := repo.MergeBase(ctx, candRoot)
	if err != nil {
		return nil, "", "", err
	}
	return repo, mainRoot, baseCommit, nil
}

func configuredBranch(mainRoot string) string {
	cfgPath := filepath.Join(mainRoot, ".theora", "config", "theora.json")
	if _, err := os.Stat(cfgPath); err != nil {
		return ""
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return ""
	}
	return cfg.Project.Branch
}

func loadSourceSpec(root string) (codegraph.SourceSpec, error) {
	data, err := os.ReadFile(filepath.Join(root, "theora.gate.json"))
	if errors.Is(err, os.ErrNotExist) {
		return codegraph.SourceSpec{Roots: []string{"."}}, nil
	}
	if err != nil {
		return codegraph.SourceSpec{}, fmt.Errorf("read theora.gate.json: %w", err)
	}
	gateDef, err := config.ParseGate(data)
	if err != nil {
		return codegraph.SourceSpec{}, fmt.Errorf("parse theora.gate.json: %w", err)
	}
	if gateDef.Sources == nil {
		return codegraph.SourceSpec{Roots: []string{"."}}, nil
	}
	return codegraph.SourceSpec{Roots: gateDef.Sources.Roots, Exclude: gateDef.Sources.Exclude}, nil
}

func extractBaseSnapshot(ctx context.Context, repo *gitops.Repo, baseCommit, candRoot string) (string, func(), []codegraph.PreparedDir, error) {
	baseDir, err := os.MkdirTemp("", "theora-e2eselect-*")
	if err != nil {
		return "", nil, nil, fmt.Errorf("create base snapshot directory: %w", err)
	}
	baseNM := filepath.Join(baseDir, "web", "node_modules")
	linkedNM := false
	cleanup := func() {
		if linkedNM {
			_ = fileio.UnlinkDir(baseNM)
		}
		_ = os.RemoveAll(baseDir)
	}
	if err := repo.ExtractTree(ctx, baseCommit, baseDir); err != nil {
		cleanup()
		return "", nil, nil, fmt.Errorf("extract base tree: %w", err)
	}
	var prepared []codegraph.PreparedDir
	candNM := filepath.Join(candRoot, "web", "node_modules")
	if info, statErr := os.Stat(candNM); statErr == nil && info.IsDir() {
		if _, baseErr := os.Lstat(baseNM); errors.Is(baseErr, os.ErrNotExist) {
			target, physErr := gitops.PhysicalPath(candNM)
			if physErr != nil {
				cleanup()
				return "", nil, nil, fmt.Errorf("resolve web/node_modules: %w", physErr)
			}
			if linkErr := fileio.LinkDir(target, baseNM); linkErr != nil {
				cleanup()
				return "", nil, nil, fmt.Errorf("link base web/node_modules: %w", linkErr)
			}
			linkedNM = true
			prepared = append(prepared, codegraph.PreparedDir{Rel: "web/node_modules", Target: target})
		}
	}
	return baseDir, cleanup, prepared, nil
}

func preparedDirsForRoot(root string) ([]codegraph.PreparedDir, error) {
	candNM := filepath.Join(root, "web", "node_modules")
	isLink, err := fileio.IsDirLink(candNM)
	if err != nil || !isLink {
		return nil, err
	}
	target, err := gitops.PhysicalPath(candNM)
	if err != nil {
		return nil, err
	}
	return []codegraph.PreparedDir{{Rel: "web/node_modules", Target: target}}, nil
}

func evaluateGraphs(candRoot, baseDir string, uicheck bool, layout targetLayout, owners map[string][]string, triaged triagedInput, baseGraph, candGraph *codegraph.Graph) (decision, error) {
	blockedHosts := activeBlockedHosts(triaged)
	seeds, orphanCSS, err := collectFilteredSeeds(candRoot, baseDir, triaged, blockedHosts, baseGraph, candGraph)
	if err != nil {
		return decision{}, err
	}
	if orphanCSS != "" {
		return fullDecision(uicheck, orphanCSS), nil
	}
	goSeeds, webSeedSet := partitionSeeds(seeds, candGraph, baseGraph)
	reachedTargets := make(map[string]bool)
	if len(goSeeds) > 0 {
		goRes, err := resolveGoServerChanges(candRoot, goSeeds, layout, candGraph)
		if err != nil {
			return decision{}, err
		}
		if goRes.FullReason != "" {
			return fullDecision(uicheck, goRes.FullReason), nil
		}
		mergeGoServerResult(goRes, reachedTargets, webSeedSet)
	}
	return finalizeWebDecision(uicheck, webSeedSet, blockedHosts, layout, owners, triaged.ForcedSpecs, candGraph, reachedTargets), nil
}

func partitionSeeds(seeds []codegraph.DeclID, candGraph, baseGraph *codegraph.Graph) ([]codegraph.DeclID, map[codegraph.DeclID]bool) {
	var goSeeds []codegraph.DeclID
	webSeedSet := make(map[codegraph.DeclID]bool)
	for _, id := range seeds {
		d := lookupDecl(id, candGraph, baseGraph)
		if d.Language == "go" || strings.HasSuffix(d.File, ".go") {
			goSeeds = append(goSeeds, id)
		} else {
			webSeedSet[id] = true
		}
	}
	return goSeeds, webSeedSet
}

func mergeGoServerResult(goRes goServerResult, reachedTargets map[string]bool, webSeedSet map[codegraph.DeclID]bool) {
	for target := range goRes.Targets {
		reachedTargets[target] = true
	}
	for id := range goRes.WebSeeds {
		webSeedSet[id] = true
	}
}

func finalizeWebDecision(uicheck bool, webSeedSet map[codegraph.DeclID]bool, blockedHosts map[registryHost]bool, layout targetLayout, owners map[string][]string, forcedSpecs map[string]bool, candGraph *codegraph.Graph, reachedTargets map[string]bool) decision {
	webSeeds := sortedDeclIDs(webSeedSet)
	webFullReason, directSpecs := traverseWebReachability(webSeeds, blockedHosts, layout, owners, candGraph, reachedTargets)
	if !uicheck && webFullReason != "" {
		return fullDecision(false, webFullReason)
	}
	if uicheck {
		if len(reachedTargets) > 0 {
			return decision{Mode: "run", Reason: "reached console targets"}
		}
		return decision{Mode: "skip"}
	}
	for spec := range forcedSpecs {
		directSpecs[spec] = true
	}
	specs := expandOwnerSpecs(owners, reachedTargets, directSpecs)
	if len(specs) == 0 {
		return decision{Mode: "skip"}
	}
	return decision{Mode: "specs", Specs: specs}
}

func sortedDeclIDs(set map[codegraph.DeclID]bool) []codegraph.DeclID {
	out := make([]codegraph.DeclID, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
