package index

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

	// Register pure-Go WASM SQLite driver and embedded sqlite3.wasm binary.
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

const (
	bytesPerFloat32 = 4
)

// ChunkRow represents one indexed prose paragraph or Bible section.
type ChunkRow struct {
	ID         string
	SourceType string // "prose" | "note" | "scene_sheet"
	SourceID   string
	ChapterID  string
	SceneNum   int
	ParaIdx    int
	Title      string
	PlainText  string
	WordCount  int
	Embedding  []float32
	Model      string
}

// MentionRow records an indexed entity occurrence inside a chunk.
type MentionRow struct {
	ChunkID   string
	EntityID  string
	Surface   string
	MatchKind string
	ParaIdx   int
}

// FTSScore represents a full-text BM25 match from chunks_fts.
type FTSScore struct {
	Chunk ChunkRow
	Rank  float64
}

// DB wraps the pure-Go SQLite connection in .novel/index.db.
type DB struct {
	sql *sql.DB
}

// Open opens or initializes .novel/index.db with WAL mode and schema tables.
func Open(ctx context.Context, projectRoot string) (*DB, error) {
	dbPath := filepath.Join(projectRoot, ".novel", "index.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, fmt.Errorf("index: mkdir %q: %w", filepath.Dir(dbPath), err)
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("index: open %q: %w", dbPath, err)
	}
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA cache_size=-16384",
	} {
		if _, pErr := db.ExecContext(ctx, pragma); pErr != nil {
			_ = db.Close()
			return nil, fmt.Errorf("index: %s: %w", pragma, pErr)
		}
	}

	d := &DB{sql: db}
	if err := d.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return d, nil
}

// Close closes the underlying SQLite connection.
func (d *DB) Close() error {
	return d.sql.Close()
}

func (d *DB) migrate(ctx context.Context) error {
	ddl := `
	CREATE TABLE IF NOT EXISTS indexed_files (
		path         TEXT PRIMARY KEY,
		content_hash TEXT NOT NULL,
		updated_at   INTEGER NOT NULL
	);
	CREATE TABLE IF NOT EXISTS chunks (
		id          TEXT PRIMARY KEY,
		source_type TEXT NOT NULL,
		source_id   TEXT NOT NULL,
		chapter_id  TEXT NOT NULL,
		scene_num   INTEGER NOT NULL,
		para_idx    INTEGER NOT NULL,
		title       TEXT NOT NULL,
		plain_text  TEXT NOT NULL,
		word_count  INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_chunks_source ON chunks(source_type, source_id);
	CREATE VIRTUAL TABLE IF NOT EXISTS chunks_fts USING fts5(
		chunk_id UNINDEXED,
		title,
		plain_text,
		tokenize = 'porter unicode61'
	);
	CREATE TABLE IF NOT EXISTS chunk_embeddings (
		chunk_id TEXT PRIMARY KEY,
		dim      INTEGER NOT NULL,
		model    TEXT NOT NULL,
		vector   BLOB NOT NULL,
		FOREIGN KEY(chunk_id) REFERENCES chunks(id) ON DELETE CASCADE
	);
	CREATE TABLE IF NOT EXISTS entity_mentions (
		chunk_id   TEXT NOT NULL,
		entity_id  TEXT NOT NULL,
		surface    TEXT NOT NULL,
		match_kind TEXT NOT NULL,
		para_idx   INTEGER NOT NULL,
		FOREIGN KEY(chunk_id) REFERENCES chunks(id) ON DELETE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_mentions_entity ON entity_mentions(entity_id);
	`
	if _, err := d.sql.ExecContext(ctx, ddl); err != nil {
		return fmt.Errorf("index: migrate schema: %w", err)
	}
	return nil
}

