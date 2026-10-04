package studio

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxProjectSourceHits           = 8
	MaxProjectSourceQueryBytes     = 512
	MaxProjectSourceReadBytes      = 16 * 1024
	ProjectSourceByteUnit          = "utf8-byte"
	ProjectSourceNotAvailable      = "source not available"
	ProjectSourceIndexUnavailable  = "index_unavailable"
	projectSourceExcerptBytes      = 512
	projectSourceDiagnosticMissing = "missing"
	projectSourceDiagnosticForeign = "foreign"
	projectSourceDiagnosticRevoked = "revoked"
	projectSourceDiagnosticStale   = "stale"
	projectSourceDiagnosticRange   = "range"
)

type ProjectSourceQuery struct {
	Project string
	Run     AgentRunID
	Query   string
	Limit   int
}

type ProjectSourceHit struct {
	Source           string   `json:"source"`
	Kind             string   `json:"kind"`
	Lineage          string   `json:"lineage"`
	Title            string   `json:"title,omitempty"`
	Revision         [32]byte `json:"revision"`
	ProjectionDigest [32]byte `json:"projection_digest"`
	Size             int      `json:"size"`
	Excerpt          string   `json:"excerpt"`
	Score            float64  `json:"score"`
}

type ProjectSourceSearchResult struct {
	Hits        []ProjectSourceHit `json:"hits"`
	Degraded    bool               `json:"degraded"`
	Degradation string             `json:"degradation,omitempty"`
}

type ProjectSourceRead struct {
	Observation      string   `json:"observation,omitempty"`
	Source           string   `json:"source"`
	Revision         [32]byte `json:"revision"`
	ProjectionDigest [32]byte `json:"projection_digest"`
	DeliveredDigest  [32]byte `json:"delivered_digest"`
	Unit             string   `json:"unit"`
	Start            int      `json:"start"`
	End              int      `json:"end"`
	Size             int      `json:"size"`
	Content          string   `json:"content"`
}

type projectSourceDocument struct {
	source, kind, lineage, title string
	revision, digest             [32]byte
	metadata, projection         []byte
}

type projectSourceMatch struct {
	document projectSourceDocument
	rank     int
	score    float64
}

// ResolveProjectSources is the single read-only Resolver used by explicit
// context.search and by later automatic context selection. Project is supplied
// by trusted composition, never by model arguments.
func (s *Store) ResolveProjectSources(ctx context.Context, query ProjectSourceQuery) (ProjectSourceSearchResult, error) {
	if !validKey(query.Project) || strings.TrimSpace(query.Query) == "" || len(query.Query) > MaxProjectSourceQueryBytes || !utf8.ValidString(query.Query) || query.Limit < 1 || query.Limit > MaxProjectSourceHits {
		return ProjectSourceSearchResult{}, ErrConflict
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return ProjectSourceSearchResult{}, err
	}
	defer conn.Close()
	matches, err := directProjectSourceMatches(ctx, conn, query)
	if err != nil {
		return ProjectSourceSearchResult{}, err
	}
	degraded := false
	if ftsQuery := projectSourceFTSQuery(query.Query); ftsQuery != "" {
		degraded = addAuthorizedFTSMatches(ctx, conn, query, ftsQuery, matches) != nil
	}
	ranked := make([]projectSourceMatch, 0, len(matches))
	for _, match := range matches {
		ranked = append(ranked, match)
	}
	slices.SortFunc(ranked, func(a, b projectSourceMatch) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.score, b.score), cmp.Compare(a.document.source, b.document.source))
	})
	hits := make([]ProjectSourceHit, 0, min(query.Limit, len(ranked)))
	for _, match := range ranked[:min(query.Limit, len(ranked))] {
		doc := match.document
		hits = append(hits, ProjectSourceHit{Source: doc.source, Kind: doc.kind, Lineage: doc.lineage, Title: doc.title, Revision: doc.revision, ProjectionDigest: doc.digest, Size: len(doc.projection), Excerpt: projectSourceExcerpt(doc.projection), Score: match.score})
	}
	result := ProjectSourceSearchResult{Hits: hits, Degraded: degraded}
	if degraded {
		result.Degradation = ProjectSourceIndexUnavailable
	}
	return result, nil
}

