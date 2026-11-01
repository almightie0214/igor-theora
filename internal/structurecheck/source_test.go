package structurecheck

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestDiscoverExcludesOnlyRootLocalData(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, ".relay/historical.go", "package historical\n")
	writeTestFile(t, root, "nested/.relay/source.go", "package source\n")
	writeTestFile(t, root, ".theora/historical.go", "package historical\n")
	writeTestFile(t, root, "nested/.theora/source.go", "package source\n")
	writeTestFile(t, root, "source.go", "package source\n")

	sources, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	got := make([]string, 0, len(sources))
	for _, source := range sources {
		got = append(got, source.Path)
	}
	want := []string{"nested/.relay/source.go", "nested/.theora/source.go", "source.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover() paths = %v, want %v", got, want)
	}

	for _, name := range []string{".relay", ".theora"} {
		rebased, err := Discover(filepath.Join(root, name))
		if err != nil || len(rebased) != 1 || rebased[0].Path != "historical.go" {
			t.Fatalf("Discover(%s) = %v, %v; want historical.go", name, rebased, err)
		}
	}
}

func TestDiscoverIncludesAllSourceNamesWithoutBroadIgnores(t *testing.T) {
	for _, tc := range []struct {
		name     string
		files    map[string]string
		want     []string
		classify bool
	}{
		{"sorted", map[string]string{
			"z.go": "package sample\n", "nested/a_test.go": "package nested\n",
			"nested/ignore.txt": "not Go\n", ".git/ignored.go": "package ignored\n",
		}, []string{"nested/a_test.go", "z.go"}, true},
		{"all source names", map[string]string{
			".hidden/hidden.go": "package hidden\n", ".github/tool.go": "package github\n",
			"build/tagged_windows.go": "//go:build windows\n\npackage tagged\n",
			"testdata/fixture.go":     "package fixture\n", "tmp/temporary.go": "package temporary\n",
			"vendor/dependency.go": "package dependency\n",
		}, []string{".github/tool.go", ".hidden/hidden.go", "build/tagged_windows.go", "testdata/fixture.go", "tmp/temporary.go", "vendor/dependency.go"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, body := range tc.files {
				writeTestFile(t, root, name, body)
			}
			sources, err := Discover(root)
			if err != nil {
				t.Fatalf("Discover() error = %v", err)
			}
			got := make([]string, 0, len(sources))
			for _, source := range sources {
				got = append(got, source.Path)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Discover() paths = %v, want %v", got, tc.want)
			}
			if tc.classify && (!sources[0].Test || sources[1].Test) {
				t.Fatal("test source classification lost", sources)
			}
		})
	}
}

func TestDiscoverReturnsTypedRootError(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")

	_, err := Discover(root)
	var discoveryErr *DiscoveryError
	if !errors.As(err, &discoveryErr) {
		t.Fatalf("Discover() error = %T %v, want *DiscoveryError", err, err)
	}
	if discoveryErr.Op != "resolve root" {
		t.Fatalf("DiscoveryError.Op = %q, want resolve root", discoveryErr.Op)
	}
}

func TestDiscoverDoesNotFollowDirectorySymlink(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, outside, "outside.go", "package outside\n")
	if err := os.Symlink(outside, filepath.Join(root, "linked.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	sources, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if len(sources) != 0 {
		t.Fatalf("Discover() sources = %v, want none", sources)
	}
}

