// Package corpus is seek's local library: every page, feed entry and
// discussion thread seek has read, stored as addressable passages with their
// sentence boundaries, surrounding context and provenance.
package corpus

import (
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	KindPara    = "para"
	KindList    = "list"
	KindCode    = "code"
	KindQuote   = "quote"
	KindComment = "comment"
	KindTable   = "table"
	// Q&A threads: the question as asked, and each answer to it.
	KindQuestion = "question"
	KindAnswer   = "answer"

	DocArticle = "article"
	DocThread  = "thread"

	SourcePage    = "page"
	SourceFeed    = "feed"
	SourceSitemap = "sitemap"
	SourceWeb     = "web"

	// DiscoveredSourceURL is the built-in source that owns everything seek
	// read on its own while answering a question.
	DiscoveredSourceURL = "seek:discovered"
)

type Source struct {
	ID          int64     `json:"id"`
	Kind        string    `json:"kind"`
	URL         string    `json:"url"`
	Title       string    `json:"title"`
	AddedAt     time.Time `json:"added_at"`
	RefreshedAt time.Time `json:"refreshed_at"`
	Documents   int       `json:"documents"`
	Passages    int       `json:"passages"`
}

type Document struct {
	ID          int64
	SourceID    int64
	URL         string
	Kind        string
	Title       string
	Author      string
	Site        string
	License     string
	PublishedAt time.Time
	FetchedAt   time.Time
	ContentHash string
	Version     int
}

type Passage struct {
	ID            int64
	DocID         int64
	Ordinal       int
	Group         int
	ParentOrdinal int
	Kind          string
	Heading       string
	Author        string
	Permalink     string
	Text          string
	Sentences     []Span
	TextHash      string
}

// Sentence returns the text of the idx-th sentence, or "" when out of range.
func (p *Passage) Sentence(idx int) string {
	if p == nil || idx < 0 || idx >= len(p.Sentences) {
		return ""
	}
	span := p.Sentences[idx]
	if span.Start < 0 || span.End > len(p.Text) || span.Start >= span.End {
		return ""
	}
	return p.Text[span.Start:span.End]
}

type NewDocument struct {
	URL         string
	Kind        string
	Title       string
	Author      string
	Site        string
	License     string // content licence when the source states one
	PublishedAt time.Time
	Passages    []NewPassage
}

type NewPassage struct {
	Group         int
	ParentOrdinal int
	Kind          string
	Heading       string
	Author        string
	Permalink     string
	Text          string
}

type UpsertResult struct {
	DocID    int64
	Created  bool
	Changed  bool
	Version  int
	Passages int
}

type Stats struct {
	Sources   int            `json:"sources"`
	Documents int            `json:"documents"`
	Passages  int            `json:"passages"`
	Embedded  map[string]int `json:"embedded"`
}

type LexicalHit struct {
	PassageID int64
	Score     float64
}

type Store struct {
	db      *sql.DB
	path    string
	writeMu sync.Mutex

	vecMu    sync.Mutex
	vecCache map[string]*cachedVectors
}

type cachedVectors struct {
	signature string
	set       *VectorSet
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("corpus database path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create corpus directory: %w", err)
	}

	params := url.Values{}
	for _, pragma := range []string{"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"} {
		params.Add("_pragma", pragma)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+params.Encode())
	if err != nil {
		return nil, fmt.Errorf("open corpus database: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize corpus schema: %w", err)
	}
	return &Store{db: db, path: path, vecCache: map[string]*cachedVectors{}}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Path() string { return s.path }

// EnsureSource creates the source if needed and returns its id.
func (s *Store) EnsureSource(kind, sourceURL, title string) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	_, err := s.db.Exec(`
		INSERT INTO sources(kind, url, title) VALUES(?, ?, ?)
		ON CONFLICT(url) DO UPDATE SET
			refreshed_at = CURRENT_TIMESTAMP,
			title = CASE WHEN excluded.title != '' THEN excluded.title ELSE sources.title END`,
		kind, sourceURL, title)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRow(`SELECT id FROM sources WHERE url = ?`, sourceURL).Scan(&id)
	return id, err
}

