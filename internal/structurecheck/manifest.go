package structurecheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const ExceptionManifestName = "structure-exceptions.json"

type ExceptionManifest struct {
	PolicyDigest string           `json:"policy_digest"`
	Entries      []ExceptionEntry `json:"entries"`
}

type ExceptionEntry struct {
	Path         string        `json:"path"`
	Symbol       string        `json:"symbol,omitempty"`
	Kind         ExceptionKind `json:"kind"`
	Metrics      []MetricKey   `json:"metrics"`
	Issue        string        `json:"issue,omitempty"`
	Reason       string        `json:"reason"`
	Alternatives string        `json:"alternatives,omitempty"`
	ReviewWhen   string        `json:"review_when"`
}

type ManifestError struct {
	Op  string
	Err error
}

func (e *ManifestError) Error() string {
	return fmt.Sprintf("%s %s: %v", e.Op, ExceptionManifestName, e.Err)
}

func (e *ManifestError) Unwrap() error {
	return e.Err
}

func ReadExceptionManifest(root string) (ExceptionManifest, error) {
	canonicalRoot, err := canonicalDirectory(root)
	if err != nil {
		return ExceptionManifest{}, &ManifestError{Op: "resolve root for", Err: err}
	}
	manifestPath := filepath.Join(canonicalRoot, ExceptionManifestName)
	info, err := os.Lstat(manifestPath)
	if errors.Is(err, os.ErrNotExist) {
		return ExceptionManifest{}, nil
	}
	if err != nil {
		return ExceptionManifest{}, &ManifestError{Op: "lstat", Err: err}
	}
	readPath := manifestPath
	expected := info
	if info.Mode()&os.ModeSymlink != 0 {
		readPath, err = filepath.EvalSymlinks(manifestPath)
		if err != nil {
			return ExceptionManifest{}, &ManifestError{Op: "resolve", Err: err}
		}
		if !pathWithinRoot(canonicalRoot, readPath) {
			return ExceptionManifest{}, &ManifestError{Op: "validate", Err: fmt.Errorf("target is outside root")}
		}
		expected, err = os.Stat(readPath)
		if err != nil {
			return ExceptionManifest{}, &ManifestError{Op: "stat", Err: err}
		}
	}
	contents, err := readSameRegularFile(readPath, expected)
	if err != nil {
		return ExceptionManifest{}, &ManifestError{Op: "read", Err: err}
	}
	manifest, err := decodeManifest(contents)
	if err != nil {
		return ExceptionManifest{}, &ManifestError{Op: "decode", Err: err}
	}
	return manifest, nil
}

func readSameRegularFile(path string, expected os.FileInfo) ([]byte, error) {
	if !expected.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(expected, opened) {
		return nil, fmt.Errorf("manifest changed during validation")
	}
	contents, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	closed, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(opened, closed) || opened.Size() != closed.Size() || !opened.ModTime().Equal(closed.ModTime()) {
		return nil, fmt.Errorf("manifest changed while being read")
	}
	return contents, nil
}

func decodeManifest(contents []byte) (ExceptionManifest, error) {
	if !utf8.Valid(contents) {
		return ExceptionManifest{}, fmt.Errorf("invalid UTF-8")
	}
	if err := validateManifestJSON(contents); err != nil {
		return ExceptionManifest{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	var manifest ExceptionManifest
	if err := decoder.Decode(&manifest); err != nil {
		return ExceptionManifest{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return ExceptionManifest{}, fmt.Errorf("multiple JSON values")
		}
		return ExceptionManifest{}, err
	}
	if err := validateCanonicalManifestKeys(contents); err != nil {
		return ExceptionManifest{}, err
	}
	if manifest.PolicyDigest == "" {
		return ExceptionManifest{}, fmt.Errorf("policy_digest must be a nonempty string")
	}
	if manifest.Entries == nil {
		manifest.Entries = []ExceptionEntry{}
	}
	return manifest, nil
}
