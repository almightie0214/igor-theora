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
	"maps"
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
	documents, err := loadAuthorizedProjectSources(ctx, conn, query.Project)
	if err != nil {
		return ProjectSourceSearchResult{}, err
	}
	degraded := verifyProjectSourceIndex(ctx, conn, query.Project, documents) != nil
	matches := directProjectSourceMatches(documents, query.Query)
	if !degraded {
		degraded = addAuthorizedFTSMatches(ctx, conn, documents, query.Query, matches) != nil
	}
	ranked := slices.Collect(maps.Values(matches))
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

func loadAuthorizedProjectSources(ctx context.Context, conn *sql.Conn, project string) ([]projectSourceDocument, error) {
	rows, err := conn.QueryContext(ctx, `SELECT s.source_id,s.kind,s.lineage,s.revision,s.title,s.metadata,s.projection,s.projection_digest FROM studio_project_sources s JOIN studio_project_source_heads h ON h.project=s.project AND h.kind=s.kind AND h.lineage=s.lineage AND h.source_id=s.source_id WHERE s.project=? AND s.project_readable=1 AND h.state='available' ORDER BY s.source_id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var documents []projectSourceDocument
	for rows.Next() {
		var doc projectSourceDocument
		var revision, digest []byte
		if err = rows.Scan(&doc.source, &doc.kind, &doc.lineage, &revision, &doc.title, &doc.metadata, &doc.projection, &digest); err != nil || len(revision) != sha256.Size || len(digest) != sha256.Size || sha256.Sum256(doc.projection) != [32]byte(slicesToDigest(digest)) {
			return nil, errors.Join(ErrConflict, err)
		}
		copy(doc.revision[:], revision)
		copy(doc.digest[:], digest)
		documents = append(documents, doc)
	}
	return documents, rows.Err()
}

func slicesToDigest(raw []byte) (digest [32]byte) {
	copy(digest[:], raw)
	return digest
}

func verifyProjectSourceIndex(ctx context.Context, conn *sql.Conn, project string, documents []projectSourceDocument) error {
	rows, err := conn.QueryContext(ctx, `SELECT source_id FROM studio_project_source_fts WHERE project=? ORDER BY source_id`, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	indexed := make([]string, 0, len(documents))
	for rows.Next() {
		var source string
		if err = rows.Scan(&source); err != nil {
			return err
		}
		indexed = append(indexed, source)
	}
	if err = rows.Err(); err != nil || len(indexed) != len(documents) {
		return errors.Join(ErrConflict, err)
	}
	for i := range documents {
		if indexed[i] != documents[i].source {
			return ErrConflict
		}
	}
	return nil
}

func addAuthorizedFTSMatches(ctx context.Context, conn *sql.Conn, documents []projectSourceDocument, query string, matches map[string]projectSourceMatch) error {
	if _, err := conn.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS temp.studio_authorized_source_fts USING fts5(source_id UNINDEXED,kind,lineage UNINDEXED,title,metadata,projection,tokenize='unicode61')`); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM temp.studio_authorized_source_fts`); err != nil {
		return err
	}
	byID := make(map[string]projectSourceDocument, len(documents))
	for _, doc := range documents {
		byID[doc.source] = doc
		if _, err := conn.ExecContext(ctx, `INSERT INTO temp.studio_authorized_source_fts VALUES(?,?,?,?,?,?)`, doc.source, doc.kind, doc.lineage, doc.title, doc.metadata, doc.projection); err != nil {
			return err
		}
	}
	ftsQuery := projectSourceFTSQuery(query)
	if ftsQuery == "" {
		return nil
	}
	return addFTSProjectSourceMatches(ctx, conn, byID, ftsQuery, matches)
}

func directProjectSourceMatches(documents []projectSourceDocument, query string) map[string]projectSourceMatch {
	matches := make(map[string]projectSourceMatch)
	folded := strings.ToLower(query)
	for _, doc := range documents {
		rank := -1
		switch {
		case doc.source == query:
			rank = 0
		case strings.Contains(strings.ToLower(doc.lineage), folded):
			rank = 1
		case strings.Contains(strings.ToLower(doc.title+" "+string(doc.metadata)), folded):
			rank = 2
		}
		if rank >= 0 {
			matches[doc.source] = projectSourceMatch{document: doc, rank: rank}
		}
	}
	return matches
}

func addFTSProjectSourceMatches(ctx context.Context, conn *sql.Conn, byID map[string]projectSourceDocument, query string, matches map[string]projectSourceMatch) error {
	rows, err := conn.QueryContext(ctx, `SELECT source_id,bm25(studio_authorized_source_fts,0,1,2,3,4,5) FROM temp.studio_authorized_source_fts WHERE studio_authorized_source_fts MATCH ? ORDER BY 2,source_id`, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var source string
		var score float64
		if err = rows.Scan(&source, &score); err != nil {
			return err
		}
		doc, ok := byID[source]
		if !ok {
			return ErrConflict
		}
		if prior, found := matches[source]; !found || prior.rank > 3 {
			matches[source] = projectSourceMatch{document: doc, rank: 3, score: score}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return nil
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
	if err != nil || len(revision) != sha256.Size || len(digest) != sha256.Size || sha256.Sum256(projection) != slicesToDigest(digest) {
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
