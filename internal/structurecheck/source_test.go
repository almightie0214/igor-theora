package structurecheck

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestDiscoverReadsOnlyListedGoSources(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		".theora/tool.go":  "package tool\n",
		"nested/a_test.go": "package nested\n",
		"nested/note.txt":  "not Go\n",
		"unlisted.go":      "not Go\n",
		"z.go":             "//go:build windows\n\npackage sample\n",
	} {
		writeTestFile(t, root, name, body)
	}

	sources, err := Discover(root, []string{".theora/tool.go", "nested/a_test.go", "nested/note.txt", "z.go"})
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	var got []string
	for _, source := range sources {
		got = append(got, source.Path)
	}
	want := []string{".theora/tool.go", "nested/a_test.go", "z.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover() paths = %v, want %v", got, want)
	}
	if sources[0].Test || !sources[1].Test || sources[2].Test {
		t.Fatal("test source classification lost", sources)
	}
}

func TestDiscoverReturnsTypedRootError(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")

	_, err := Discover(root, nil)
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

	sources, err := Discover(root, []string{"linked.go"})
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

	_, err := Discover(root, []string{"linked.go"})
	var discoveryErr *DiscoveryError
	if !errors.As(err, &discoveryErr) || discoveryErr.Path != "linked.go" || discoveryErr.Op != "validate symlink" {
		t.Fatalf("Discover() error = %#v, want linked.go validation failure", err)
	}
}

func TestDiscoverAcceptsFileSymlinkWithinRoot(t *testing.T) {
	requireSymlink(t)
	root := t.TempDir()
	body := "package sample\n"
	target := writeTestFile(t, root, ".relay/source.go", body)
	if err := os.Symlink(target, filepath.Join(root, "alias.go")); err != nil {
		t.Fatalf("Symlink() error = %v", err)
	}

	sources, err := Discover(root, []string{"alias.go"})
	if err != nil || len(sources) != 1 || sources[0].Path != "alias.go" || string(sources[0].Bytes) != body {
		t.Fatalf("Discover() = %v, %v; want alias.go with target bytes", sources, err)
	}
}

func TestParseSourcesPreservesSuccessAndTypedFailure(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "bad.go", "package sample\nfunc broken( {\n")
	writeTestFile(t, root, "good.go", "package sample\nfunc good() {}\n")
	sources, err := Discover(root, []string{"bad.go", "good.go"})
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
			sources, err := Discover(root, []string{"bad.go", "good.go"})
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

	sources, err := Discover(root, []string{"invalid.go"})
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
