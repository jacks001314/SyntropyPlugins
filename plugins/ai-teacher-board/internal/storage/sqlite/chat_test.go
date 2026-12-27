package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestChatMessagesKeepInsertionOrderWhenTimestampsCollide(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "teacher.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	sameInstant := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	for _, item := range []struct{ role, content string }{
		{"user", "first"},
		{"assistant", "second"},
		{"user", "third"},
	} {
		if _, err := store.AppendChatMessage(ctx, item.role, item.content, sameInstant); err != nil {
			t.Fatal(err)
		}
	}
	messages, err := store.ListChatMessages(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 {
		t.Fatalf("messages = %#v", messages)
	}
	for index, want := range []string{"first", "second", "third"} {
		if messages[index].Content != want {
			t.Fatalf("message %d = %q, want %q", index, messages[index].Content, want)
		}
	}
	if err := store.ClearChatMessages(ctx); err != nil {
		t.Fatal(err)
	}
	empty, err := store.ListChatMessages(ctx, 50)
	if err != nil || len(empty) != 0 {
		t.Fatalf("after clear = %#v, %v", empty, err)
	}
}

func TestListChatMessagesRespectsLimitAndReturnsNewestWindow(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "teacher.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	for index := 0; index < 5; index++ {
		if _, err := store.AppendChatMessage(ctx, "user", string(rune('a'+index)), clock.Add(time.Duration(index)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	messages, err := store.ListChatMessages(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 3 || messages[0].Content != "c" || messages[2].Content != "e" {
		t.Fatalf("limited window = %#v", messages)
	}
}
