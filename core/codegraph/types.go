// Package codegraph builds declaration-level dependency graphs, string reference indexes,
// and content-addressed caches for Go, TypeScript/JavaScript, and Python repositories.
package codegraph

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalidRoot         = errors.New("codegraph: invalid root directory")
	ErrInterpreterNotFound = errors.New("codegraph: language interpreter not found")
	ErrNoTSAnalyzerBuild   = errors.New("codegraph: embedded TS analyzer bundle not built")
)

type SourceSpec struct {
	Roots   []string `json:"roots,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

type DeclKind string

const (
	DeclFunc   DeclKind = "func"
	DeclMethod DeclKind = "method"
	DeclType   DeclKind = "type"
	DeclVar    DeclKind = "var"
	DeclInit   DeclKind = "init"
	DeclTest   DeclKind = "test"
)

type DeclID string // "<path>#<kind>:<qualname>"

type Decl struct {
	ID                DeclID   `json:"id"`
	File              string   `json:"file"`
	Language          string   `json:"language"` // "go" | "ts" | "python"
	Kind              DeclKind `json:"kind"`
	Name              string   `json:"name"`
	Receiver          string   `json:"receiver,omitempty"`
	BodyHash          string   `json:"body_hash"`
	SigHash           string   `json:"sig_hash"`
	Runner            string   `json:"runner,omitempty"`
	TestCase          string   `json:"test_case,omitempty"`
	DynamicTargets    []string `json:"dynamic_targets,omitempty"`
	UndeclaredDynamic bool     `json:"undeclared_dynamic,omitempty"`
}

type EdgeKind string

const (
	EdgeResolved           EdgeKind = "resolved"
	EdgeUnresolvedSameName EdgeKind = "unresolved_same_name"
	EdgeDynamicDeclared    EdgeKind = "dynamic_declared"
	EdgeDynamicMinimal     EdgeKind = "dynamic_minimal"
)

type Edge struct {
	From DeclID   `json:"from"`
	To   DeclID   `json:"to"`
	Kind EdgeKind `json:"kind"`
	Site string   `json:"site,omitempty"`
}

type Stats struct {
	Files                  int `json:"files"`
	CacheHits              int `json:"cache_hits"`
	Decls                  int `json:"decls"`
	ResolvedEdges          int `json:"resolved_edges"`
	UnresolvedSites        int `json:"unresolved_sites"`
	UndeclaredDynamicSites int `json:"undeclared_dynamic_sites"`
}

type UnresolvedSite struct {
	Site       string   `json:"site"`
	From       DeclID   `json:"from"`
	Language   string   `json:"language"`
	Name       string   `json:"name"`
	Candidates []DeclID `json:"candidates,omitempty"`
}

type UnresolvedResolver interface {
	Resolve(ctx context.Context, sites []UnresolvedSite) (map[string][]DeclID, error)
}

type BuildOptions struct {
	IdleTimeout time.Duration
	Clock       interface {
		Now() time.Time
		WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
	}
	Resolver UnresolvedResolver
	Prepared []PreparedDir
}

// PreparedDir is a dependency directory a prepare step linked into the root: Rel is the link's root-relative
// slash path and Target the archive directory the link must resolve to. Dependency reads may cross a link that
// resolves to its Target and read inside it, even where the Target lies under a path the analysis refuses.
type PreparedDir struct {
	Rel    string
	Target string
}

type Graph struct {
	Decls      map[DeclID]Decl     `json:"decls"`
	Forward    map[DeclID][]Edge   `json:"forward"`
	Reverse    map[DeclID][]Edge   `json:"reverse"`
	FileDecls  map[string][]DeclID `json:"file_decls"`
	StringRefs map[string][]DeclID `json:"string_refs"`
	Stats      Stats               `json:"stats"`

	jsonKeys     map[string]map[string]string
	filePatterns map[DeclID][]string
	assetImports map[DeclID][]string
}

type sourceFile struct {
	RelPath string
	Hash    string
	Bytes   []byte
}

type dynamicSite struct {
	From              DeclID   `json:"from"`
	Site              string   `json:"site,omitempty"`
	Declared          []string `json:"declared,omitempty"`
	Fallbacks         []DeclID `json:"fallbacks,omitempty"`
	FallbacksResolved bool     `json:"fallbacks_resolved,omitempty"`
}

type langOutput struct {
	CacheHits    int                 `json:"-"`
	Decls        []Decl              `json:"decls"`
	Edges        []Edge              `json:"edges"`
	Unresolved   []UnresolvedSite    `json:"unresolved,omitempty"`
	DynamicSites []dynamicSite       `json:"dynamic_sites,omitempty"`
	StringRefs   map[string][]DeclID `json:"string_refs,omitempty"`
	FilePatterns map[DeclID][]string `json:"file_patterns,omitempty"`
	AssetImports map[DeclID][]string `json:"asset_imports,omitempty"`
}
