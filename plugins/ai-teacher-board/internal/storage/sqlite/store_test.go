package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestSchemaVersionPersistsAndRejectsNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "teacher.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	version, err := store.SchemaVersion(context.Background())
	if err != nil || version != SchemaVersion {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	if _, err := store.db.ExecContext(context.Background(), `UPDATE schema_meta SET version=? WHERE singleton=1`, SchemaVersion+1); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "newer than supported") {
		t.Fatalf("newer schema was accepted: %v", err)
	}
}