func directProjectSourceMatches(ctx context.Context, conn *sql.Conn, query ProjectSourceQuery) (map[string]projectSourceMatch, error) {
	lineage := LearningScopeLineage(query.Run)
	rows, err := conn.QueryContext(ctx, `SELECT s.source_id,s.kind,s.lineage,s.revision,s.title,s.metadata,s.projection,s.projection_digest
		FROM studio_project_sources s JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id
		WHERE s.project=? AND s.project_readable=1 AND h.state='available' AND (s.kind!='work' OR s.lineage=?)
		AND (s.source_id=? OR instr(lower(s.lineage),lower(?))>0 OR instr(lower(s.title||' '||CAST(s.metadata AS TEXT)),lower(?))>0)
		ORDER BY s.source_id LIMIT ?`, query.Project, lineage, query.Query, query.Query, query.Query, query.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make(map[string]projectSourceMatch)
	for rows.Next() {
		doc, scanErr := scanProjectSourceDocument(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		rank := 2
		if doc.source == query.Query {
			rank = 0
		} else if strings.Contains(strings.ToLower(doc.lineage), strings.ToLower(query.Query)) {
			rank = 1
		}
		matches[doc.source] = projectSourceMatch{document: doc, rank: rank}
	}
	return matches, rows.Err()
}

func addAuthorizedFTSMatches(ctx context.Context, conn *sql.Conn, query ProjectSourceQuery, ftsQuery string, matches map[string]projectSourceMatch) error {
	lineage := LearningScopeLineage(query.Run)
	rows, err := conn.QueryContext(ctx, `SELECT s.source_id,s.kind,s.lineage,s.revision,s.title,s.metadata,s.projection,s.projection_digest,0.0
		FROM studio_project_source_fts JOIN studio_project_sources s ON s.source_id=studio_project_source_fts.source_id
		JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id
		WHERE studio_project_source_fts MATCH ? AND studio_project_source_fts.project=? AND s.project_readable=1 AND h.state='available' AND (s.kind!='work' OR s.lineage=?)
		ORDER BY s.source_id LIMIT ?`, ftsQuery, query.Project, lineage, query.Limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		doc, score, scanErr := scanProjectSourceMatch(rows)
		if scanErr != nil {
			return scanErr
		}
		if prior, found := matches[doc.source]; !found || prior.rank > 3 {
			matches[doc.source] = projectSourceMatch{document: doc, rank: 3, score: score}
		}
	}
	return rows.Err()
}

type rowScanner interface{ Scan(...any) error }

func scanProjectSourceDocument(row rowScanner) (projectSourceDocument, error) {
	var doc projectSourceDocument
	var revision, digest []byte
	if err := row.Scan(&doc.source, &doc.kind, &doc.lineage, &revision, &doc.title, &doc.metadata, &doc.projection, &digest); err != nil || len(revision) != sha256.Size || !equalProjectSourceDigest(digest, sha256.Sum256(doc.projection)) {
		return projectSourceDocument{}, errors.Join(ErrConflict, err)
	}
	copy(doc.revision[:], revision)
	copy(doc.digest[:], digest)
	return doc, nil
}

func scanProjectSourceMatch(row rowScanner) (projectSourceDocument, float64, error) {
	var doc projectSourceDocument
	var revision, digest []byte
	var score float64
	if err := row.Scan(&doc.source, &doc.kind, &doc.lineage, &revision, &doc.title, &doc.metadata, &doc.projection, &digest, &score); err != nil || len(revision) != sha256.Size || !equalProjectSourceDigest(digest, sha256.Sum256(doc.projection)) {
		return projectSourceDocument{}, 0, errors.Join(ErrConflict, err)
	}
	copy(doc.revision[:], revision)
	copy(doc.digest[:], digest)
	return doc, score, nil
}

func projectSourceFTSQuery(query string) string {
	parts := make([]string, 0, len(strings.Fields(query)))
	for part := range strings.FieldsSeq(query) {
		folded := strings.ToLower(strings.Trim(part, "\"'.,:;!?()[]{}<>"))
		if len(folded) < 2 || projectSourceStopWord(folded) {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(folded, `"`, `""`)+`"`)
	}
	return strings.Join(parts, " OR ")
}

func projectSourceStopWord(word string) bool {
	switch word {
	case "a", "an", "and", "are", "for", "in", "is", "of", "on", "or", "the", "to", "with":
		return true
	default:
		return false
	}
}

func projectSourceExcerpt(projection []byte) string {
	end := min(len(projection), projectSourceExcerptBytes)
	for end > 0 && !utf8.Valid(projection[:end]) {
		end--
	}
	return string(projection[:end])
}

type projectSourceUnavailableError struct{ category string }

func (e *projectSourceUnavailableError) Error() string { return ProjectSourceNotAvailable }

// ProjectSourceDiagnostic is owner-only diagnostics. Its fixed category is
// never included in Tool output or model-visible errors.
func ProjectSourceDiagnostic(err error) string {
	if sourceErr, ok := errors.AsType[*projectSourceUnavailableError](err); ok {
		return sourceErr.category
	}
	return ""
}

func (s *Store) readProjectSource(ctx context.Context, project, source string, offset, limit int) (ProjectSourceRead, error) {
	if !validProjectSourceHandle(source) {
		return ProjectSourceRead{}, &projectSourceUnavailableError{category: projectSourceDiagnosticMissing}
	}
	var read ProjectSourceRead
	var projection, revision, digest []byte
	err := s.db.QueryRowContext(ctx, `SELECT s.projection,s.revision,s.projection_digest FROM studio_project_sources s JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id WHERE s.source_id=? AND s.project=? AND s.project_readable=1 AND h.state='available'`, source, project).Scan(&projection, &revision, &digest)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectSourceRead{}, s.classifyUnavailableProjectSource(ctx, project, source)
	}
	if err != nil || len(revision) != sha256.Size || !equalProjectSourceDigest(digest, sha256.Sum256(projection)) {
		return ProjectSourceRead{}, errors.Join(ErrConflict, err)
	}
	if offset < 0 || limit < 1 || limit > MaxProjectSourceReadBytes || offset > len(projection) || limit > len(projection)-offset || !utf8.Valid(projection[:offset]) || !utf8.Valid(projection[:offset+limit]) {
		return ProjectSourceRead{}, &projectSourceUnavailableError{category: projectSourceDiagnosticRange}
	}
	delivered := projection[offset : offset+limit]
	read = ProjectSourceRead{Source: source, Unit: ProjectSourceByteUnit, Start: offset, End: offset + limit, Size: len(projection), Content: string(delivered), DeliveredDigest: sha256.Sum256(delivered)}
	copy(read.Revision[:], revision)
	copy(read.ProjectionDigest[:], digest)
	return read, nil
}

func (s *Store) classifyUnavailableProjectSource(ctx context.Context, project, source string) error {
	var foundProject, kind, lineage string
	err := s.db.QueryRowContext(ctx, `SELECT project,kind,lineage FROM studio_project_sources WHERE source_id=?`, source).Scan(&foundProject, &kind, &lineage)
	if errors.Is(err, sql.ErrNoRows) {
		return &projectSourceUnavailableError{category: projectSourceDiagnosticMissing}
	}
	if err != nil {
		return err
	}
	if foundProject != project {
		return &projectSourceUnavailableError{category: projectSourceDiagnosticForeign}
	}
	var head, state string
	err = s.db.QueryRowContext(ctx, `SELECT coalesce(source_id,''),state FROM studio_project_source_heads WHERE project=? AND kind=? AND lineage=?`, project, kind, lineage).Scan(&head, &state)
	if err != nil || state == "revoked" {
		return &projectSourceUnavailableError{category: projectSourceDiagnosticRevoked}
	}
	if head != source {
		return &projectSourceUnavailableError{category: projectSourceDiagnosticStale}
	}
	return &projectSourceUnavailableError{category: projectSourceDiagnosticMissing}
}

func validProjectSourceHandle(source string) bool {
	raw, ok := strings.CutPrefix(source, "source-")
	if !ok || len(raw) != 32 {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

func encodeProjectSourceRead(read ProjectSourceRead) ([]byte, error) {
	raw, err := json.Marshal(read)
	if err != nil {
		return nil, fmt.Errorf("encode historical source: %w", err)
	}
	return raw, nil
}

// A public reopen still needs current authority even when its exact successful
// receipt exists. Failure receipts disclose no source and replay without reading
// again. Fresh calls use the ordinary intent and receipt writer in tools.go.
func (s *Store) authorizeProjectSourceReceipt(ctx context.Context, c ToolCall, result ToolResult) (ToolResult, error) {
	m, err := s.authorizeTool(ctx, c)
	if err != nil {
		return ToolResult{}, err
	}
	if result.Status == ToolSucceeded {
		if _, err = s.readProjectSource(ctx, m.Admission.Lane.Room.Project, c.Source, c.Offset, c.Limit); err != nil {
			denied := ToolResult{Run: c.Run, Invocation: c.Invocation, Call: c.ID}
			fileToolResult(c, &denied, nil, err)
			return denied, nil
		}
	}
	return result, nil
}
