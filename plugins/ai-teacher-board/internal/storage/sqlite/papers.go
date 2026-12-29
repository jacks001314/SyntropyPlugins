package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ai_teacher_board/internal/exam"
)

type PaperAnswer struct {
	ItemID   string          `json:"itemId"`
	Answer   json.RawMessage `json:"answer"`
	Sequence int             `json:"sequence"`
	At       time.Time       `json:"at"`
}

func (s *Store) CreatePaper(ctx context.Context, value exam.Paper, now time.Time) (exam.Paper, error) {
	id, err := newRecordID("pap")
	if err != nil {
		return exam.Paper{}, err
	}
	value.ID = id
	value.CreatedAt, value.UpdatedAt = now, now
	items, err := json.Marshal(value.Items)
	if err != nil {
		return exam.Paper{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO papers(id,exam_id,course_id,title,unit_id,requested_minutes,items_json,created_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		value.ID, value.ExamID, value.CourseID, value.Title, value.UnitID, value.RequestedMinutes, items, now.UnixNano(), now.UnixNano())
	if err != nil {
		return exam.Paper{}, err
	}
	return value, nil
}

func (s *Store) scanPaper(scanner interface{ Scan(...any) error }) (exam.Paper, error) {
	var value exam.Paper
	var items []byte
	var created, updated int64
	var started, finished sql.NullInt64
	if err := scanner.Scan(&value.ID, &value.ExamID, &value.CourseID, &value.Title, &value.UnitID, &value.RequestedMinutes, &items, &created, &started, &finished, &updated); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return exam.Paper{}, ErrNotFound
		}
		return exam.Paper{}, err
	}
	if err := json.Unmarshal(items, &value.Items); err != nil {
		return exam.Paper{}, err
	}
	value.CreatedAt = unixTime(created)
	value.UpdatedAt = unixTime(updated)
	if started.Valid {
		t := unixTime(started.Int64)
		value.StartedAt = &t
	}
	if finished.Valid {
		t := unixTime(finished.Int64)
		value.FinishedAt = &t
	}
	return value, nil
}

func (s *Store) GetPaper(ctx context.Context, id string) (exam.Paper, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,exam_id,course_id,title,unit_id,requested_minutes,items_json,created_at_ns,started_at_ns,finished_at_ns,updated_at_ns FROM papers WHERE id=?`, id)
	return s.scanPaper(row)
}

func (s *Store) ListPapers(ctx context.Context, examID string) ([]exam.Paper, error) {
	query := `SELECT id,exam_id,course_id,title,unit_id,requested_minutes,items_json,created_at_ns,started_at_ns,finished_at_ns,updated_at_ns FROM papers`
	var args []any
	if examID != "" {
		query += ` WHERE exam_id=?`
		args = append(args, examID)
	}
	query += ` ORDER BY created_at_ns DESC,id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]exam.Paper, 0)
	for rows.Next() {
		value, err := s.scanPaper(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) StartPaper(ctx context.Context, id string, now time.Time) (exam.Paper, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE papers SET started_at_ns=COALESCE(started_at_ns,?),updated_at_ns=? WHERE id=?`, now.UnixNano(), now.UnixNano(), id)
	if err != nil {
		return exam.Paper{}, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return exam.Paper{}, ErrNotFound
	}
	return s.GetPaper(ctx, id)
}

func (s *Store) FinishPaper(ctx context.Context, id string, now time.Time) (exam.Paper, error) {
	_, err := s.db.ExecContext(ctx, `UPDATE papers SET finished_at_ns=COALESCE(finished_at_ns,?),updated_at_ns=? WHERE id=?`, now.UnixNano(), now.UnixNano(), id)
	if err != nil {
		return exam.Paper{}, err
	}
	return s.GetPaper(ctx, id)
}

func (s *Store) DeletePaper(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM papers WHERE id=?`, id)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM paper_answers WHERE paper_id=?`, id)
	return nil
}

func (s *Store) SavePaperAnswer(ctx context.Context, paperID, itemID string, answer any, now time.Time) error {
	encoded, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	var nextSeq int64
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(update_seq),0)+1 FROM paper_answers WHERE paper_id=?`, paperID).Scan(&nextSeq)
	_, err = s.db.ExecContext(ctx, `INSERT INTO paper_answers(paper_id,item_id,answer_json,update_seq,updated_at_ns) VALUES(?,?,?,?,?)
		ON CONFLICT(paper_id,item_id) DO UPDATE SET answer_json=excluded.answer_json,update_seq=excluded.update_seq,updated_at_ns=excluded.updated_at_ns`,
		paperID, itemID, encoded, nextSeq, now.UnixNano())
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE papers SET updated_at_ns=? WHERE id=?`, now.UnixNano(), paperID)
	return err
}

func (s *Store) ListPaperAnswers(ctx context.Context, paperID string) ([]PaperAnswer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT item_id,answer_json,update_seq,updated_at_ns FROM paper_answers WHERE paper_id=? ORDER BY updated_at_ns,item_id`, paperID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]PaperAnswer, 0)
	for rows.Next() {
		var item PaperAnswer
		var seq int64
		var at int64
		var raw []byte
		if err := rows.Scan(&item.ItemID, &raw, &seq, &at); err != nil {
			return nil, err
		}
		item.Answer = append(json.RawMessage(nil), raw...)
		item.Sequence = int(seq)
		item.At = unixTime(at)
		result = append(result, item)
	}
	return result, rows.Err()
}
