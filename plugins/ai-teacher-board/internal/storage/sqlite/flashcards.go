package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"ai_teacher_board/internal/flashcard"
)

func (s *Store) CreateFlashcards(ctx context.Context, cards []flashcard.Card, idempotencyKey, requestHash string, now time.Time) ([]flashcard.Card, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	firstKey := idempotencyKey + "-1"
	var existingID, existingHash string
	err = tx.QueryRowContext(ctx, `SELECT id,request_hash FROM flashcards WHERE idempotency_key=?`, firstKey).Scan(&existingID, &existingHash)
	if err == nil {
		if existingHash != requestHash {
			return nil, ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return nil, commitErr
		}
		return s.ListFlashcards(ctx, false)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	for index := range cards {
		card := cards[index]
		if card.DueAt.IsZero() {
			card.DueAt = now
		}
		if card.CreatedAt.IsZero() {
			card.CreatedAt = now
		}
		card.UpdatedAt = now
		_, err = tx.ExecContext(ctx, `INSERT INTO flashcards(
			id,idempotency_key,request_hash,course_id,lesson_id,concept_id,front,back,ease,interval_days,
			reps,lapses,due_at_ns,created_at_ns,updated_at_ns
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			card.ID, fmt.Sprintf("%s-%d", idempotencyKey, index+1), requestHash, card.CourseID, card.LessonID,
			card.ConceptID, card.Front, card.Back, card.Ease, card.IntervalDays, card.Reps, card.Lapses,
			card.DueAt.UnixNano(), card.CreatedAt.UnixNano(), card.UpdatedAt.UnixNano())
		if err != nil {
			return nil, err
		}
		cards[index] = card
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return cards, nil
}

func (s *Store) ListFlashcards(ctx context.Context, dueOnly bool) ([]flashcard.Card, error) {
	query := `SELECT id,course_id,lesson_id,concept_id,front,back,ease,interval_days,reps,lapses,
		due_at_ns,created_at_ns,updated_at_ns FROM flashcards`
	var args []any
	if dueOnly {
		query += ` WHERE due_at_ns<=?`
		args = append(args, time.Now().UTC().UnixNano())
	}
	query += ` ORDER BY due_at_ns,id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]flashcard.Card, 0)
	for rows.Next() {
		var card flashcard.Card
		var due, created, updated int64
		if err := rows.Scan(&card.ID, &card.CourseID, &card.LessonID, &card.ConceptID, &card.Front,
			&card.Back, &card.Ease, &card.IntervalDays, &card.Reps, &card.Lapses,
			&due, &created, &updated); err != nil {
			return nil, err
		}
		card.DueAt = unixTime(due)
		card.CreatedAt = unixTime(created)
		card.UpdatedAt = unixTime(updated)
		result = append(result, card)
	}
	return result, rows.Err()
}

func (s *Store) GetFlashcard(ctx context.Context, id string) (flashcard.Card, error) {
	var card flashcard.Card
	var due, created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT id,course_id,lesson_id,concept_id,front,back,ease,interval_days,
		reps,lapses,due_at_ns,created_at_ns,updated_at_ns FROM flashcards WHERE id=?`, id).Scan(
		&card.ID, &card.CourseID, &card.LessonID, &card.ConceptID, &card.Front, &card.Back,
		&card.Ease, &card.IntervalDays, &card.Reps, &card.Lapses, &due, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return flashcard.Card{}, ErrNotFound
	}
	if err != nil {
		return flashcard.Card{}, err
	}
	card.DueAt = unixTime(due)
	card.CreatedAt = unixTime(created)
	card.UpdatedAt = unixTime(updated)
	return card, nil
}

func (s *Store) UpdateFlashcard(ctx context.Context, card flashcard.Card) (flashcard.Card, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE flashcards SET ease=?,interval_days=?,reps=?,lapses=?,
		due_at_ns=?,updated_at_ns=? WHERE id=?`, card.Ease, card.IntervalDays, card.Reps, card.Lapses,
		card.DueAt.UnixNano(), card.UpdatedAt.UnixNano(), card.ID)
	if err != nil {
		return flashcard.Card{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return flashcard.Card{}, err
	}
	if affected != 1 {
		return flashcard.Card{}, ErrNotFound
	}
	return s.GetFlashcard(ctx, card.ID)
}