func TestDiscoverRejectsFileSymlinkOutsideRoot(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	outside := t.TempDir()
	target := writeTestFile(t, outside, "outside.go", "package outside\n")
	if err := os.Symlink(target, filepath.Join(root, "linked.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	_, err := Discover(root)
	if err == nil {
		t.Fatal("Discover() error = nil, want outside-root symlink error")
	}
}

func TestDiscoverRejectsFileSymlinkIntoRootRelay(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	writeTestFile(t, root, "a.go", "package sample\n")
	target := writeTestFile(t, root, ".relay/historical.go", "package historical\n")
	if err := os.Symlink(target, filepath.Join(root, "z.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	sources, err := Discover(root)
	var discoveryErr *DiscoveryError
	if !errors.As(err, &discoveryErr) {
		t.Fatalf("Discover() error = %T %v, want *DiscoveryError", err, err)
	}
	if discoveryErr.Path != "z.go" || discoveryErr.Op != "validate symlink" {
		t.Fatalf("DiscoveryError = %#v, want z.go validation failure", discoveryErr)
	}
	if len(sources) != 1 || sources[0].Path != "a.go" {
		t.Fatalf("Discover() sources = %v, want collected a.go", sources)
	}
}

func TestReadRegularSourceDetectsSymlinkWhenDirEntryTypeIsUnknown(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	outside := t.TempDir()
	target := writeTestFile(t, outside, "outside.go", "package outside\n")
	path := filepath.Join(root, "linked.go")
	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	_, _, err := readRegularSource(root, []string{filepath.Join(root, ".relay"), filepath.Join(root, ".theora")}, path, "linked.go", unknownTypeDirEntry{name: "linked.go"})
	if err == nil {
		t.Fatal("readRegularSource() error = nil, want outside-root symlink error")
	}
}

func TestValidateSourceTargetUsesOnlyRootLocalDataBoundaries(t *testing.T) {
	root := t.TempDir()
	rootRelay := filepath.Join(root, ".relay")
	rootTheora := filepath.Join(root, ".theora")
	outside := filepath.Join(t.TempDir(), "outside.go")
	tests := []struct {
		name   string
		target string
		valid  bool
	}{
		{name: "ordinary root file", target: filepath.Join(root, "source.go"), valid: true},
		{name: "nested relay file", target: filepath.Join(root, "nested", ".relay", "source.go"), valid: true},
		{name: "root relay file", target: filepath.Join(rootRelay, "historical.go")},
		{name: "root theora file", target: filepath.Join(rootTheora, "historical.go")},
		{name: "nested theora file", target: filepath.Join(root, "nested", ".theora", "source.go"), valid: true},
		{name: "similar directory name", target: filepath.Join(root, ".theora-source", "source.go"), valid: true},
		{name: "outside file", target: outside},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateSourceTarget(root, []string{rootRelay, rootTheora}, test.target)
			if (err == nil) != test.valid {
				t.Fatalf("validateSourceTarget() error = %v, valid = %t", err, test.valid)
			}
		})
	}
}

func TestDiscoverPreservesSourcesCollectedBeforeFailure(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, root, "a.go", "package sample\n")
	target := writeTestFile(t, outside, "outside.go", "package outside\n")
	if err := os.Symlink(target, filepath.Join(root, "z.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	sources, err := Discover(root)
	if err == nil {
		t.Fatal("Discover() error = nil, want outside-root symlink error")
	}
	if len(sources) != 1 || sources[0].Path != "a.go" {
		t.Fatalf("Discover() sources = %v, want collected a.go", sources)
	}
}

func TestDiscoverAcceptsFileSymlinkWithinRoot(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	target := writeTestFile(t, root, "source.go", "package sample\n")
	if err := os.Symlink(target, filepath.Join(root, "alias.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}
	nestedTarget := writeTestFile(t, root, "nested/.relay/source.go", "package nested\n")
	if err := os.Symlink(nestedTarget, filepath.Join(root, "nested-alias.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	sources, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	got := make([]string, 0, len(sources))
	for _, source := range sources {
		got = append(got, source.Path)
	}
	want := []string{"alias.go", "nested-alias.go", "nested/.relay/source.go", "source.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover() paths = %v, want %v", got, want)
	}
}

func TestParseSourcesPreservesSuccessAndTypedFailure(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "bad.go", "package sample\nfunc broken( {\n")
	writeTestFile(t, root, "good.go", "package sample\nfunc good() {}\n")
	sources, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}

	results := ParseSources(sources)
	if len(results) != 2 {
		t.Fatalf("ParseSources() result count = %d, want 2", len(results))
	}
	bad := results[0]
	if bad.Source.Path != "bad.go" || bad.File != nil || bad.Failure == nil {
		t.Fatalf("bad result = %#v", bad)
	}
	if bad.Failure.Kind != FailureParse || bad.Failure.Path != "bad.go" {
		t.Fatalf("bad failure = %#v", bad.Failure)
	}
	if bad.Failure.Position.Line != 2 || bad.Failure.Position.Column == 0 {
		t.Fatalf("bad failure position = %#v, want line 2 with a column", bad.Failure.Position)
	}
	good := results[1]
	if good.Source.Path != "good.go" || good.File == nil || good.Failure != nil {
		t.Fatalf("good result = %#v", good)
	}
}

func TestParseSourcesUsesPhysicalPositionForLineDirectiveErrors(t *testing.T) {
	tests := []struct {
		name      string
		directive string
	}{
		{name: "line", directive: `//line C:\outside.go:900`},
		{name: "line and column", directive: `//line C:\outside.go:900:40`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, "bad.go", "package sample\n"+test.directive+"\nfunc broken( {\n")
			writeTestFile(t, root, "good.go", "package sample\nfunc good() {}\n")
			sources, err := Discover(root)
			if err != nil {
				t.Fatalf("Discover() error = %v", err)
			}

			results := ParseSources(sources)
			if len(results) != 2 || results[0].Failure == nil || results[1].File == nil {
				t.Fatalf("ParseSources() results = %#v, want failure followed by success", results)
			}
			failure := results[0].Failure
			wantPosition := Position{Line: 3, Column: 14}
			if failure.Path != "bad.go" || failure.Position != wantPosition {
				t.Fatalf("parse failure = %#v, want bad.go at %#v", failure, wantPosition)
			}
			if strings.Contains(failure.Message, `C:\outside.go`) || !strings.Contains(failure.Message, "bad.go:3:14") {
				t.Fatalf("parse failure message = %q, want physical root-relative position", failure.Message)
			}
		})
	}
}

func TestParseSourcesRejectsInvalidUTF8(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "invalid.go")
	if err := os.WriteFile(path, []byte{'p', 'a', 'c', 'k', 'a', 'g', 'e', ' ', 0xff}, 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	sources, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	results := ParseSources(sources)
	if len(results) != 1 || results[0].Failure == nil || results[0].Failure.Kind != FailureParse {
		t.Fatalf("ParseSources() results = %#v, want one parse failure", results)
	}
}

func TestAutomaticExceptionsSkipParsing(t *testing.T) {
	sources := []Source{
		{Path: "generated.go", Bytes: []byte("// Code generated by fixture. DO NOT EDIT.\npackage broken\nfunc (")},
		{Path: "vendor/dependency/broken.go", Bytes: []byte("not go")},
		{Path: "nested/testdata/broken.go", Bytes: []byte("not go")},
		{Path: "fixtures/broken.go", Bytes: []byte("not go")},
	}

	parsed := ParseSources(sources)
	for index, kind := range []ExceptionKind{ExceptionGenerated, ExceptionVendor, ExceptionFixture} {
		if parsed[index].AutomaticException == nil || parsed[index].AutomaticException.Kind != kind {
			t.Fatalf("parsed[%d] automatic exception = %#v, want %s", index, parsed[index].AutomaticException, kind)
		}
		if parsed[index].File != nil || parsed[index].Failure != nil {
			t.Fatalf("parsed[%d] was parsed despite automatic exception: %#v", index, parsed[index])
		}
	}
	if parsed[3].AutomaticException != nil || parsed[3].Failure == nil {
		t.Fatalf("fixtures path result = %#v, want ordinary parse failure", parsed[3])
	}
}

func TestAutomaticPathExceptionDoesNotHideInvalidUTF8(t *testing.T) {
	parsed := ParseSources([]Source{{Path: "vendor/dependency/invalid.go", Bytes: []byte{0xff}}})
	if len(parsed) != 1 || parsed[0].AutomaticException != nil || parsed[0].Failure == nil || parsed[0].Failure.Kind != FailureParse {
		t.Fatalf("invalid UTF-8 automatic candidate = %#v, want fail-closed parse failure", parsed)
	}
}

func TestGeneratedHeaderMustUseStandardFormBeforePackage(t *testing.T) {
	sources := []Source{
		{Path: "valid.go", Bytes: []byte("// Copyright\n// Code generated by tool. DO NOT EDIT.\npackage sample\n")},
		{Path: "after.go", Bytes: []byte("package sample\n// Code generated by tool. DO NOT EDIT.\n")},
		{Path: "near.go", Bytes: []byte("// code generated by tool. DO NOT EDIT.\npackage sample\n")},
		{Path: "after_code.go", Bytes: []byte("var value = 1\n// Code generated by tool. DO NOT EDIT.\npackage sample\n")},
	}

	parsed := ParseSources(sources)
	if parsed[0].AutomaticException == nil || parsed[0].AutomaticException.Kind != ExceptionGenerated {
		t.Fatalf("valid generated header was not classified: %#v", parsed[0])
	}
	for _, index := range []int{1, 2, 3} {
		if parsed[index].AutomaticException != nil {
			t.Fatalf("parsed[%d] automatic exception = %#v, want none", index, parsed[index].AutomaticException)
		}
	}
}

type unknownTypeDirEntry struct {
	name string
}

func (entry unknownTypeDirEntry) Name() string         { return entry.name }
func (unknownTypeDirEntry) IsDir() bool                { return false }
func (unknownTypeDirEntry) Type() fs.FileMode          { return 0 }
func (unknownTypeDirEntry) Info() (fs.FileInfo, error) { return nil, errors.New("not implemented") }

func writeTestFile(t *testing.T, root, relative, contents string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	return path
}

func requireSymlink(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		probeRoot := t.TempDir()
		probeTarget := writeTestFile(t, probeRoot, "target", "probe")
		probeLink := filepath.Join(probeRoot, "link")
		if err := os.Symlink(probeTarget, probeLink); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
}
