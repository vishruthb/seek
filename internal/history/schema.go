package history

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// walWait bounds how long a store waits for another process to finish
// switching a new database to WAL.
const walWait = 5 * time.Second

const schema = `
CREATE TABLE IF NOT EXISTS searches (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    query         TEXT NOT NULL,
    response      TEXT NOT NULL,
    sources       TEXT NOT NULL DEFAULT '[]',
    project_dir   TEXT NOT NULL DEFAULT '',
    project_stack TEXT NOT NULL DEFAULT '',
    llm_backend   TEXT NOT NULL DEFAULT '',
    output_format TEXT NOT NULL DEFAULT 'concise',
    search_ms     INTEGER NOT NULL DEFAULT 0,
    llm_ms        INTEGER NOT NULL DEFAULT 0,
    total_ms      INTEGER NOT NULL DEFAULT 0,
    is_followup   INTEGER NOT NULL DEFAULT 0,
    parent_id     INTEGER,
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (parent_id) REFERENCES searches(id)
);

CREATE INDEX IF NOT EXISTS idx_searches_query ON searches(query);
CREATE INDEX IF NOT EXISTS idx_searches_created_at ON searches(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_searches_project ON searches(project_dir);

CREATE VIRTUAL TABLE IF NOT EXISTS searches_fts USING fts5(
    query,
    response,
    content=searches,
    content_rowid=id
);

CREATE TRIGGER IF NOT EXISTS searches_ai AFTER INSERT ON searches BEGIN
    INSERT INTO searches_fts(rowid, query, response)
    VALUES (new.id, new.query, new.response);
END;

CREATE TRIGGER IF NOT EXISTS searches_ad AFTER DELETE ON searches BEGIN
    INSERT INTO searches_fts(searches_fts, rowid, query, response)
    VALUES ('delete', old.id, old.query, old.response);
END;

CREATE TRIGGER IF NOT EXISTS searches_au AFTER UPDATE ON searches BEGIN
    INSERT INTO searches_fts(searches_fts, rowid, query, response)
    VALUES ('delete', old.id, old.query, old.response);
    INSERT INTO searches_fts(rowid, query, response)
    VALUES (new.id, new.query, new.response);
END;
`

// ensureSchema switches the database to WAL, then creates the tables in
// one write transaction, taken before any statement runs.
//
// Two steps of this refuse to wait for a lock held by another process, so
// several seek processes opening a new database at once failed with
// "database is locked". Switching to WAL does not use busy_timeout, so it
// is retried here for a few seconds. And each CREATE ... IF NOT EXISTS
// reads the schema and then writes, which WAL refuses at once if another
// process wrote in between; taking the write lock up front with BEGIN
// IMMEDIATE does wait, and the second process then finds the tables.
func ensureSchema(db *sql.DB) error {
	deadline := time.Now().Add(walWait)
	for pause := 10 * time.Millisecond; ; pause = min(pause*2, 200*time.Millisecond) {
		_, err := db.Exec("PRAGMA journal_mode=WAL")
		if err == nil {
			break
		}
		if !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(pause)
	}
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, schema); err != nil {
		_, _ = conn.ExecContext(ctx, "ROLLBACK")
		return err
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return err
}

// isBusy reports SQLite's "database is locked".
func isBusy(err error) bool {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		return coded.Code()&0xff == 5 // SQLITE_BUSY and its extended codes
	}
	return strings.Contains(err.Error(), "database is locked")
}
