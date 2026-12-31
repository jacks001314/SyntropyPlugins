package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// EnsureCompatDocuments creates the small key/value table used by the app
// compatibility layer. It is intentionally lazy so existing databases keep
// their schema version and no destructive migration is required.
func (s *Store) EnsureCompatDocuments(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS compat_documents (
		name TEXT PRIMARY KEY,
		document_json BLOB NOT NULL,
		updated_at_ns INTEGER NOT NULL
	)`)
	return err
}

func (s *Store) GetCompatDocument(ctx context.Context, name string) (json.RawMessage, error) {
	if err := s.EnsureCompatDocuments(ctx); err != nil {
		return nil, err
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT document_json FROM compat_documents WHERE name=?`, name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return json.RawMessage(`{}`), nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return json.RawMessage(`{}`), nil
	}
	return append(json.RawMessage(nil), raw...), nil
}

func (s *Store) SaveCompatDocument(ctx context.Context, name string, value any, now time.Time) error {
	if err := s.EnsureCompatDocuments(ctx); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO compat_documents(name,document_json,updated_at_ns) VALUES(?,?,?)
		ON CONFLICT(name) DO UPDATE SET document_json=excluded.document_json,updated_at_ns=excluded.updated_at_ns`,
		name, raw, now.UnixNano())
	return err
}
