package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ai_teacher_board/internal/lesson"
)

const (
	DocumentSettings = "settings"
	DocumentPlan     = "plan"
)

type LessonAside struct {
	ID           string        `json:"id"`
	LessonID     string        `json:"lessonId"`
	Kind         string        `json:"kind"`
	AnchorStepID string        `json:"anchorStepId"`
	Label        string        `json:"label"`
	Steps        []lesson.Step `json:"steps"`
	CreatedAt    time.Time     `json:"createdAt"`
	UpdatedAt    time.Time     `json:"updatedAt"`
}

type StudyItem struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Subtitle    string          `json:"subtitle,omitempty"`
	SourceQuery string          `json:"sourceQuery,omitempty"`
	Content     json.RawMessage `json:"content"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

type ExamRecord struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Day       string    `json:"day"`
	CourseID  string    `json:"courseId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Store) CreateLessonAside(ctx context.Context, value LessonAside, now time.Time) (LessonAside, error) {
	id, err := newRecordID("asd")
	if err != nil {
		return LessonAside{}, err
	}
	value.ID = id
	value.CreatedAt, value.UpdatedAt = now, now
	steps, err := json.Marshal(value.Steps)
	if err != nil {
		return LessonAside{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO lesson_asides(id,lesson_id,kind,anchor_step_id,label,steps_json,created_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?)`, value.ID, value.LessonID, value.Kind, value.AnchorStepID, value.Label, steps, now.UnixNano(), now.UnixNano())
	if err != nil {
		return LessonAside{}, err
	}
	return value, nil
}

func (s *Store) ListLessonAsides(ctx context.Context, lessonID string) ([]LessonAside, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,lesson_id,kind,anchor_step_id,label,steps_json,created_at_ns,updated_at_ns
		FROM lesson_asides WHERE lesson_id=? ORDER BY created_at_ns,id`, lessonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]LessonAside, 0)
	for rows.Next() {
		var value LessonAside
		var raw []byte
		var created, updated int64
		if err := rows.Scan(&value.ID, &value.LessonID, &value.Kind, &value.AnchorStepID, &value.Label, &raw, &created, &updated); err != nil {
			return nil, err
		}
		if err := decodeJSON(raw, &value.Steps); err != nil {
			return nil, err
		}
		value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) CreateStudyItem(ctx context.Context, value StudyItem, now time.Time) (StudyItem, error) {
	id, err := newRecordID("itm")
	if err != nil {
		return StudyItem{}, err
	}
	value.ID = id
	value.CreatedAt, value.UpdatedAt = now, now
	content := []byte(value.Content)
	if len(content) == 0 || string(content) == "null" {
		content = []byte("{}")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO study_items(id,kind,title,subtitle,source_query,content_json,created_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?)`, value.ID, value.Kind, value.Title, value.Subtitle, value.SourceQuery, content, now.UnixNano(), now.UnixNano())
	if err != nil {
		return StudyItem{}, err
	}
	return s.GetStudyItem(ctx, value.ID)
}

func (s *Store) GetStudyItem(ctx context.Context, id string) (StudyItem, error) {
	var value StudyItem
	var content []byte
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT id,kind,title,subtitle,source_query,content_json,created_at_ns,updated_at_ns
		FROM study_items WHERE id=?`, id).Scan(&value.ID, &value.Kind, &value.Title, &value.Subtitle, &value.SourceQuery, &content, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return StudyItem{}, ErrNotFound
	}
	if err != nil {
		return StudyItem{}, err
	}
	value.Content = append(json.RawMessage(nil), content...)
	value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
	return value, nil
}

