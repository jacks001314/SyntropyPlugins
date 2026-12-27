package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// A v3 database created by ai-teacher-board 0.3.0 must upgrade in place:
// existing chat messages survive in chronological order and the new sequence
// keeps same-instant turns deterministic.
func TestMigrateV3ChatMessagesToV4PreservesOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "teacher.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE schema_meta (singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO schema_meta(singleton,version) VALUES(1,3)`,
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, role TEXT NOT NULL, content TEXT NOT NULL, created_at_ns INTEGER NOT NULL)`,
		`CREATE INDEX chat_messages_created ON chat_messages(created_at_ns, id)`,
		// Simulate a v3 database where user and assistant share one timestamp
		// and random ids sort the wrong way.
		`INSERT INTO chat_messages VALUES ('msg-zz', 'user', '旧问题', 1766221200000000000)`,
		`INSERT INTO chat_messages VALUES ('msg-aa', 'assistant', '旧回答', 1766221200000000000)`,
	} {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatalf("open v3 database: %v", err)
	}
	defer store.Close()
	version, err := store.SchemaVersion(context.Background())
	if err != nil || version != SchemaVersion {
		t.Fatalf("schema version = %d, want 4, err=%v", version, err)
	}
	messages, err := store.ListChatMessages(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[0].Content != "旧问题" || messages[1].Content != "旧回答" {
		t.Fatalf("migrated messages = %#v", messages)
	}
	appended, err := store.AppendChatMessage(context.Background(), "user", "新问题", time.Unix(1766221201, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if appended.ID == "" {
		t.Fatal("append after migration returned empty id")
	}
}
