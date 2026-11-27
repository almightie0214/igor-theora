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
	dst       string
	saved     string
	bakParent string
}

type prepareState struct {
	mu      sync.Mutex
	cleaned bool
	linked  []string
	backups []prepareBackup
}

func noopCleanup() error { return nil }

func (s *prepareState) cleanup() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cleaned {
		return nil
	}
	s.cleaned = true
	var err error
	for i := len(s.linked) - 1; i >= 0; i-- {
		err = errors.Join(err, fileio.UnlinkDir(s.linked[i]))
	}
	for i := len(s.backups) - 1; i >= 0; i-- {
		err = errors.Join(err, restorePrepareBackup(s.backups[i]))
	}
	return err
}

func (s *prepareState) rollback(partial []string) error {
	for _, dst := range partial {
		if isLink, err := fileio.IsDirLink(dst); err == nil && isLink {
			continue
		}
		_ = os.RemoveAll(dst)
	}
	return s.cleanup()
}

func restorePrepareBackup(b prepareBackup) error {
	if err := fileio.Rename(b.saved, b.dst); err != nil {
		return fmt.Errorf("restore prepared directory %q: %w", b.dst, err)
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
	cacheRoot := opts.PrepareCacheDir
	if cacheRoot == "" {
		cacheRoot = filepath.Join(dir, ".theora", "prepare")
	}
	cacheRoot, err = filepath.Abs(cacheRoot)
	if err != nil {
		return noopCleanup, fmt.Errorf("resolve prepare cache dir: %w", err)
	}
	state := &prepareState{}
	for _, item := range normalized {
		partial, err := prepareOneItem(ctx, dir, cacheRoot, item, opts, totalSteps, state, report)
		if err != nil {
			return noopCleanup, errors.Join(err, state.rollback(partial))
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
			if part == ".git" || part == ".theora" {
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

func prepareItemHash(dir string, item normalizedPrepare) (string, error) {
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
		full := filepath.Join(dir, filepath.FromSlash(key))
		info, err := os.Stat(full)
		if err != nil {
			return "", fmt.Errorf("prepare key %q: %w", key, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("prepare key %q is a directory", key)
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

func prepareOneItem(ctx context.Context, dir, cacheRoot string, item normalizedPrepare, opts Options, steps int, state *prepareState, report *Report) ([]string, error) {
	hash, err := prepareItemHash(dir, item)
	if err != nil {
		appendPrepareError(opts, item.argv, steps, err, report)
		return nil, err
	}
	if err := clearWorktreeOutputs(dir, cacheRoot, item.outputs, state); err != nil {
		appendPrepareError(opts, item.argv, steps, err, report)
		return nil, err
	}
	cacheDir := filepath.Join(cacheRoot, hash)
	if cacheComplete(cacheDir, item.outputs) {
		return nil, appendCacheHit(dir, cacheDir, item, opts, steps, state, report)
	}
	return buildPreparedCache(ctx, dir, cacheRoot, cacheDir, hash, item, opts, steps, state, report)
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

func appendCacheHit(dir, cacheDir string, item normalizedPrepare, opts Options, steps int, state *prepareState, report *Report) error {
	p := newCommandProgress(opts, item.argv, len(report.Commands)+1, steps, nil, true)
	if err := mountPreparedLinks(dir, cacheDir, item.outputs, state); err != nil {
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

func buildPreparedCache(ctx context.Context, dir, cacheRoot, cacheDir, hash string, item normalizedPrepare, opts Options, steps int, state *prepareState, report *Report) ([]string, error) {
	release, err := fileio.LockFile(ctx, filepath.Join(cacheRoot, hash+".lock"))
	if err != nil {
		appendPrepareError(opts, item.argv, steps, err, report)
		return nil, err
	}
	if cacheComplete(cacheDir, item.outputs) {
		if unlockErr := release(); unlockErr != nil {
			appendPrepareError(opts, item.argv, steps, unlockErr, report)
			return nil, unlockErr
		}
		return nil, appendCacheHit(dir, cacheDir, item, opts, steps, state, report)
	}
	if err := os.RemoveAll(cacheDir); err != nil {
		combined := errors.Join(err, release())
		appendPrepareError(opts, item.argv, steps, combined, report)
		return nil, combined
	}
	p := newCommandProgress(opts, item.argv, len(report.Commands)+1, steps, nil, true)
	partial := outputFullPaths(dir, item.outputs)
	res, runErr := runCommand(ctx, dir, item.argv, opts, p, CommandOptions{}, "")
	res.DefinitionArgv = slices.Clone(item.argv)
	res.Stage = "prepare"
	if runErr != nil {
		combined := errors.Join(runErr, release())
		appendPrepareResult(p, res, report)
		return partial, combined
	}
	storeErr := storePreparedOutputs(dir, cacheDir, item.outputs)
	if combined := errors.Join(storeErr, release()); combined != nil {
		res.executionFailed = true
		res.Stderr = append(res.Stderr, []byte(combined.Error()+"\n")...)
		appendPrepareResult(p, res, report)
		return partial, combined
	}
	if linkErr := mountPreparedLinks(dir, cacheDir, item.outputs, state); linkErr != nil {
		res.executionFailed = true
		res.Stderr = append(res.Stderr, []byte(linkErr.Error()+"\n")...)
		appendPrepareResult(p, res, report)
		return nil, linkErr
	}
	appendPrepareResult(p, res, report)
	return nil, nil
}

func outputFullPaths(dir string, outputs []string) []string {
	paths := make([]string, len(outputs))
	for i, out := range outputs {
		paths[i] = filepath.Join(dir, filepath.FromSlash(out))
	}
	return paths
}

func clearWorktreeOutputs(dir, cacheRoot string, outputs []string, state *prepareState) error {
	for _, out := range outputs {
		dst := filepath.Join(dir, filepath.FromSlash(out))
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
			if err := backupWorktreeOutput(cacheRoot, dst, state); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func backupWorktreeOutput(cacheRoot, dst string, state *prepareState) error {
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
		return fmt.Errorf("backup existing directory %q: %w", dst, err)
	}
	state.backups = append(state.backups, prepareBackup{dst: dst, saved: saved, bakParent: bakParent})
	return nil
}

func storePreparedOutputs(dir, cacheDir string, outputs []string) error {
	for _, out := range outputs {
		src := filepath.Join(dir, filepath.FromSlash(out))
		info, err := os.Stat(src)
		if err != nil {
			return fmt.Errorf("prepare output %q: %w", out, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("prepare output %q is not a directory", out)
		}
	}
	for _, out := range outputs {
		src := filepath.Join(dir, filepath.FromSlash(out))
		dst := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			_ = os.RemoveAll(cacheDir)
			return err
		}
		if err := fileio.Rename(src, dst); err != nil {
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

func mountPreparedLinks(dir, cacheDir string, outputs []string, state *prepareState) error {
	for _, out := range outputs {
		target := filepath.Join(cacheDir, "out", filepath.FromSlash(out))
		link := filepath.Join(dir, filepath.FromSlash(out))
		if err := fileio.LinkDir(target, link); err != nil {
			return fmt.Errorf("link prepare output %q: %w", out, err)
		}
		state.linked = append(state.linked, link)
	}
	return nil
}