func (s *Store) ListStudyItems(ctx context.Context, kind string) ([]StudyItem, error) {
	query := `SELECT id,kind,title,subtitle,source_query,content_json,created_at_ns,updated_at_ns FROM study_items`
	args := []any{}
	if kind != "" {
		query += ` WHERE kind=?`
		args = append(args, kind)
	}
	query += ` ORDER BY updated_at_ns DESC,id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]StudyItem, 0)
	for rows.Next() {
		var value StudyItem
		var content []byte
		var created, updated int64
		if err := rows.Scan(&value.ID, &value.Kind, &value.Title, &value.Subtitle, &value.SourceQuery, &content, &created, &updated); err != nil {
			return nil, err
		}
		value.Content = append(json.RawMessage(nil), content...)
		value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) DeleteStudyItem(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM study_items WHERE id=?`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateMaterialSummary(ctx context.Context, id, summary string, now time.Time) (MaterialRecord, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE materials SET summary=?,updated_at_ns=? WHERE id=?`, summary, now.UnixNano(), id)
	if err != nil {
		return MaterialRecord{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return MaterialRecord{}, err
	}
	if affected != 1 {
		return MaterialRecord{}, ErrNotFound
	}
	return s.GetMaterial(ctx, id)
}

func (s *Store) GetDocument(ctx context.Context, name string) (json.RawMessage, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT document_json FROM setting_documents WHERE singleton=1`).Scan(&raw)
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

func (s *Store) SaveDocument(ctx context.Context, value any, now time.Time) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO setting_documents(singleton,document_json,updated_at_ns) VALUES(1,?,?)
		ON CONFLICT(singleton) DO UPDATE SET document_json=excluded.document_json,updated_at_ns=excluded.updated_at_ns`, raw, now.UnixNano())
	return err
}

func (s *Store) ListExams(ctx context.Context) ([]ExamRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,title,day,course_id,created_at_ns FROM plan_exams ORDER BY day,created_at_ns,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ExamRecord, 0)
	for rows.Next() {
		var value ExamRecord
		var created int64
		if err := rows.Scan(&value.ID, &value.Title, &value.Day, &value.CourseID, &created); err != nil {
			return nil, err
		}
		value.CreatedAt = unixTime(created)
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) CreateExam(ctx context.Context, value ExamRecord, now time.Time) (ExamRecord, error) {
	id, err := newRecordID("exm")
	if err != nil {
		return ExamRecord{}, err
	}
	value.ID = id
	value.CreatedAt = now
	_, err = s.db.ExecContext(ctx, `INSERT INTO plan_exams(id,title,day,course_id,created_at_ns) VALUES(?,?,?,?,?)`,
		value.ID, value.Title, value.Day, value.CourseID, now.UnixNano())
	if err != nil {
		return ExamRecord{}, err
	}
	return value, nil
}

func (s *Store) DeleteExam(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM plan_exams WHERE id=?`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// AppendLessonSteps appends asides (or other rendered steps) to the stored
// lesson so session playback and saved transcripts include them in order.
func (s *Store) AppendLessonSteps(ctx context.Context, lessonID string, steps []lesson.Step, now time.Time) (lesson.Lesson, error) {
	if len(steps) == 0 {
		return s.GetLesson(ctx, lessonID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return lesson.Lesson{}, err
	}
	defer tx.Rollback()
	var count, maxIndex int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(MAX(step_index),-1) FROM lesson_steps WHERE lesson_id=?`, lessonID).Scan(&count, &maxIndex); err != nil {
		return lesson.Lesson{}, err
	}
	if count == 0 {
		return lesson.Lesson{}, ErrNotFound
	}
	if count+len(steps) > 200 {
		return lesson.Lesson{}, ErrLessonTooLarge
	}
	for offset, step := range steps {
		if err := insertStep(ctx, tx, lessonID, maxIndex+1+offset, step); err != nil {
			return lesson.Lesson{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE lessons SET updated_at_ns=? WHERE id=?`, now.UnixNano(), lessonID); err != nil {
		return lesson.Lesson{}, err
	}
	if err := tx.Commit(); err != nil {
		return lesson.Lesson{}, err
	}
	return s.GetLesson(ctx, lessonID)
}
