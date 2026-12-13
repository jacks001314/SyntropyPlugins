package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ai_teacher_board/internal/workbench"
)

func (s *Store) GetProfile(ctx context.Context) (workbench.Profile, error) {
	var value workbench.Profile
	var goals, strengths, weaknesses, preferences []byte
	var updated int64
	err := s.db.QueryRowContext(ctx, `SELECT display_name,goals_json,strengths_json,weaknesses_json,
		preferences_json,notes,updated_at_ns FROM learner_profile WHERE singleton=1`).Scan(
		&value.DisplayName, &goals, &strengths, &weaknesses, &preferences, &value.Notes, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return workbench.Profile{}, nil
	}
	if err != nil {
		return workbench.Profile{}, err
	}
	if err := decodeJSON(goals, &value.Goals); err != nil {
		return workbench.Profile{}, err
	}
	if err := decodeJSON(strengths, &value.Strengths); err != nil {
		return workbench.Profile{}, err
	}
	if err := decodeJSON(weaknesses, &value.Weaknesses); err != nil {
		return workbench.Profile{}, err
	}
	if err := decodeJSON(preferences, &value.Preferences); err != nil {
		return workbench.Profile{}, err
	}
	value.UpdatedAt = unixTime(updated)
	return value, nil
}

func (s *Store) SaveProfile(ctx context.Context, value workbench.Profile, now time.Time) (workbench.Profile, error) {
	goals, err := json.Marshal(value.Goals)
	if err != nil {
		return workbench.Profile{}, err
	}
	strengths, err := json.Marshal(value.Strengths)
	if err != nil {
		return workbench.Profile{}, err
	}
	weaknesses, err := json.Marshal(value.Weaknesses)
	if err != nil {
		return workbench.Profile{}, err
	}
	preferences, err := json.Marshal(value.Preferences)
	if err != nil {
		return workbench.Profile{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO learner_profile(
		singleton,display_name,goals_json,strengths_json,weaknesses_json,preferences_json,notes,updated_at_ns
	) VALUES(1,?,?,?,?,?,?,?)
	ON CONFLICT(singleton) DO UPDATE SET display_name=excluded.display_name,goals_json=excluded.goals_json,
		strengths_json=excluded.strengths_json,weaknesses_json=excluded.weaknesses_json,
		preferences_json=excluded.preferences_json,notes=excluded.notes,updated_at_ns=excluded.updated_at_ns`,
		value.DisplayName, goals, strengths, weaknesses, preferences, value.Notes, now.UnixNano())
	if err != nil {
		return workbench.Profile{}, err
	}
	return s.GetProfile(ctx)
}

func (s *Store) CreateRequest(ctx context.Context, value workbench.Request, now time.Time) (workbench.Request, error) {
	id, err := newRecordID("req")
	if err != nil {
		return workbench.Request{}, err
	}
	payload, err := json.Marshal(value.Payload)
	if err != nil {
		return workbench.Request{}, err
	}
	value.ID = id
	value.CreatedAt = now
	value.UpdatedAt = now
	_, err = s.db.ExecContext(ctx, `INSERT INTO agent_requests(
		id,kind,status,course_id,lesson_id,session_id,step_id,check_id,prompt,payload_json,created_at_ns,updated_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.Kind, value.Status, value.CourseID, value.LessonID, value.SessionID,
		value.StepID, value.CheckID, value.Prompt, payload, now.UnixNano(), now.UnixNano())
	if err != nil {
		return workbench.Request{}, err
	}
	return value, nil
}

func (s *Store) ListRequests(ctx context.Context, status string, limit int) ([]workbench.Request, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `SELECT id,kind,status,course_id,lesson_id,session_id,step_id,check_id,prompt,payload_json,
		created_at_ns,updated_at_ns FROM agent_requests`
	var args []any
	if status != "" {
		query += ` WHERE status=?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at_ns,id LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]workbench.Request, 0)
	for rows.Next() {
		var item workbench.Request
		var payload []byte
		var created, updated int64
		if err := rows.Scan(&item.ID, &item.Kind, &item.Status, &item.CourseID, &item.LessonID,
			&item.SessionID, &item.StepID, &item.CheckID, &item.Prompt, &payload,
			&created, &updated); err != nil {
			return nil, err
		}
		if err := decodeJSON(payload, &item.Payload); err != nil {
			return nil, err
		}
		item.CreatedAt = unixTime(created)
		item.UpdatedAt = unixTime(updated)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) UpdateRequestStatus(ctx context.Context, id, status string, now time.Time) (workbench.Request, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE agent_requests SET status=?,updated_at_ns=? WHERE id=?`, status, now.UnixNano(), id)
	if err != nil {
		return workbench.Request{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return workbench.Request{}, err
	}
	if affected != 1 {
		return workbench.Request{}, ErrNotFound
	}
	items, err := s.ListRequests(ctx, "", 200)
	if err != nil {
		return workbench.Request{}, err
	}
	for _, item := range items {
		if item.ID == id {
			return item, nil
		}
	}
	return workbench.Request{}, ErrNotFound
}
