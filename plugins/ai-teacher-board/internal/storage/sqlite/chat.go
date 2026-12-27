package sqlite

import (
	"context"
	"encoding/json"
	"time"

	"ai_teacher_board/internal/workbench"
)

// AppendChatMessage persists one plugin-owned conversation turn.
func (s *Store) AppendChatMessage(ctx context.Context, role, content string, now time.Time) (workbench.ChatMessage, error) {
	id, err := newRecordID("msg")
	if err != nil {
		return workbench.ChatMessage{}, err
	}
	value := workbench.ChatMessage{ID: id, Role: role, Content: content, CreatedAt: now}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO chat_messages(id,role,content,created_at_ns) VALUES(?,?,?,?)`,
		value.ID, value.Role, value.Content, now.UnixNano()); err != nil {
		return workbench.ChatMessage{}, err
	}
	return value, nil
}

// ListChatMessages returns the conversation turns ordered oldest first.
// Ordering uses the insertion sequence so two turns written in the same
// nanosecond (common on Windows) still come back user-then-assistant.
func (s *Store) ListChatMessages(ctx context.Context, limit int) ([]workbench.ChatMessage, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,role,content,created_at_ns FROM chat_messages ORDER BY seq DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reversed := make([]workbench.ChatMessage, 0)
	for rows.Next() {
		var item workbench.ChatMessage
		var created int64
		if err := rows.Scan(&item.ID, &item.Role, &item.Content, &created); err != nil {
			return nil, err
		}
		item.CreatedAt = unixTime(created)
		reversed = append(reversed, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]workbench.ChatMessage, 0, len(reversed))
	for index := len(reversed) - 1; index >= 0; index-- {
		result = append(result, reversed[index])
	}
	return result, nil
}

// ClearChatMessages removes the plugin-owned conversation history.
func (s *Store) ClearChatMessages(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM chat_messages`)
	return err
}

// ChatMessagesJSON is a helper for tests and debugging.
func (s *Store) ChatMessagesJSON(ctx context.Context) ([]byte, error) {
	items, err := s.ListChatMessages(ctx, 500)
	if err != nil {
		return nil, err
	}
	return json.Marshal(items)
}
