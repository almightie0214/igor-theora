package gate

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/almightie0214/igor-theora/core/fileio"
)

// PrepareOption describes one lock-file-keyed environment preparation command and its cached output directories.
type PrepareOption struct {
	Argv    []string
	Keys    []string
	Outputs []string
}

type prepareBackup struct {
	rel       string
	saved     string
	bakParent string
}

type prepareState struct {
	mu      sync.Mutex
	absDir  string
	linked  []string
	partial []string
	backups []prepareBackup
}

func noopCleanup() error { return nil }

func (s *prepareState) addPartial(outputs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rel := range outputs {
		if !slices.Contains(s.partial, rel) {
			s.partial = append(s.partial, rel)
		}
	}
}

func (s *prepareState) clearPartial(outputs []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.partial[:0]
	for _, rel := range s.partial {
		if !slices.Contains(outputs, rel) {
			kept = append(kept, rel)
		}
	}
	s.partial = kept
}

// cleanup unlinks mounted outputs, removes partial command outputs (including links without touching
// their targets), and restores backed-up directories. Unfinished entries stay recorded for retry.
func (s *prepareState) cleanup() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	s.linked, err = drainReverse(s.linked, err, func(rel string) error {
		dst, vErr := verifyWorktreeParent(s.absDir, rel)
		if vErr != nil {
			return vErr
		}
		return fileio.UnlinkDir(dst)
	})
	s.partial, err = drainReverse(s.partial, err, func(rel string) error {
		return removeWorktreeOutput(s.absDir, rel)
	})
	s.backups, err = drainReverse(s.backups, err, func(b prepareBackup) error {
		return restorePrepareBackup(s.absDir, b)
	})
	return err
}

func drainReverse[T any](items []T, err error, fn func(T) error) ([]T, error) {
	var remaining []T
	for i := len(items) - 1; i >= 0; i-- {
		if stepErr := fn(items[i]); stepErr != nil {
			err = errors.Join(err, stepErr)
			remaining = append(remaining, items[i])
		}
	}
	slices.Reverse(remaining)
	return remaining, err
}

func removeWorktreeOutput(absDir, rel string) error {
	dst, err := verifyWorktreeParent(absDir, rel)
	if err != nil {
		return err
	}
	isLink, err := fileio.IsDirLink(dst)
	if err != nil {
		return err
	}
	if isLink {
		return fileio.UnlinkDir(dst)
	}
	if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return os.RemoveAll(dst)
}

func restorePrepareBackup(absDir string, b prepareBackup) error {
	dst, err := verifyWorktreeParent(absDir, b.rel)
	if err != nil {
		return err
	}
	if err := fileio.Rename(b.saved, dst); err != nil {
		return fmt.Errorf("restore prepared directory %q: %w", b.rel, err)
	}
	if err := os.Remove(b.bakParent); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove prepare backup directory: %w", err)
	}
	return nil
}

// Prepare populates or reuses lock-file-hashed cache directories and links each output into dir.
// Callers must invoke the returned cleanup function to unlink mounted directories and restore backups.
func Prepare(ctx context.Context, dir string, items []PrepareOption, opts Options) ([]CommandResult, func() error, error) {
	if len(items) == 0 {
		return nil, noopCleanup, nil
	}
	opts, err := checkedOptions(opts)
	if err != nil {
		return nil, noopCleanup, err
	}
	var report Report
	cleanup, err := prepareItems(ctx, dir, items, opts, len(items), &report)
	return report.Commands, cleanup, err
}

func runPreparePhase(ctx context.Context, dir string, commands [][]string, opts Options, report *Report) (int, int, func() error, error) {
	prepareSteps := len(opts.Prepare)
	if opts.Prepared {
		prepareSteps = len(opts.PreparedResults)
	}
	totalSteps := prepareSteps + expectedCommandSteps(commands, opts)
	if opts.Prepared {
		return prepareSteps, totalSteps, noopCleanup, deliverPreparedResults(opts, totalSteps, report)
	}
	if len(opts.Prepare) == 0 {
		return 0, totalSteps, noopCleanup, nil
	}
	cleanup, err := prepareItems(ctx, dir, opts.Prepare, opts, totalSteps, report)
	return prepareSteps, totalSteps, cleanup, err
}

