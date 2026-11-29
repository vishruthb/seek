package corpus

import (
	"database/sql"
	"fmt"
)

const schemaVersion = 1

const schema = `
CREATE TABLE IF NOT EXISTS meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sources (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    kind         TEXT NOT NULL,
    url          TEXT NOT NULL UNIQUE,
    title        TEXT NOT NULL DEFAULT '',
    added_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    refreshed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS documents (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    source_id    INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    url          TEXT NOT NULL UNIQUE,
    kind         TEXT NOT NULL DEFAULT 'article',
    title        TEXT NOT NULL DEFAULT '',
    author       TEXT NOT NULL DEFAULT '',
    site         TEXT NOT NULL DEFAULT '',
    license      TEXT NOT NULL DEFAULT '',
    published_at DATETIME,
    fetched_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    content_hash TEXT NOT NULL,
    version      INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_documents_source ON documents(source_id);

CREATE TABLE IF NOT EXISTS passages (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    doc_id         INTEGER NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    ordinal        INTEGER NOT NULL,
    grp            INTEGER NOT NULL DEFAULT 0,
    parent_ordinal INTEGER NOT NULL DEFAULT -1,
    kind           TEXT NOT NULL DEFAULT 'para',
    heading        TEXT NOT NULL DEFAULT '',
    author         TEXT NOT NULL DEFAULT '',
    permalink      TEXT NOT NULL DEFAULT '',
    text           TEXT NOT NULL,
    sentences      TEXT NOT NULL DEFAULT '[]',
    text_hash      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_passages_doc ON passages(doc_id, ordinal);
CREATE INDEX IF NOT EXISTS idx_passages_hash ON passages(text_hash);

CREATE VIRTUAL TABLE IF NOT EXISTS passages_fts USING fts5(
    text,
    heading,
    title,
    tokenize = 'porter unicode61 remove_diacritics 2'
);

CREATE TRIGGER IF NOT EXISTS passages_ad AFTER DELETE ON passages BEGIN
    DELETE FROM passages_fts WHERE rowid = old.id;
END;

CREATE TABLE IF NOT EXISTS embeddings (
    passage_id INTEGER NOT NULL REFERENCES passages(id) ON DELETE CASCADE,
    model      TEXT NOT NULL,
    dim        INTEGER NOT NULL,
    vec        BLOB NOT NULL,
    PRIMARY KEY (passage_id, model)
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS idx_embeddings_model ON embeddings(model);

CREATE TABLE IF NOT EXISTS discoveries (
    id       INTEGER PRIMARY KEY AUTOINCREMENT,
    question TEXT NOT NULL,
    stems    TEXT NOT NULL,
    at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`

func initSchema(db *sql.DB) error {
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
		"PRAGMA synchronous=NORMAL",
	} {
		if _, err := db.Exec(pragma); err != nil {
			return fmt.Errorf("%s: %w", pragma, err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	_, err := db.Exec(
		`INSERT INTO meta(key, value) VALUES('schema_version', ?) ON CONFLICT(key) DO NOTHING`,
		fmt.Sprint(schemaVersion),
	)
	return err
}