// DiscoveredSource returns the id of the built-in "read while answering" source.
func (s *Store) DiscoveredSource() (int64, error) {
	return s.EnsureSource(SourceWeb, DiscoveredSourceURL, "Read while answering")
}

// UpsertDocument stores a document version. Unchanged content only refreshes
// the fetch time; changed content replaces the passages and bumps the version,
// so a passage id always refers to one immutable piece of text.
func (s *Store) UpsertDocument(sourceID int64, doc NewDocument) (UpsertResult, error) {
	doc.URL = strings.TrimSpace(doc.URL)
	if doc.URL == "" {
		return UpsertResult{}, errors.New("document URL is empty")
	}
	passages := cleanPassages(doc.Passages)
	if len(passages) == 0 {
		return UpsertResult{}, errors.New("document has no readable passages")
	}
	if doc.Kind == "" {
		doc.Kind = DocArticle
	}
	hash := contentHash(passages)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return UpsertResult{}, err
	}
	defer tx.Rollback()

	var (
		result       UpsertResult
		existingHash string
		ownerKind    string
	)
	err = tx.QueryRow(`
		SELECT d.id, d.content_hash, d.version, s.kind
		FROM documents d JOIN sources s ON s.id = d.source_id
		WHERE d.url = ?`, doc.URL).Scan(&result.DocID, &existingHash, &result.Version, &ownerKind)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		result.Created = true
		result.Changed = true
		result.Version = 1
		res, err := tx.Exec(`
			INSERT INTO documents(source_id, url, kind, title, author, site, license, published_at, content_hash, version)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
			sourceID, doc.URL, doc.Kind, doc.Title, doc.Author, doc.Site, doc.License, nullTime(doc.PublishedAt), hash)
		if err != nil {
			return UpsertResult{}, err
		}
		if result.DocID, err = res.LastInsertId(); err != nil {
			return UpsertResult{}, err
		}
	case err != nil:
		return UpsertResult{}, err
	default:
		// An explicitly pulled source adopts documents seek found on its own.
		adopt := ownerKind == SourceWeb
		if existingHash == hash {
			if _, err := tx.Exec(`
				UPDATE documents SET fetched_at = CURRENT_TIMESTAMP,
					source_id = CASE WHEN ? THEN ? ELSE source_id END
				WHERE id = ?`, adopt, sourceID, result.DocID); err != nil {
				return UpsertResult{}, err
			}
			if err := tx.QueryRow(`SELECT COUNT(*) FROM passages WHERE doc_id = ?`, result.DocID).Scan(&result.Passages); err != nil {
				return UpsertResult{}, err
			}
			return result, tx.Commit()
		}
		result.Changed = true
		result.Version++
		if _, err := tx.Exec(`DELETE FROM passages WHERE doc_id = ?`, result.DocID); err != nil {
			return UpsertResult{}, err
		}
		if _, err := tx.Exec(`
			UPDATE documents SET kind = ?, title = ?, author = ?, site = ?, license = ?, published_at = ?,
				fetched_at = CURRENT_TIMESTAMP, content_hash = ?, version = ?,
				source_id = CASE WHEN ? THEN ? ELSE source_id END
			WHERE id = ?`,
			doc.Kind, doc.Title, doc.Author, doc.Site, doc.License, nullTime(doc.PublishedAt), hash, result.Version,
			adopt, sourceID, result.DocID); err != nil {
			return UpsertResult{}, err
		}
	}

	insertPassage, err := tx.Prepare(`
		INSERT INTO passages(doc_id, ordinal, grp, parent_ordinal, kind, heading, author, permalink, text, sentences, text_hash)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return UpsertResult{}, err
	}
	defer insertPassage.Close()
	insertFTS, err := tx.Prepare(`INSERT INTO passages_fts(rowid, text, heading, title) VALUES(?, ?, ?, ?)`)
	if err != nil {
		return UpsertResult{}, err
	}
	defer insertFTS.Close()

	for ordinal, passage := range passages {
		sentences, err := json.Marshal(SplitSentences(passage.Text, passage.Kind))
		if err != nil {
			return UpsertResult{}, err
		}
		res, err := insertPassage.Exec(result.DocID, ordinal, passage.Group, passage.ParentOrdinal, passage.Kind,
			passage.Heading, passage.Author, passage.Permalink, passage.Text, string(sentences), TextHash(passage.Text))
		if err != nil {
			return UpsertResult{}, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return UpsertResult{}, err
		}
		if _, err := insertFTS.Exec(id, passage.Text, passage.Heading, doc.Title); err != nil {
			return UpsertResult{}, err
		}
	}
	result.Passages = len(passages)
	return result, tx.Commit()
}

