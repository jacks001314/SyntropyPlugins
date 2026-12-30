package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// CraftJob is one durable long-running generation unit owned by the plugin.
// Jobs survive app request cancellation and plugin restarts so the learner can
// inspect progress and resume the remaining work without regenerating everything.
type CraftJob struct {
	ID         string          `json:"id"`
	CourseID   string          `json:"courseId,omitempty"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Phase      string          `json:"phase,omitempty"`
	Done       int             `json:"done"`
	Total      int             `json:"total"`
	Label      string          `json:"label,omitempty"`
	Partial    string          `json:"partial,omitempty"`
	Preview    json.RawMessage `json:"preview,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	ElapsedMs  int64           `json:"elapsedMs"`
	RequestID  string          `json:"requestId,omitempty"`
	Request    json.RawMessage `json:"request,omitempty"`
	CreatedAt  time.Time       `json:"createdAt"`
	UpdatedAt  time.Time       `json:"updatedAt"`
	FinishedAt time.Time       `json:"finishedAt,omitempty"`
}

func (s *Store) CreateJob(ctx context.Context, value CraftJob, now time.Time) (CraftJob, error) {
	if strings.TrimSpace(value.ID) == "" {
		id, err := newRecordID("job")
		if err != nil {
			return CraftJob{}, err
		}
		value.ID = id
	}
	if strings.TrimSpace(value.Kind) == "" {
		return CraftJob{}, errors.New("job kind is required")
	}
	if strings.TrimSpace(value.Status) == "" {
		value.Status = "running"
	}
	value.CreatedAt, value.UpdatedAt = now, now
	if value.ElapsedMs < 0 {
		value.ElapsedMs = 0
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO craft_jobs(
		id,course_id,kind,status,phase,done,total,label,partial_text,preview_json,result_json,error,
		elapsed_ms,request_id,request_json,created_at_ns,updated_at_ns,finished_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.CourseID, value.Kind, value.Status, value.Phase, value.Done, value.Total,
		value.Label, value.Partial, nullableJSON(value.Preview), nullableJSON(value.Result), value.Error,
		value.ElapsedMs, value.RequestID, nullableJSON(value.Request), value.CreatedAt.UnixNano(), value.UpdatedAt.UnixNano(), nullableTime(value.FinishedAt))
	if err != nil {
		return CraftJob{}, err
	}
	return s.GetJob(ctx, value.ID)
}

func (s *Store) UpdateJob(ctx context.Context, value CraftJob, now time.Time) (CraftJob, error) {
	if strings.TrimSpace(value.ID) == "" {
		return CraftJob{}, errors.New("job id is required")
	}
	value.UpdatedAt = now
	if value.ElapsedMs <= 0 && !value.CreatedAt.IsZero() {
		value.ElapsedMs = now.Sub(value.CreatedAt).Milliseconds()
		if value.ElapsedMs < 0 {
			value.ElapsedMs = 0
		}
	}
	result, err := s.db.ExecContext(ctx, `UPDATE craft_jobs SET course_id=?,kind=?,status=?,phase=?,done=?,total=?,label=?,
		partial_text=?,preview_json=?,result_json=?,error=?,elapsed_ms=?,request_id=?,request_json=?,updated_at_ns=?,finished_at_ns=? WHERE id=?`,
		value.CourseID, value.Kind, value.Status, value.Phase, value.Done, value.Total, value.Label,
		value.Partial, nullableJSON(value.Preview), nullableJSON(value.Result), value.Error, value.ElapsedMs,
		value.RequestID, nullableJSON(value.Request), now.UnixNano(), nullableTime(value.FinishedAt), value.ID)
	if err != nil {
		return CraftJob{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return CraftJob{}, err
	}
	if affected != 1 {
		return CraftJob{}, ErrNotFound
	}
	return s.GetJob(ctx, value.ID)
}

func (s *Store) GetJob(ctx context.Context, id string) (CraftJob, error) {
	var value CraftJob
	var preview, result, request []byte
	var created, updated int64
	var finished sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT id,course_id,kind,status,phase,done,total,label,partial_text,
		preview_json,result_json,error,elapsed_ms,request_id,request_json,created_at_ns,updated_at_ns,finished_at_ns
		FROM craft_jobs WHERE id=?`, id).Scan(
		&value.ID, &value.CourseID, &value.Kind, &value.Status, &value.Phase, &value.Done, &value.Total,
		&value.Label, &value.Partial, &preview, &result, &value.Error, &value.ElapsedMs, &value.RequestID,
		&request, &created, &updated, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return CraftJob{}, ErrNotFound
	}
	if err != nil {
		return CraftJob{}, err
	}
	if len(preview) > 0 {
		value.Preview = append(json.RawMessage(nil), preview...)
	}
	if len(result) > 0 {
		value.Result = append(json.RawMessage(nil), result...)
	}
	if len(request) > 0 {
		value.Request = append(json.RawMessage(nil), request...)
	}
	value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
	if finished.Valid {
		value.FinishedAt = unixTime(finished.Int64)
	}
	return value, nil
}

func (s *Store) ListJobs(ctx context.Context, courseID string, limit int) ([]CraftJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `SELECT id,course_id,kind,status,phase,done,total,label,partial_text,
		preview_json,result_json,error,elapsed_ms,request_id,request_json,created_at_ns,updated_at_ns,finished_at_ns
		FROM craft_jobs`
	args := make([]any, 0, 2)
	if strings.TrimSpace(courseID) != "" {
		query += ` WHERE course_id=?`
		args = append(args, strings.TrimSpace(courseID))
	}
	query += ` ORDER BY updated_at_ns DESC,id LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]CraftJob, 0)
	for rows.Next() {
		var value CraftJob
		var preview, rawResult, request []byte
		var created, updated int64
		var finished sql.NullInt64
		if err := rows.Scan(
			&value.ID, &value.CourseID, &value.Kind, &value.Status, &value.Phase, &value.Done, &value.Total,
			&value.Label, &value.Partial, &preview, &rawResult, &value.Error, &value.ElapsedMs, &value.RequestID,
			&request, &created, &updated, &finished); err != nil {
			return nil, err
		}
		if len(preview) > 0 {
			value.Preview = append(json.RawMessage(nil), preview...)
		}
		if len(rawResult) > 0 {
			value.Result = append(json.RawMessage(nil), rawResult...)
		}
		if len(request) > 0 {
			value.Request = append(json.RawMessage(nil), request...)
		}
		value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
		if finished.Valid {
			value.FinishedAt = unixTime(finished.Int64)
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func nullableJSON(value json.RawMessage) any {
	if len(value) == 0 {
		return nil
	}
	return []byte(value)
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value.UnixNano()
}