func deliverPreparedResults(opts Options, totalSteps int, report *Report) error {
	for _, res := range opts.PreparedResults {
		res.Stage = "prepare"
		p := newCommandProgress(opts, res.Argv, len(report.Commands)+1, totalSteps, nil, true)
		report.Commands = append(report.Commands, res)
		p.emit(&report.Commands[len(report.Commands)-1])
		if prepareResultFailed(res) {
			return prepareResultError(res)
		}
	}
	return nil
}

func prepareResultFailed(res CommandResult) bool {
	return res.Skipped == "" && (res.executionFailed || res.ExitCode != 0)
}

func prepareResultError(res CommandResult) error {
	name := ""
	if len(res.Argv) > 0 {
		name = res.Argv[0]
	}
	if res.ExitCode != 0 && res.ExitCode != -1 {
		return fmt.Errorf("prepare %q exited with code %d", name, res.ExitCode)
	}
	if detail := strings.TrimSpace(string(res.Stderr)); detail != "" {
		return fmt.Errorf("prepare %q failed: %s", name, detail)
	}
	return fmt.Errorf("prepare %q failed", name)
}

func expectedCommandSteps(commands [][]string, opts Options) int {
	selectorFiles := make(map[string]bool)
	for i, argv := range commands {
		cmd := commandOption(opts, i)
		in := opts.CommandInput(i)
		_, _, pathSkipped := filterCommandChanges(cmd, in, opts.All)
		usesAffected := !cmd.LiteralArgs && slices.Contains(argv, "{affected}")
		if usesAffected && !opts.All && !pathSkipped {
			selectorFiles[strings.Join(changePaths(in.Changes), "\x00")] = true
		}
	}
	return len(commands) + len(selectorFiles)
}

func selectionOptions(opts Options, prepareSteps, totalSteps int) Options {
	if prepareSteps == 0 || opts.Observe == nil {
		return opts
	}
	base := opts.Observe
	opts.Observe = func(p Progress) {
		p.Steps = totalSteps
		base(p)
	}
	return opts
}

func prepareItems(ctx context.Context, dir string, items []PrepareOption, opts Options, totalSteps int, report *Report) (func() error, error) {
	normalized, err := normalizePrepareItems(items)
	if err != nil {
		return noopCleanup, err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return noopCleanup, fmt.Errorf("resolve worktree dir: %w", err)
	}
	cacheRoot := opts.PrepareCacheDir
	if cacheRoot == "" {
		cacheRoot = filepath.Join(absDir, ".theora", "prepare")
	}
	cacheRoot, err = filepath.Abs(cacheRoot)
	if err != nil {
		return noopCleanup, fmt.Errorf("resolve prepare cache dir: %w", err)
	}
	state := &prepareState{absDir: absDir}
	for _, item := range normalized {
		if err := prepareOneItem(ctx, state, cacheRoot, item, opts, totalSteps, report); err != nil {
			return state.cleanup, errors.Join(err, state.cleanup())
		}
	}
	return state.cleanup, nil
}

type normalizedPrepare struct {
	argv    []string
	keys    []string
	outputs []string
}

func normalizePrepareItems(items []PrepareOption) ([]normalizedPrepare, error) {
	out := make([]normalizedPrepare, len(items))
	var allOutputs []string
	for i, item := range items {
		if len(item.Argv) == 0 || item.Argv[0] == "" {
			return nil, fmt.Errorf("prepare[%d]: argv must contain an executable", i)
		}
		if len(item.Keys) == 0 {
			return nil, fmt.Errorf("prepare[%d]: keys must not be empty", i)
		}
		if len(item.Outputs) == 0 {
			return nil, fmt.Errorf("prepare[%d]: outputs must not be empty", i)
		}
		keys, err := cleanPreparePaths(item.Keys)
		if err != nil {
			return nil, fmt.Errorf("prepare[%d] keys: %w", i, err)
		}
		outputs, err := cleanPreparePaths(item.Outputs)
		if err != nil {
			return nil, fmt.Errorf("prepare[%d] outputs: %w", i, err)
		}
		allOutputs = append(allOutputs, outputs...)
		out[i] = normalizedPrepare{argv: slices.Clone(item.Argv), keys: keys, outputs: outputs}
	}
	if err := checkOverlappingOutputs(allOutputs); err != nil {
		return nil, err
	}
	return out, nil
}