func cleanPassages(in []NewPassage) []NewPassage {
	// Dropping empty passages shifts ordinals, so parent links are remapped.
	remap := make(map[int]int, len(in))
	out := make([]NewPassage, 0, len(in))
	for idx, passage := range in {
		passage.Text = strings.TrimSpace(strings.ToValidUTF8(passage.Text, ""))
		if passage.Text == "" {
			continue
		}
		if passage.Kind == "" {
			passage.Kind = KindPara
		}
		remap[idx] = len(out)
		out = append(out, passage)
	}
	for idx := range out {
		if parent, ok := remap[out[idx].ParentOrdinal]; ok && out[idx].ParentOrdinal >= 0 {
			out[idx].ParentOrdinal = parent
		} else {
			out[idx].ParentOrdinal = -1
		}
	}
	return out
}

func contentHash(passages []NewPassage) string {
	h := sha256.New()
	for _, passage := range passages {
		h.Write([]byte(passage.Kind))
		h.Write([]byte{0})
		h.Write([]byte(passage.Text))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// TextHash identifies a passage's wording regardless of case and spacing, so
// syndicated or copied text collapses to one piece of evidence.
func TextHash(text string) string {
	normalized := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:12])
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func (s *Store) Sources() ([]Source, error) {
	rows, err := s.db.Query(`
		SELECT s.id, s.kind, s.url, s.title, s.added_at, s.refreshed_at,
			(SELECT COUNT(*) FROM documents d WHERE d.source_id = s.id),
			(SELECT COUNT(*) FROM passages p JOIN documents d ON d.id = p.doc_id WHERE d.source_id = s.id)
		FROM sources s
		ORDER BY s.kind = 'web', s.refreshed_at DESC, s.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sources []Source
	for rows.Next() {
		var src Source
		if err := rows.Scan(&src.ID, &src.Kind, &src.URL, &src.Title, &src.AddedAt, &src.RefreshedAt, &src.Documents, &src.Passages); err != nil {
			return nil, err
		}
		sources = append(sources, src)
	}
	return sources, rows.Err()
}

// RemoveSource deletes a source by id or URL, along with everything it owns.
func (s *Store) RemoveSource(ref string) (Source, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	var src Source
	err := s.db.QueryRow(`SELECT id, kind, url, title FROM sources WHERE url = ? OR CAST(id AS TEXT) = ?`, ref, ref).
		Scan(&src.ID, &src.Kind, &src.URL, &src.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return src, fmt.Errorf("no source matches %q", ref)
	}
	if err != nil {
		return src, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM documents WHERE source_id = ?`, src.ID).Scan(&src.Documents); err != nil {
		return src, err
	}
	// Delete passages explicitly so the FTS trigger fires for each row.
	tx, err := s.db.Begin()
	if err != nil {
		return src, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM passages WHERE doc_id IN (SELECT id FROM documents WHERE source_id = ?)`, src.ID); err != nil {
		return src, err
	}
	if _, err := tx.Exec(`DELETE FROM sources WHERE id = ?`, src.ID); err != nil {
		return src, err
	}
	return src, tx.Commit()
}

func (s *Store) Stats() (Stats, error) {
	stats := Stats{Embedded: map[string]int{}}
	err := s.db.QueryRow(`
		SELECT (SELECT COUNT(*) FROM sources), (SELECT COUNT(*) FROM documents), (SELECT COUNT(*) FROM passages)`).
		Scan(&stats.Sources, &stats.Documents, &stats.Passages)
	if err != nil {
		return stats, err
	}
	rows, err := s.db.Query(`SELECT model, COUNT(*) FROM embeddings GROUP BY model`)
	if err != nil {
		return stats, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			model string
			count int
		)
		if err := rows.Scan(&model, &count); err != nil {
			return stats, err
		}
		stats.Embedded[model] = count
	}
	return stats, rows.Err()
}

// HasDocument reports whether a URL is already in the corpus and when it was
// last fetched.
func (s *Store) HasDocument(docURL string) (bool, time.Time, error) {
	var fetched time.Time
	err := s.db.QueryRow(`SELECT fetched_at FROM documents WHERE url = ?`, docURL).Scan(&fetched)
	if errors.Is(err, sql.ErrNoRows) {
		return false, time.Time{}, nil
	}
	return err == nil, fetched, err
}

// SearchLexical runs an FTS5 MATCH expression and returns passages ranked by
// BM25 (higher score is better).
func (s *Store) SearchLexical(match string, limit int) ([]LexicalHit, error) {
	if strings.TrimSpace(match) == "" || limit <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`
		SELECT rowid, -bm25(passages_fts, 1.0, 0.5, 0.35)
		FROM passages_fts WHERE passages_fts MATCH ?
		ORDER BY bm25(passages_fts, 1.0, 0.5, 0.35) LIMIT ?`, match, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hits []LexicalHit
	for rows.Next() {
		var hit LexicalHit
		if err := rows.Scan(&hit.PassageID, &hit.Score); err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

// TermFrequency returns how many passages contain a term, and the corpus size.
func (s *Store) TermFrequency(terms []string) (map[string]int, int, error) {
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM passages`).Scan(&total); err != nil {
		return nil, 0, err
	}
	out := make(map[string]int, len(terms))
	for _, term := range terms {
		var count int
		match := `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM passages_fts WHERE passages_fts MATCH ?`, match).Scan(&count); err != nil {
			return nil, 0, err
		}
		out[term] = count
	}
	return out, total, nil
}

