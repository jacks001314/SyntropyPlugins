package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ai_teacher_board/internal/course"
)

func (s *Store) CreateCourse(ctx context.Context, value course.Course, idempotencyKey, requestHash string) (course.Course, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return course.Course{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO courses(
		id,idempotency_key,request_hash,title,goal,status,language,document_json,created_at_ns,updated_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		value.ID, idempotencyKey, requestHash, value.Title, value.Goal, value.Status, value.Language,
		encoded, value.CreatedAt.UnixNano(), value.UpdatedAt.UnixNano())
	if err != nil {
		var id, existingHash string
		lookupErr := s.db.QueryRowContext(ctx, `SELECT id,request_hash FROM courses WHERE idempotency_key=?`, idempotencyKey).Scan(&id, &existingHash)
		if lookupErr == nil {
			if existingHash != requestHash {
				return course.Course{}, ErrIdempotencyConflict
			}
			return s.GetCourse(ctx, id)
		}
		return course.Course{}, err
	}
	return s.GetCourse(ctx, value.ID)
}

func (s *Store) GetCourse(ctx context.Context, id string) (course.Course, error) {
	var document []byte
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT document_json,created_at_ns,updated_at_ns FROM courses WHERE id=?`, id).Scan(&document, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return course.Course{}, ErrNotFound
	}
	if err != nil {
		return course.Course{}, err
	}
	var value course.Course
	if err := json.Unmarshal(document, &value); err != nil {
		return course.Course{}, err
	}
	value.CreatedAt = unixTime(created)
	value.UpdatedAt = unixTime(updated)
	return value, nil
}

func (s *Store) ListCourses(ctx context.Context) ([]course.Course, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,document_json,created_at_ns,updated_at_ns FROM courses ORDER BY updated_at_ns DESC,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]course.Course, 0)
	for rows.Next() {
		var id string
		var document []byte
		var created, updated int64
		if err := rows.Scan(&id, &document, &created, &updated); err != nil {
			return nil, err
		}
		var value course.Course
		if err := json.Unmarshal(document, &value); err != nil {
			return nil, err
		}
		value.ID = id
		value.CreatedAt = unixTime(created)
		value.UpdatedAt = unixTime(updated)
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) UpdateCourse(ctx context.Context, value course.Course, updatedAt time.Time) (course.Course, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return course.Course{}, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE courses SET title=?,goal=?,status=?,language=?,document_json=?,updated_at_ns=? WHERE id=?`,
		value.Title, value.Goal, value.Status, value.Language, encoded, updatedAt.UnixNano(), value.ID)
	if err != nil {
		return course.Course{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return course.Course{}, err
	}
	if affected != 1 {
		return course.Course{}, ErrNotFound
	}
	return s.GetCourse(ctx, value.ID)
}

func (s *Store) AttachCourseLesson(ctx context.Context, courseID, outlineLessonID, lessonID string, updatedAt time.Time) (course.Course, error) {
	value, err := s.GetCourse(ctx, courseID)
	if err != nil {
		return course.Course{}, err
	}
	if !value.AttachLesson(outlineLessonID, lessonID) {
		return course.Course{}, ErrNotFound
	}
	return s.UpdateCourse(ctx, value, updatedAt)
}
