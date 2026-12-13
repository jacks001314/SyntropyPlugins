package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"ai_teacher_board/internal/practice"
)

type PracticeAttemptInput struct {
	SetID       string
	LessonID    string
	Item        practice.Item
	AnswerKey   string
	Value       any
	Confidence  string
	HintsUsed   int
	Correct     bool
	NeedsReview bool
	Feedback    string
	Concepts    []ConceptEvidence
	Now         time.Time
}

func (s *Store) CreatePracticeSet(ctx context.Context, value practice.Set, idempotencyKey, requestHash string) (practice.Set, error) {
	encoded, err := json.Marshal(value.Items)
	if err != nil {
		return practice.Set{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO practice_sets(
		id,idempotency_key,request_hash,course_id,lesson_id,title,items_json,created_at_ns,updated_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?)`,
		value.ID, idempotencyKey, requestHash, value.CourseID, value.LessonID, value.Title,
		encoded, value.CreatedAt.UnixNano(), value.UpdatedAt.UnixNano())
	if err != nil {
		var id, existingHash string
		lookupErr := s.db.QueryRowContext(ctx, `SELECT id,request_hash FROM practice_sets WHERE idempotency_key=?`, idempotencyKey).Scan(&id, &existingHash)
		if lookupErr == nil {
			if existingHash != requestHash {
				return practice.Set{}, ErrIdempotencyConflict
			}
			return s.GetPracticeSet(ctx, id)
		}
		return practice.Set{}, err
	}
	return s.GetPracticeSet(ctx, value.ID)
}

func (s *Store) GetPracticeSet(ctx context.Context, id string) (practice.Set, error) {
	var value practice.Set
	var encoded []byte
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT id,course_id,lesson_id,title,items_json,created_at_ns,updated_at_ns
		FROM practice_sets WHERE id=?`, id).Scan(
		&value.ID, &value.CourseID, &value.LessonID, &value.Title, &encoded, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return practice.Set{}, ErrNotFound
	}
	if err != nil {
		return practice.Set{}, err
	}
	if err := json.Unmarshal(encoded, &value.Items); err != nil {
		return practice.Set{}, err
	}
	value.CreatedAt = unixTime(created)
	value.UpdatedAt = unixTime(updated)
	return value, nil
}

func (s *Store) ListPracticeSets(ctx context.Context) ([]practice.Set, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,course_id,lesson_id,title,items_json,created_at_ns,updated_at_ns
		FROM practice_sets ORDER BY updated_at_ns DESC,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]practice.Set, 0)
	for rows.Next() {
		var value practice.Set
		var encoded []byte
		var created, updated int64
		if err := rows.Scan(&value.ID, &value.CourseID, &value.LessonID, &value.Title, &encoded, &created, &updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &value.Items); err != nil {
			return nil, err
		}
		value.CreatedAt = unixTime(created)
		value.UpdatedAt = unixTime(updated)
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) SavePracticeAttempt(ctx context.Context, input PracticeAttemptInput) (practice.Attempt, error) {
	encoded, err := json.Marshal(input.Value)
	if err != nil {
		return practice.Attempt{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return practice.Attempt{}, err
	}
	defer tx.Rollback()
	existing, lookupErr := practiceAttemptByKey(ctx, tx, input.SetID, input.Item.ID, input.AnswerKey)
	if lookupErr == nil {
		if !bytes.Equal(existing.encoded, encoded) || existing.Attempt.Confidence != input.Confidence || existing.Attempt.HintsUsed != input.HintsUsed {
			return practice.Attempt{}, ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return practice.Attempt{}, commitErr
		}
		return existing.Attempt, nil
	}
	if !errors.Is(lookupErr, sql.ErrNoRows) {
		return practice.Attempt{}, lookupErr
	}
	id, err := newRecordID("pra")
	if err != nil {
		return practice.Attempt{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO practice_attempts(
		id,set_id,item_id,lesson_id,answer_key,answer_json,confidence,hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, input.SetID, input.Item.ID, input.LessonID, input.AnswerKey, encoded, input.Confidence,
		input.HintsUsed, boolInt(input.Correct), boolInt(input.NeedsReview), input.Feedback, nil, input.Now.UnixNano())
	if err != nil {
		return practice.Attempt{}, err
	}
	if !input.NeedsReview {
		if err := recordGradedEvidence(ctx, tx, input.LessonID, "", input.Item.ID, id,
			input.Item.Prompt, input.Concepts, input.Correct, input.Confidence, input.HintsUsed, input.Now); err != nil {
			return practice.Attempt{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return practice.Attempt{}, err
	}
	return s.GetPracticeAttempt(ctx, id)
}

func (s *Store) ReviewPracticeAttempt(ctx context.Context, id string, correct bool, feedback, prompt string, concepts []ConceptEvidence, now time.Time) (practice.Attempt, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return practice.Attempt{}, err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT id,set_id,item_id,lesson_id,answer_key,answer_json,confidence,
		hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns FROM practice_attempts WHERE id=?`, id)
	existing, err := scanPracticeAttempt(row)
	if err != nil {
		return practice.Attempt{}, err
	}
	if !existing.Attempt.NeedsReview {
		return practice.Attempt{}, ErrConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE practice_attempts SET correct=?,needs_review=0,feedback=?,reviewed_at_ns=?
		WHERE id=? AND needs_review=1`, boolInt(correct), feedback, now.UnixNano(), id)
	if err != nil {
		return practice.Attempt{}, err
	}
	if err := recordGradedEvidence(ctx, tx, existing.Attempt.LessonID, "", existing.Attempt.ItemID, id,
		prompt, concepts, correct, existing.Attempt.Confidence, existing.Attempt.HintsUsed, now); err != nil {
		return practice.Attempt{}, err
	}
	if err := tx.Commit(); err != nil {
		return practice.Attempt{}, err
	}
	return s.GetPracticeAttempt(ctx, id)
}

func (s *Store) GetPracticeAttempt(ctx context.Context, id string) (practice.Attempt, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,set_id,item_id,lesson_id,answer_key,answer_json,confidence,
		hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns FROM practice_attempts WHERE id=?`, id)
	item, err := scanPracticeAttempt(row)
	if errors.Is(err, sql.ErrNoRows) {
		return practice.Attempt{}, ErrNotFound
	}
	return item.Attempt, err
}

func (s *Store) ListPracticeAttempts(ctx context.Context, setID string) ([]practice.Attempt, error) {
	query := `SELECT id,set_id,item_id,lesson_id,answer_key,answer_json,confidence,
		hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns FROM practice_attempts`
	var args []any
	if setID != "" {
		query += ` WHERE set_id=?`
		args = append(args, setID)
	}
	query += ` ORDER BY created_at_ns,id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]practice.Attempt, 0)
	for rows.Next() {
		item, err := scanPracticeAttempt(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item.Attempt)
	}
	return result, rows.Err()
}

type storedPracticeAttempt struct {
	practice.Attempt
	encoded []byte
}

func practiceAttemptByKey(ctx context.Context, q queryer, setID, itemID, answerKey string) (storedPracticeAttempt, error) {
	row := q.QueryRowContext(ctx, `SELECT id,set_id,item_id,lesson_id,answer_key,answer_json,confidence,
		hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns FROM practice_attempts
		WHERE set_id=? AND item_id=? AND answer_key=?`, setID, itemID, answerKey)
	return scanPracticeAttempt(row)
}

func scanPracticeAttempt(row scanner) (storedPracticeAttempt, error) {
	var item storedPracticeAttempt
	var encoded []byte
	var correct, needsReview int
	var reviewed sql.NullInt64
	var created int64
	err := row.Scan(&item.ID, &item.SetID, &item.ItemID, &item.LessonID, &item.AnswerKey, &encoded,
		&item.Confidence, &item.HintsUsed, &correct, &needsReview, &item.Feedback, &reviewed, &created)
	if err != nil {
		return storedPracticeAttempt{}, err
	}
	if err := json.Unmarshal(encoded, &item.Value); err != nil {
		return storedPracticeAttempt{}, err
	}
	item.encoded = append([]byte(nil), encoded...)
	item.Correct = correct != 0
	item.NeedsReview = needsReview != 0
	item.CreatedAt = unixTime(created)
	if reviewed.Valid {
		at := unixTime(reviewed.Int64)
		item.ReviewedAt = &at
	}
	return item, nil
}