func cleanPreparePaths(raw []string) ([]string, error) {
	cleaned := make([]string, len(raw))
	for i, value := range raw {
		if value == "" || strings.ContainsRune(value, 0) || filepath.IsAbs(value) || filepath.VolumeName(value) != "" || strings.HasPrefix(value, "/") || strings.HasPrefix(value, `\`) {
			return nil, fmt.Errorf("invalid relative path %q", value)
		}
		norm := path.Clean(strings.TrimRight(strings.ReplaceAll(value, `\`, "/"), "/"))
		if norm == "." || norm == ".." || strings.HasPrefix(norm, "../") {
			return nil, fmt.Errorf("invalid relative path %q", value)
		}
		for part := range strings.SplitSeq(norm, "/") {
			if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".theora") {
				return nil, fmt.Errorf("forbidden path segment %q in %q", part, value)
			}
		}
		cleaned[i] = norm
	}
	sort.Strings(cleaned)
	return slices.Compact(cleaned), nil
}

func checkOverlappingOutputs(outputs []string) error {
	sorted := slices.Clone(outputs)
	sort.Strings(sorted)
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == sorted[i-1] || strings.HasPrefix(sorted[i], sorted[i-1]+"/") {
			return fmt.Errorf("overlapping prepare outputs %q and %q", sorted[i-1], sorted[i])
		}
	}
	return nil
}

// verifyWorktreeParent checks every existing ancestor of rel inside absDir so no symlink or
// junction can redirect prepare reads, backups, deletes, or mounts outside the worktree.
func verifyWorktreeParent(absDir, rel string) (string, error) {
	parts := strings.Split(rel, "/")
	cur := absDir
	for _, seg := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, seg)
		isLink, err := fileio.IsDirLink(cur)
		if err != nil {
			return "", fmt.Errorf("inspect parent %q of %q: %w", seg, rel, err)
		}
		if isLink {
			return "", fmt.Errorf("prepare path %q traverses link parent %q", rel, seg)
		}
		info, err := os.Lstat(cur)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("inspect parent %q of %q: %w", seg, rel, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("prepare path %q parent %q is not a directory", rel, seg)
		}
	}
	return filepath.Join(absDir, filepath.FromSlash(rel)), nil
}

func verifyWorktreeKey(absDir, key string) (string, error) {
	full, err := verifyWorktreeParent(absDir, key)
	if err != nil {
		return "", err
	}
	isLink, err := fileio.IsDirLink(full)
	if err != nil {
		return "", fmt.Errorf("prepare key %q: %w", key, err)
	}
	if isLink {
		return "", fmt.Errorf("prepare key %q must not be a link", key)
	}
	info, err := os.Lstat(full)
	if err != nil {
		return "", fmt.Errorf("prepare key %q: %w", key, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("prepare key %q is a directory", key)
	}
	return full, nil
}

func prepareItemHash(absDir string, item normalizedPrepare) (string, error) {
	h := sha256.New()
	writeBytes := func(value []byte) {
		var size [binary.MaxVarintLen64]byte
		h.Write(binary.AppendUvarint(size[:0], uint64(len(value))))
		h.Write(value)
	}
	writeCount := func(n int) {
		var size [binary.MaxVarintLen64]byte
		h.Write(binary.AppendUvarint(size[:0], uint64(n)))
	}
	writeBytes([]byte("theora-prepare-v1"))
	writeCount(len(item.argv))
	for _, arg := range item.argv {
		writeBytes([]byte(arg))
	}
	writeCount(len(item.outputs))
	for _, out := range item.outputs {
		writeBytes([]byte(out))
	}
	writeCount(len(item.keys))
	for _, key := range item.keys {
		full, err := verifyWorktreeKey(absDir, key)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return "", fmt.Errorf("read prepare key %q: %w", key, err)
		}
		writeBytes([]byte(key))
		writeBytes(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func cacheComplete(cacheDir string, outputs []string) bool {
	info, err := os.Stat(filepath.Join(cacheDir, ".complete"))
	if err != nil || info.IsDir() {
		return false
	}
	for _, out := range outputs {
		outInfo, err := os.Stat(filepath.Join(cacheDir, "out", filepath.FromSlash(out)))
		if err != nil || !outInfo.IsDir() {
			return false
		}
	}
	return true
}

func prepareOneItem(ctx context.Context, state *prepareState, cacheRoot string, item normalizedPrepare, opts Options, steps int, report *Report) error {
	for _, out := range item.outputs {
		if _, err := verifyWorktreeParent(state.absDir, out); err != nil {
			appendPrepareError(opts, item.argv, steps, err, report)
			return err
		}
	}
	hash, err := prepareItemHash(state.absDir, item)
	if err != nil {
		appendPrepareError(opts, item.argv, steps, err, report)
		return err
	}
	if err := clearWorktreeOutputs(state, cacheRoot, item.outputs); err != nil {
		appendPrepareError(opts, item.argv, steps, err, report)
		return err
	}
	cacheDir := filepath.Join(cacheRoot, hash)
	if cacheComplete(cacheDir, item.outputs) {
		return appendCacheHit(state, cacheDir, item, opts, steps, report)
	}
	return buildPreparedCache(ctx, state, cacheRoot, cacheDir, hash, item, opts, steps, report)
}

func appendPrepareResult(p *commandProgress, res CommandResult, report *Report) {
	report.Commands = append(report.Commands, res)
	p.emit(&report.Commands[len(report.Commands)-1])
}

func appendPrepareError(opts Options, argv []string, steps int, err error, report *Report) {
	res := CommandResult{
		Argv:            slices.Clone(argv),
		DefinitionArgv:  slices.Clone(argv),
		ExitCode:        -1,
		Stderr:          []byte(err.Error() + "\n"),
		Stage:           "prepare",
		executionFailed: true,
	}
	p := newCommandProgress(opts, argv, len(report.Commands)+1, steps, nil, true)
	appendPrepareResult(p, res, report)
}

func appendCacheHit(state *prepareState, cacheDir string, item normalizedPrepare, opts Options, steps int, report *Report) error {
	p := newCommandProgress(opts, item.argv, len(report.Commands)+1, steps, nil, true)
	if err := mountPreparedLinks(state, cacheDir, item.outputs); err != nil {
		res := CommandResult{
			Argv:            slices.Clone(item.argv),
			DefinitionArgv:  slices.Clone(item.argv),
			ExitCode:        -1,
			Stderr:          []byte(err.Error() + "\n"),
			Stage:           "prepare",
			executionFailed: true,
		}
		appendPrepareResult(p, res, report)
		return err
	}
	res := CommandResult{
		Argv:           slices.Clone(item.argv),
		DefinitionArgv: slices.Clone(item.argv),
		Skipped:        "prepare cache hit",
		Stage:          "prepare",
	}
	appendPrepareResult(p, res, report)
	return nil
}

func buildPreparedCache(ctx context.Context, state *prepareState, cacheRoot, cacheDir, hash string, item normalizedPrepare, opts Options, steps int, report *Report) error {
	release, err := fileio.LockFile(ctx, filepath.Join(cacheRoot, hash+".lock"))
	if err != nil {
		appendPrepareError(opts, item.argv, steps, err, report)
		return err
	}
	if cacheComplete(cacheDir, item.outputs) {
		if unlockErr := release(); unlockErr != nil {
			appendPrepareError(opts, item.argv, steps, unlockErr, report)
			return unlockErr
		}
		return appendCacheHit(state, cacheDir, item, opts, steps, report)
	}
	if err := os.RemoveAll(cacheDir); err != nil {
		combined := errors.Join(err, release())
		appendPrepareError(opts, item.argv, steps, combined, report)
		return combined
	}
	p := newCommandProgress(opts, item.argv, len(report.Commands)+1, steps, nil, true)
	state.addPartial(item.outputs)
	res, runErr := runCommand(ctx, state.absDir, item.argv, opts, p, CommandOptions{}, "")
	res.DefinitionArgv = slices.Clone(item.argv)
	res.Stage = "prepare"
	if runErr != nil {
		combined := errors.Join(runErr, release())
		appendPrepareResult(p, res, report)
		return combined
	}
	storeErr := storePreparedOutputs(state.absDir, cacheDir, item.outputs)
	if combined := errors.Join(storeErr, release()); combined != nil {
		res.executionFailed = true
		res.Stderr = append(res.Stderr, []byte(combined.Error()+"\n")...)
		appendPrepareResult(p, res, report)
		return combined
	}
	state.clearPartial(item.outputs)
	if linkErr := mountPreparedLinks(state, cacheDir, item.outputs); linkErr != nil {
		res.executionFailed = true
		res.Stderr = append(res.Stderr, []byte(linkErr.Error()+"\n")...)
		appendPrepareResult(p, res, report)
		return linkErr
	}
	appendPrepareResult(p, res, report)
	return nil
}

func clearWorktreeOutputs(state *prepareState, cacheRoot string, outputs []string) error {
	for _, out := range outputs {
		dst, err := verifyWorktreeParent(state.absDir, out)
		if err != nil {
			return err
		}
		isLink, err := fileio.IsDirLink(dst)
		if err != nil {
			return err
		}
		if isLink {
			if err := fileio.UnlinkDir(dst); err != nil {
				return err
			}
			continue
		}
		if _, err := os.Lstat(dst); err == nil {
			if err := backupWorktreeOutput(cacheRoot, out, dst, state); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func backupWorktreeOutput(cacheRoot, rel, dst string, state *prepareState) error {
	if err := os.MkdirAll(cacheRoot, 0700); err != nil {
		return err
	}
	bakParent, err := os.MkdirTemp(cacheRoot, "bak-*")
	if err != nil {
		return err
	}
	saved := filepath.Join(bakParent, "saved")
	if err := fileio.Rename(dst, saved); err != nil {
		_ = os.Remove(bakParent)
		return fmt.Errorf("backup existing directory %q: %w", rel, err)
	}
	state.backups = append(state.backups, prepareBackup{rel: rel, saved: saved, bakParent: bakParent})
	return nil
}

func storePreparedOutputs(absDir, cacheDir string, outputs []string) error {
	srcs := make([]string, len(outputs))
	for i, out := range outputs {
		src, err := verifyWorktreeParent(absDir, out)
		if err != nil {
			return err
		}
		isLink, err := fileio.IsDirLink(src)
		if err != nil {
			return err
		}
		if isLink {
			return fmt.Errorf("prepare output %q must be a directory, not a link", out)
		}
		info, err := os.Lstat(src)
		if err != nil {
			return fmt.Errorf("prepare output %q: %w", out, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("prepare output %q is not a directory", out)
		}
		srcs[i] = src
	}
	for i, out := range outputs {
		dst := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			_ = os.RemoveAll(cacheDir)
			return err
		}
		if err := fileio.Rename(srcs[i], dst); err != nil {
			_ = os.RemoveAll(cacheDir)
			return fmt.Errorf("store prepare output %q: %w", out, err)
		}
	}
	if err := fileio.WriteFile(filepath.Join(cacheDir, ".complete"), []byte("ok\n"), 0600); err != nil {
		_ = os.RemoveAll(cacheDir)
		return fmt.Errorf("write prepare completion marker: %w", err)
	}
	return nil
}

func mountPreparedLinks(state *prepareState, cacheDir string, outputs []string) error {
	for _, out := range outputs {
		link, err := verifyWorktreeParent(state.absDir, out)
		if err != nil {
			return err
		}
		target := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
		if err := fileio.LinkDir(target, link); err != nil {
			return fmt.Errorf("link prepare output %q: %w", out, err)
		}
		state.linked = append(state.linked, out)
	}
	return nil
}
