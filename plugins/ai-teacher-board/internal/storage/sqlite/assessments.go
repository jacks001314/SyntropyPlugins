package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"ai_teacher_board/internal/exam"
)

// CreateAssessment stores a standalone exam-system paper and its questions.
func (s *Store) CreateAssessment(ctx context.Context, value exam.Assessment, now time.Time) (exam.Assessment, error) {
	if value.ID == "" {
		id, err := newRecordID("asm")
		if err != nil {
			return exam.Assessment{}, err
		}
		value.ID = id
	}
	value.CreatedAt, value.UpdatedAt = now, now
	doc, err := json.Marshal(value)
	if err != nil {
		return exam.Assessment{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO exam_assessments(id,course_id,title,status,document_json,created_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?)`, value.ID, value.CourseID, value.Title, value.Status, doc, now.UnixNano(), now.UnixNano())
	if err != nil {
		return exam.Assessment{}, err
	}
	return value, nil
}

func (s *Store) scanAssessment(scanner interface{ Scan(...any) error }) (exam.Assessment, error) {
	var value exam.Assessment
	var doc []byte
	err := scanner.Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return exam.Assessment{}, ErrNotFound
	}
	if err != nil {
		return exam.Assessment{}, err
	}
	if err := json.Unmarshal(doc, &value); err != nil {
		return exam.Assessment{}, err
	}
	return value, nil
}

func (s *Store) GetAssessment(ctx context.Context, id string) (exam.Assessment, error) {
	row := s.db.QueryRowContext(ctx, `SELECT document_json FROM exam_assessments WHERE id=?`, id)
	return s.scanAssessment(row)
}

func (s *Store) ListAssessments(ctx context.Context) ([]exam.Assessment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT document_json FROM exam_assessments ORDER BY updated_at_ns DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]exam.Assessment, 0)
	for rows.Next() {
		value, err := s.scanAssessment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func (s *Store) UpdateAssessment(ctx context.Context, value exam.Assessment, now time.Time) (exam.Assessment, error) {
	value.UpdatedAt = now
	doc, err := json.Marshal(value)
	if err != nil {
		return exam.Assessment{}, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE exam_assessments SET course_id=?,title=?,status=?,document_json=?,updated_at_ns=? WHERE id=?`,
		value.CourseID, value.Title, value.Status, doc, now.UnixNano(), value.ID)
	if err != nil {
		return exam.Assessment{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return exam.Assessment{}, err
	}
	if affected == 0 {
		return exam.Assessment{}, ErrNotFound
	}
	return value, nil
}

func (s *Store) DeleteAssessment(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM exam_attempts WHERE exam_id=?`, id); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM exam_assessments WHERE id=?`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	_ = os.RemoveAll(filepath.Join(s.dir, "exams", id))
	return nil
}

// AssessmentWorkDir is the per-exam scratch directory where uploaded source
// material is written for the agent to read.
func (s *Store) AssessmentWorkDir(examID string) string {
	return filepath.Join(s.dir, "exams", examID, "work")
}

func (s *Store) GetAssessmentAttempt(ctx context.Context, examID string) (exam.AssessmentAttempt, error) {
	row := s.db.QueryRowContext(ctx, `SELECT document_json FROM exam_attempts WHERE exam_id=? ORDER BY updated_at_ns DESC, id DESC LIMIT 1`, examID)
	var raw []byte
	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return exam.AssessmentAttempt{}, ErrNotFound
	}
	if err != nil {
		return exam.AssessmentAttempt{}, err
	}
	var value exam.AssessmentAttempt
	if err := json.Unmarshal(raw, &value); err != nil {
		return exam.AssessmentAttempt{}, err
	}
	return value, nil
}

func (s *Store) SaveAssessmentAttempt(ctx context.Context, value exam.AssessmentAttempt, now time.Time) (exam.AssessmentAttempt, error) {
	if value.ID == "" {
		id, err := newRecordID("att")
		if err != nil {
			return exam.AssessmentAttempt{}, err
		}
		value.ID = id
	}
	value.UpdatedAt = now
	if value.Answers == nil {
		value.Answers = map[string]any{}
	}
	doc, err := json.Marshal(value)
	if err != nil {
		return exam.AssessmentAttempt{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO exam_attempts(id,exam_id,status,document_json,started_at_ns,submitted_at_ns,graded_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET status=excluded.status,document_json=excluded.document_json,started_at_ns=excluded.started_at_ns,submitted_at_ns=excluded.submitted_at_ns,graded_at_ns=excluded.graded_at_ns,updated_at_ns=excluded.updated_at_ns`,
		value.ID, value.ExamID, value.Status, doc, nullableUnix(value.StartedAt), nullableUnix(value.SubmittedAt), nullableUnix(value.GradedAt), now.UnixNano())
	if err != nil {
		return exam.AssessmentAttempt{}, err
	}
	return value, nil
}

func (s *Store) DeleteAssessmentAttempt(ctx context.Context, examID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM exam_attempts WHERE exam_id=?`, examID)
	return err
}

func nullableUnix(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UnixNano()
}