// GetFileHashes returns the stored path -> content_hash map.
func (d *DB) GetFileHashes(ctx context.Context) (map[string]string, error) {
	rows, err := d.sql.QueryContext(ctx, "SELECT path, content_hash FROM indexed_files")
	if err != nil {
		return nil, fmt.Errorf("index: list file hashes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]string)
	for rows.Next() {
		var p, h string
		if sErr := rows.Scan(&p, &h); sErr != nil {
			return nil, sErr
		}
		out[p] = h
	}
	return out, rows.Err()
}

// ReplaceSourceChunks atomically replaces all chunks, FTS entries, embeddings,
// and entity mentions for a given source file path + sourceID.
func (d *DB) ReplaceSourceChunks(
	ctx context.Context,
	filePath, contentHash, sourceID string,
	updatedAt int64,
	chunks []ChunkRow,
	mentions []MentionRow,
) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("index: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM chunks_fts WHERE chunk_id IN (SELECT id FROM chunks WHERE source_id = ?)`, sourceID); err != nil {
		return fmt.Errorf("index: delete fts: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM chunks WHERE source_id = ?`, sourceID); err != nil {
		return fmt.Errorf("index: delete chunks: %w", err)
	}

	for _, c := range chunks {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO chunks(id, source_type, source_id, chapter_id, scene_num, para_idx, title, plain_text, word_count)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.ID,
			c.SourceType,
			c.SourceID,
			c.ChapterID,
			c.SceneNum,
			c.ParaIdx,
			c.Title,
			c.PlainText,
			c.WordCount,
		); err != nil {
			return fmt.Errorf("index: insert chunk %q: %w", c.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO chunks_fts(chunk_id, title, plain_text) VALUES (?, ?, ?)`,
			c.ID, c.Title, c.PlainText,
		); err != nil {
			return fmt.Errorf("index: insert fts %q: %w", c.ID, err)
		}
		if len(c.Embedding) > 0 {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO chunk_embeddings(chunk_id, dim, model, vector) VALUES (?, ?, ?, ?)`,
				c.ID, len(c.Embedding), c.Model, EncodeFloat32(c.Embedding),
			); err != nil {
				return fmt.Errorf("index: insert embedding %q: %w", c.ID, err)
			}
		}
	}

	for _, m := range mentions {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO entity_mentions(chunk_id, entity_id, surface, match_kind, para_idx) VALUES (?, ?, ?, ?, ?)`,
			m.ChunkID, m.EntityID, m.Surface, m.MatchKind, m.ParaIdx,
		); err != nil {
			return fmt.Errorf("index: insert mention: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO indexed_files(path, content_hash, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(path) DO UPDATE SET content_hash = excluded.content_hash, updated_at = excluded.updated_at`,
		filePath, contentHash, updatedAt,
	); err != nil {
		return fmt.Errorf("index: upsert file hash: %w", err)
	}

	return tx.Commit()
}

// SearchFTS runs an FTS5 BM25 search across indexed chunks.
func (d *DB) SearchFTS(ctx context.Context, query string, limit int) ([]FTSScore, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT c.id, c.source_type, c.source_id, c.chapter_id, c.scene_num, c.para_idx, c.title, c.plain_text, c.word_count, bm25(chunks_fts) as score
		FROM chunks_fts
		JOIN chunks c ON c.id = chunks_fts.chunk_id
		WHERE chunks_fts MATCH ?
		ORDER BY score ASC
		LIMIT ?
	`, query, limit)
	if err != nil {
		return nil, fmt.Errorf("index: fts search: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []FTSScore
	for rows.Next() {
		var r FTSScore
		if sErr := rows.Scan(
			&r.Chunk.ID, &r.Chunk.SourceType, &r.Chunk.SourceID, &r.Chunk.ChapterID,
			&r.Chunk.SceneNum, &r.Chunk.ParaIdx, &r.Chunk.Title, &r.Chunk.PlainText, &r.Chunk.WordCount, &r.Rank,
		); sErr != nil {
			return nil, sErr
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LoadAllEmbeddings loads stored chunk vectors for fast in-memory cosine scanning.
func (d *DB) LoadAllEmbeddings(ctx context.Context, model string) ([]ChunkRow, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT c.id, c.source_type, c.source_id, c.chapter_id, c.scene_num, c.para_idx, c.title, c.plain_text, c.word_count, ce.vector, ce.model
		FROM chunk_embeddings ce
		JOIN chunks c ON c.id = ce.chunk_id
		WHERE (? = '' OR ce.model = ?)
	`, model, model)
	if err != nil {
		return nil, fmt.Errorf("index: load embeddings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ChunkRow
	for rows.Next() {
		var c ChunkRow
		var blob []byte
		if sErr := rows.Scan(
			&c.ID, &c.SourceType, &c.SourceID, &c.ChapterID, &c.SceneNum,
			&c.ParaIdx, &c.Title, &c.PlainText, &c.WordCount, &blob, &c.Model,
		); sErr != nil {
			return nil, sErr
		}
		c.Embedding = DecodeFloat32(blob)
		out = append(out, c)
	}
	return out, rows.Err()
}

// ChunksByEntity returns chunks mentioning any of entityIDs.
func (d *DB) ChunksByEntity(ctx context.Context, entityIDs []string, limit int) ([]ChunkRow, error) {
	if len(entityIDs) == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 30
	}
	idsJSON, err := json.Marshal(entityIDs)
	if err != nil {
		return nil, fmt.Errorf("index: marshal entity ids: %w", err)
	}

	rows, err := d.sql.QueryContext(ctx, `
		SELECT DISTINCT c.id, c.source_type, c.source_id, c.chapter_id, c.scene_num, c.para_idx, c.title, c.plain_text, c.word_count
		FROM entity_mentions em
		JOIN chunks c ON c.id = em.chunk_id
		WHERE em.entity_id IN (SELECT value FROM json_each(?))
		ORDER BY c.scene_num ASC, c.para_idx ASC
		LIMIT ?
	`, string(idsJSON), limit)
	if err != nil {
		return nil, fmt.Errorf("index: chunks by entity: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ChunkRow
	for rows.Next() {
		var c ChunkRow
		if sErr := rows.Scan(
			&c.ID, &c.SourceType, &c.SourceID, &c.ChapterID, &c.SceneNum,
			&c.ParaIdx, &c.Title, &c.PlainText, &c.WordCount,
		); sErr != nil {
			return nil, sErr
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// EncodeFloat32 encodes a float32 slice as little-endian IEEE 754 bytes.
func EncodeFloat32(v []float32) []byte {
	b := make([]byte, len(v)*bytesPerFloat32)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*bytesPerFloat32:], math.Float32bits(f))
	}
	return b
}

// DecodeFloat32 decodes little-endian bytes into a float32 slice.
func DecodeFloat32(b []byte) []float32 {
	n := len(b) / bytesPerFloat32
	v := make([]float32, n)
	for i := range n {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*bytesPerFloat32:]))
	}
	return v
}