// RecordDiscovery remembers that the web was read for a question, so a
// similar question soon after is answered from the corpus instead.
func (s *Store) RecordDiscovery(question string, stems []string) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err := s.db.Exec(`INSERT INTO discoveries(question, stems) VALUES(?, ?)`, question, strings.Join(stems, " "))
	return err
}

// RecentDiscoveries returns the stem sets of questions the web was read for
// since the given time, newest first.
func (s *Store) RecentDiscoveries(since time.Time) ([][]string, error) {
	rows, err := s.db.Query(`SELECT stems FROM discoveries WHERE at >= ? ORDER BY id DESC LIMIT 500`, since.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]string
	for rows.Next() {
		var stems string
		if err := rows.Scan(&stems); err != nil {
			return nil, err
		}
		out = append(out, strings.Fields(stems))
	}
	return out, rows.Err()
}

const passageColumns = `id, doc_id, ordinal, grp, parent_ordinal, kind, heading, author, permalink, text, sentences, text_hash`

func scanPassage(scanner interface{ Scan(...any) error }) (*Passage, error) {
	var (
		p         Passage
		sentences string
	)
	if err := scanner.Scan(&p.ID, &p.DocID, &p.Ordinal, &p.Group, &p.ParentOrdinal, &p.Kind, &p.Heading,
		&p.Author, &p.Permalink, &p.Text, &sentences, &p.TextHash); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(sentences), &p.Sentences); err != nil {
		return nil, fmt.Errorf("decode sentence spans for passage %d: %w", p.ID, err)
	}
	return &p, nil
}

