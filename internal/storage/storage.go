// Package storage persists transactions and IMAP sync state in SQLite.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver, no cgo required
)

const schema = `
CREATE TABLE IF NOT EXISTS imap_state (
	id           INTEGER PRIMARY KEY CHECK (id = 1),
	uid_validity INTEGER NOT NULL,
	last_uid     INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS transactions (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	email_uid   INTEGER NOT NULL UNIQUE,
	sender      TEXT    NOT NULL,
	subject     TEXT    NOT NULL,
	amount      INTEGER NOT NULL,
	currency    TEXT    NOT NULL DEFAULT 'IDR',
	direction   TEXT    NOT NULL DEFAULT '',
	category    TEXT    NOT NULL DEFAULT '',
	summary     TEXT    NOT NULL DEFAULT '',
	received_at TEXT    NOT NULL,
	created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
`

type Store struct {
	db *sql.DB
}

type Transaction struct {
	EmailUID   uint32
	Sender     string
	Subject    string
	Amount     int64
	Direction  string
	Category   string
	Summary    string
	ReceivedAt time.Time
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// SQLite allows a single writer; one connection avoids SQLITE_BUSY
	// races between the listener and processor goroutines.
	db.SetMaxOpenConns(1)

	for _, pragma := range []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA synchronous = NORMAL`,
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("apply %q: %w", pragma, err)
		}
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	// Columns added after the first release; "duplicate column" just means
	// the schema is already current (fresh installs get them via CREATE).
	for _, stmt := range []string{
		`ALTER TABLE transactions ADD COLUMN category TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE transactions ADD COLUMN summary  TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			db.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) LoadIMAPState() (uidValidity, lastUID uint32, found bool, err error) {
	err = s.db.QueryRow(`SELECT uid_validity, last_uid FROM imap_state WHERE id = 1`).
		Scan(&uidValidity, &lastUID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("load imap state: %w", err)
	}
	return uidValidity, lastUID, true, nil
}

func (s *Store) SaveIMAPState(uidValidity, lastUID uint32) error {
	_, err := s.db.Exec(`
		INSERT INTO imap_state (id, uid_validity, last_uid) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			uid_validity = excluded.uid_validity,
			last_uid     = excluded.last_uid`,
		uidValidity, lastUID)
	if err != nil {
		return fmt.Errorf("save imap state: %w", err)
	}
	return nil
}

// SaveTransaction inserts a transaction; it reports false when the email
// was already recorded (e.g. after a crash between fetch and store).
func (s *Store) SaveTransaction(ctx context.Context, tx Transaction) (inserted bool, err error) {
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO transactions (email_uid, sender, subject, amount, direction, category, summary, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(email_uid) DO NOTHING`,
		tx.EmailUID, tx.Sender, tx.Subject, tx.Amount, tx.Direction, tx.Category, tx.Summary,
		tx.ReceivedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return false, fmt.Errorf("save transaction: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}
