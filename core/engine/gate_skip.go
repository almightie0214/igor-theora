package engine

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/almightie0214/igor-theora/core/codegraph"
	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/gate"
)

// Not persisted: only this process can attest to the environment of both candidate checks.
type priorGate struct {
	runID           int64
	attempt         int
	seq             uint64
	base, candidate string
	root            string
	definition      config.Gate
	envHash         string
	results         []priorGateCommand // Indexed by definition command.
	tests           []priorGateTest    // Executed test entries in definition order.
	graph           *codegraph.Graph   // Candidate graph when selection built one.
}

type priorGateCommand struct {
	result     gate.CommandResult
	items      []gate.FailureItem
	failed     bool
	unexecuted bool // The gate stopped before reaching this command.
}

type priorGateTest struct {
	all      bool
	selected []string
	report   gate.TestReport
}

type gateSkipCommand struct {
	Argv  []string `json:"argv"`
	Range string   `json:"range"`
	Units int      `json:"units,omitempty"`
}

type gateSkipRecord struct {
	GateRun  int64             `json:"gate_run"`
	Diff     string            `json:"diff"`
	Commands []gateSkipCommand `json:"commands"`
}

type commandReuse struct {
	incremental bool
	packages    []string
	units       []string
}

type candidateLookup struct {
	module        string
	packageExists func(dir string) bool
	fileExists    func(path string) bool
}

func (prior *priorGate) matches(root, base string, definition config.Gate, envHash string) bool {
	return prior != nil && prior.envHash != "" && prior.envHash == envHash &&
		prior.root == root && prior.base == base && prior.definition.Equal(definition)
}

func candidateGateCheck(tree string, merged bool, compared []string) bool {
	return !merged && len(compared) == 0 && filepath.Base(tree) != "integration"
}

func planCommandReuse(cmd config.GateCommand, prior priorGate, index int, lookup candidateLookup) commandReuse {
	if index >= len(prior.results) || prior.results[index].unexecuted {
		return commandReuse{}
	}
	prev := prior.results[index]
	if prev.result.Skipped != "" || !prev.failed {
		return commandReuse{incremental: true}
	}
	if len(prev.items) > 0 && allFailureKind(prev.items, gate.FailureJUnit) {
		return junitReuse(prev.items, lookup.fileExists)
	}
	if prev.result.StdoutTruncated || prev.result.StderrTruncated {
		return commandReuse{}
	}
	if !cmd.UsesAffected() {
		return commandReuse{}
	}
	return goPackageReuse(prev, lookup)
}

func allFailureKind(items []gate.FailureItem, kind string) bool {
	for _, item := range items {
		if item.Kind != kind {
			return false
		}
	}
	return true
}

func junitReuse(items []gate.FailureItem, fileExists func(string) bool) commandReuse {
	seen := make(map[string]bool)
	for _, item := range items {
		file := strings.TrimSpace(strings.ReplaceAll(item.File, `\`, "/"))
		if file == "" {
			return commandReuse{}
		}
		if fileExists != nil && !fileExists(file) {
			continue
		}
		seen[file] = true
	}
	if len(seen) == 0 {
		return commandReuse{incremental: true}
	}
	return commandReuse{incremental: true, units: slices.Sorted(maps.Keys(seen))}
}

func goPackageReuse(prev priorGateCommand, lookup candidateLookup) commandReuse {
	imports := make(map[string]bool)
	for _, pkg := range gate.FailedGoPackages(prev.result) {
		imports[pkg] = true
	}
	for _, item := range prev.items {
		if item.Kind == gate.FailureJUnit || (item.Kind == gate.FailureGoTest && item.Package == "") {
			return commandReuse{}
		}
		if item.Package != "" {
			imports[item.Package] = true
		}
	}
	if len(imports) == 0 || lookup.module == "" {
		return commandReuse{}
	}
	pkgs := make(map[string]bool)
	for pkg := range imports {
		dir, ok := modulePackageDir(pkg, lookup.module)
		if !ok {
			return commandReuse{}
		}
		if lookup.packageExists != nil && !lookup.packageExists(dir) {
			continue
		}
		pkgs["./"+dir] = true
	}
	if len(pkgs) == 0 {
		return commandReuse{incremental: true}
	}
	return commandReuse{incremental: true, packages: slices.Sorted(maps.Keys(pkgs))}
}

func modulePackageDir(pkg, module string) (string, bool) {
	if pkg == module {
		return ".", true
	}
	if !strings.HasPrefix(pkg, module+"/") {
		return "", false
	}
	dir := strings.TrimPrefix(pkg, module+"/")
	return dir, gatePath(dir)
}

func candidateGoPackageExists(root, dir string) bool {
	target := root
	if dir != "." {
		target = filepath.Join(root, filepath.FromSlash(dir))
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") {
			return true
		}
	}
	return false
}

func candidateFileExists(root, name string) bool {
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
	return err == nil && !info.IsDir()
}

// Language-agnostic environment fingerprint for reuse comparison; excludes per-run temp and unit-file keys.
func gateEnvFingerprint(overrides map[string]string) string {
	h := sha256.New()
	write := func(value []byte) {
		var size [binary.MaxVarintLen64]byte
		h.Write(binary.AppendUvarint(size[:0], uint64(len(value))))
		h.Write(value)
	}
	for _, entry := range gate.Environment(overrides) {
		name, value, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "TMP", "TEMP", "TMPDIR", "THEORA_UNIT_FILE":
			continue
		}
		write([]byte(name))
		write([]byte(value))
	}
	dir, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "go", "env"))
	switch {
	case os.IsNotExist(err):
		write([]byte("goenv:absent"))
	case err != nil:
		return ""
	default:
		write([]byte("goenv:present"))
		write(data)
	}
	return hex.EncodeToString(h.Sum(nil))
}