func (s *Store) Passages(ids []int64) (map[int64]*Passage, error) {
	out := make(map[int64]*Passage, len(ids))
	for _, chunk := range chunkIDs(ids, 400) {
		rows, err := s.db.Query(`SELECT `+passageColumns+` FROM passages WHERE id IN (`+placeholders(len(chunk))+`)`, anySlice(chunk)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			p, err := scanPassage(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out[p.ID] = p
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) Passage(id int64) (*Passage, error) {
	p, err := scanPassage(s.db.QueryRow(`SELECT `+passageColumns+` FROM passages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("passage %d not found", id)
	}
	return p, err
}

// PassageAt returns the passage at an ordinal within a document, or nil.
func (s *Store) PassageAt(docID int64, ordinal int) (*Passage, error) {
	if ordinal < 0 {
		return nil, nil
	}
	p, err := scanPassage(s.db.QueryRow(`SELECT `+passageColumns+` FROM passages WHERE doc_id = ? AND ordinal = ?`, docID, ordinal))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

// DocumentPassages returns every passage of a document in reading order.
func (s *Store) DocumentPassages(docID int64) ([]*Passage, error) {
	rows, err := s.db.Query(`SELECT `+passageColumns+` FROM passages WHERE doc_id = ? ORDER BY ordinal`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Passage
	for rows.Next() {
		p, err := scanPassage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Documents(ids []int64) (map[int64]*Document, error) {
	out := make(map[int64]*Document, len(ids))
	for _, chunk := range chunkIDs(ids, 400) {
		rows, err := s.db.Query(`
			SELECT id, source_id, url, kind, title, author, site, license, published_at, fetched_at, content_hash, version
			FROM documents WHERE id IN (`+placeholders(len(chunk))+`)`, anySlice(chunk)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var (
				d         Document
				published sql.NullTime
			)
			if err := rows.Scan(&d.ID, &d.SourceID, &d.URL, &d.Kind, &d.Title, &d.Author, &d.Site, &d.License, &published,
				&d.FetchedAt, &d.ContentHash, &d.Version); err != nil {
				rows.Close()
				return nil, err
			}
			if published.Valid {
				d.PublishedAt = published.Time
			}
			out[d.ID] = &d
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RecentDocuments lists the most recently fetched documents, optionally for
// one source (sourceID 0 means all).
func (s *Store) RecentDocuments(sourceID int64, limit int) ([]*Document, error) {
	rows, err := s.db.Query(`
		SELECT id FROM documents WHERE (? = 0 OR source_id = ?) ORDER BY fetched_at DESC, id DESC LIMIT ?`,
		sourceID, sourceID, limit)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	docs, err := s.Documents(ids)
	if err != nil {
		return nil, err
	}
	out := make([]*Document, 0, len(ids))
	for _, id := range ids {
		if doc := docs[id]; doc != nil {
			out = append(out, doc)
		}
	}
	return out, nil
}

// ---- embeddings ----

// VectorSet is an in-memory snapshot of every embedding for one model. Vectors
// are unit length, so a dot product is the cosine similarity.
type VectorSet struct {
	Dim   int
	IDs   []int64
	Data  []float32
	index map[int64]int
}

func (v *VectorSet) Len() int {
	if v == nil {
		return 0
	}
	return len(v.IDs)
}

func (v *VectorSet) Get(id int64) []float32 {
	if v == nil {
		return nil
	}
	idx, ok := v.index[id]
	if !ok {
		return nil
	}
	return v.Data[idx*v.Dim : (idx+1)*v.Dim]
}

func (v *VectorSet) At(idx int) []float32 {
	return v.Data[idx*v.Dim : (idx+1)*v.Dim]
}

// PutEmbeddings stores unit-normalised vectors for passages.
func (s *Store) PutEmbeddings(model string, vectors map[int64][]float32) error {
	if len(vectors) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT OR REPLACE INTO embeddings(passage_id, model, dim, vec) VALUES(?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	ids := make([]int64, 0, len(vectors))
	for id := range vectors {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		vec := Normalize(vectors[id])
		if len(vec) == 0 {
			continue
		}
		// A passage may have been replaced while its text was being embedded.
		if _, err := stmt.Exec(id, model, len(vec), encodeVector(vec)); err != nil {
			if strings.Contains(err.Error(), "FOREIGN KEY") {
				continue
			}
			return err
		}
	}
	return tx.Commit()
}

// Vectors returns all embeddings for a model, cached until the table changes.
func (s *Store) Vectors(model string) (*VectorSet, error) {
	var signature string
	if err := s.db.QueryRow(`
		SELECT COUNT(*) || ':' || COALESCE(SUM(passage_id), 0) FROM embeddings WHERE model = ?`, model).Scan(&signature); err != nil {
		return nil, err
	}

	s.vecMu.Lock()
	defer s.vecMu.Unlock()
	if cached := s.vecCache[model]; cached != nil && cached.signature == signature {
		return cached.set, nil
	}

	rows, err := s.db.Query(`SELECT passage_id, dim, vec FROM embeddings WHERE model = ? ORDER BY passage_id`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	set := &VectorSet{index: map[int64]int{}}
	for rows.Next() {
		var (
			id  int64
			dim int
			raw []byte
		)
		if err := rows.Scan(&id, &dim, &raw); err != nil {
			return nil, err
		}
		if dim <= 0 || len(raw) != dim*4 {
			continue
		}
		if set.Dim == 0 {
			set.Dim = dim
		}
		if dim != set.Dim {
			continue
		}
		set.index[id] = len(set.IDs)
		set.IDs = append(set.IDs, id)
		set.Data = appendVector(set.Data, raw)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.vecCache[model] = &cachedVectors{signature: signature, set: set}
	return set, nil
}

// PendingEmbedding is a passage that has no vector for a model yet.
type PendingEmbedding struct {
	PassageID int64
	Title     string
	Heading   string
	Text      string
}

// MissingEmbeddings lists passages without a vector for the model. When ids is
// non-empty only those passages are considered.
func (s *Store) MissingEmbeddings(model string, ids []int64, limit int) ([]PendingEmbedding, error) {
	base := `
		SELECT p.id, d.title, p.heading, p.text
		FROM passages p JOIN documents d ON d.id = p.doc_id
		WHERE NOT EXISTS (SELECT 1 FROM embeddings e WHERE e.passage_id = p.id AND e.model = ?)`
	var out []PendingEmbedding
	collect := func(query string, args ...any) error {
		rows, err := s.db.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var pending PendingEmbedding
			if err := rows.Scan(&pending.PassageID, &pending.Title, &pending.Heading, &pending.Text); err != nil {
				return err
			}
			out = append(out, pending)
		}
		return rows.Err()
	}

	if len(ids) == 0 {
		if err := collect(base+` ORDER BY p.id LIMIT ?`, model, limit); err != nil {
			return nil, err
		}
		return out, nil
	}
	for _, chunk := range chunkIDs(ids, 400) {
		args := append([]any{model}, anySlice(chunk)...)
		if err := collect(base+` AND p.id IN (`+placeholders(len(chunk))+`)`, args...); err != nil {
			return nil, err
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Normalize returns a unit-length copy of vec, or nil for a zero vector.
func Normalize(vec []float32) []float32 {
	var sum float64
	for _, value := range vec {
		sum += float64(value) * float64(value)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil
	}
	norm := float32(1 / math.Sqrt(sum))
	out := make([]float32, len(vec))
	for idx, value := range vec {
		out[idx] = value * norm
	}
	return out
}

func encodeVector(vec []float32) []byte {
	raw := make([]byte, len(vec)*4)
	for idx, value := range vec {
		binary.LittleEndian.PutUint32(raw[idx*4:], math.Float32bits(value))
	}
	return raw
}

func appendVector(dst []float32, raw []byte) []float32 {
	for idx := 0; idx+4 <= len(raw); idx += 4 {
		dst = append(dst, math.Float32frombits(binary.LittleEndian.Uint32(raw[idx:])))
	}
	return dst
}

// ---- helpers ----

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func anySlice(ids []int64) []any {
	out := make([]any, len(ids))
	for idx, id := range ids {
		out[idx] = id
	}
	return out
}

func chunkIDs(ids []int64, size int) [][]int64 {
	var chunks [][]int64
	for len(ids) > 0 {
		n := min(size, len(ids))
		chunks = append(chunks, ids[:n])
		ids = ids[n:]
	}
	return chunks
}
