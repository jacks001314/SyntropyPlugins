package sqlite

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai_teacher_board/internal/mastery"
)

const (
	SessionActive    = "active"
	SessionCompleted = "completed"
)

type Session struct {
	ID             string     `json:"id"`
	LessonID       string     `json:"lessonId"`
	IdempotencyKey string     `json:"idempotencyKey,omitempty"`
	Mode           string     `json:"mode"`
	State          string     `json:"state"`
	CurrentIndex   int        `json:"currentIndex"`
	CurrentStepID  string     `json:"currentStepId,omitempty"`
	StartedAt      time.Time  `json:"startedAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	CompletedAt    *time.Time `json:"completedAt,omitempty"`
}

type Answer struct {
	ID          string     `json:"id"`
	SessionID   string     `json:"sessionId"`
	LessonID    string     `json:"lessonId"`
	StepID      string     `json:"stepId"`
	CheckID     string     `json:"checkId"`
	AnswerKey   string     `json:"answerKey"`
	Value       any        `json:"answer"`
	Confidence  string     `json:"confidence,omitempty"`
	HintsUsed   int        `json:"hintsUsed,omitempty"`
	Correct     bool       `json:"correct"`
	NeedsReview bool       `json:"needsReview"`
	Feedback    string     `json:"feedback"`
	ReviewedAt  *time.Time `json:"reviewedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type Event struct {
	Sequence int       `json:"sequence"`
	Kind     string    `json:"kind"`
	Payload  any       `json:"payload,omitempty"`
	At       time.Time `json:"at"`
}

type ConceptEvidence struct {
	ConceptID string
	Label     string
}

type AnswerInput struct {
	SessionID   string
	LessonID    string
	StepID      string
	CheckID     string
	AnswerKey   string
	Value       any
	Confidence  string
	HintsUsed   int
	Correct     bool
	NeedsReview bool
	Feedback    string
	Prompt      string
	Concepts    []ConceptEvidence
	Now         time.Time
}

type ReviewInput struct {
	ID       string
	Correct  bool
	Feedback string
	Prompt   string
	Concepts []ConceptEvidence
	Now      time.Time
}

type Mistake struct {
	LessonID     string     `json:"lessonId"`
	LessonTitle  string     `json:"lessonTitle"`
	CheckID      string     `json:"checkId"`
	StepID       string     `json:"stepId"`
	Prompt       string     `json:"prompt"`
	ConceptIDs   []string   `json:"conceptIds,omitempty"`
	WrongCount   int        `json:"wrongCount"`
	FirstWrongAt time.Time  `json:"firstWrongAt"`
	LastWrongAt  time.Time  `json:"lastWrongAt"`
	DueAt        time.Time  `json:"dueAt"`
	ResolvedAt   *time.Time `json:"resolvedAt,omitempty"`
}

func (s *Store) CreateSession(ctx context.Context, value Session, idempotencyKey, requestHash string) (Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	if existing, lookupErr := sessionByIdempotencyKey(ctx, tx, idempotencyKey); lookupErr == nil {
		if existing.requestHash != requestHash {
			return Session{}, ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return Session{}, commitErr
		}
		existing.Session.IdempotencyKey = idempotencyKey
		return existing.Session, nil
	} else if !errors.Is(lookupErr, sql.ErrNoRows) {
		return Session{}, lookupErr
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sessions SET state=?,updated_at_ns=?,completed_at_ns=?
		WHERE lesson_id=? AND state=?`, SessionCompleted, value.StartedAt.UnixNano(), value.StartedAt.UnixNano(), value.LessonID, SessionActive); err != nil {
		return Session{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions(id,lesson_id,idempotency_key,request_hash,mode,state,current_index,current_step_id,started_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.LessonID, idempotencyKey, requestHash, value.Mode, SessionActive,
		value.CurrentIndex, value.CurrentStepID, value.StartedAt.UnixNano(), value.UpdatedAt.UnixNano())
	if err != nil {
		_ = tx.Rollback()
		if existing, lookupErr := sessionByIdempotencyKey(ctx, s.db, idempotencyKey); lookupErr == nil {
			if existing.requestHash != requestHash {
				return Session{}, ErrIdempotencyConflict
			}
			existing.Session.IdempotencyKey = idempotencyKey
			return existing.Session, nil
		}
		return Session{}, err
	}
	if err := appendEventTx(ctx, tx, value.ID, "started", map[string]any{
		"lessonId": value.LessonID, "mode": value.Mode, "stepId": value.CurrentStepID,
	}, value.StartedAt); err != nil {
		return Session{}, err
	}
	if err := tx.Commit(); err != nil {
		return Session{}, err
	}
	return s.GetSession(ctx, value.ID)
}

type keyedSession struct {
	Session
	requestHash string
}

func sessionByIdempotencyKey(ctx context.Context, q queryer, key string) (keyedSession, error) {
	var item keyedSession
	var started, updated int64
	var completed sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id,lesson_id,request_hash,mode,state,current_index,current_step_id,started_at_ns,updated_at_ns,completed_at_ns
		FROM sessions WHERE idempotency_key=?`, key).Scan(
		&item.ID, &item.LessonID, &item.requestHash, &item.Mode, &item.State, &item.CurrentIndex,
		&item.CurrentStepID, &started, &updated, &completed)
	if err != nil {
		return keyedSession{}, err
	}
	item.StartedAt = unixTime(started)
	item.UpdatedAt = unixTime(updated)
	if completed.Valid {
		at := unixTime(completed.Int64)
		item.CompletedAt = &at
	}
	return item, nil
}

func (s *Store) GetSession(ctx context.Context, id string) (Session, error) {
	return loadSession(ctx, s.db, `WHERE id=?`, id)
}

func (s *Store) CurrentSession(ctx context.Context) (Session, error) {
	return loadSession(ctx, s.db, `WHERE state=? ORDER BY updated_at_ns DESC,id DESC LIMIT 1`, SessionActive)
}

func (s *Store) ActiveSessionForLesson(ctx context.Context, lessonID string) (Session, error) {
	return loadSession(ctx, s.db, `WHERE lesson_id=? AND state=? ORDER BY updated_at_ns DESC,id DESC LIMIT 1`, lessonID, SessionActive)
}

func loadSession(ctx context.Context, q queryer, where string, args ...any) (Session, error) {
	var item Session
	var started, updated int64
	var completed sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id,lesson_id,mode,state,current_index,current_step_id,started_at_ns,updated_at_ns,completed_at_ns
		FROM sessions `+where, args...).Scan(
		&item.ID, &item.LessonID, &item.Mode, &item.State, &item.CurrentIndex,
		&item.CurrentStepID, &started, &updated, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	item.StartedAt = unixTime(started)
	item.UpdatedAt = unixTime(updated)
	if completed.Valid {
		at := unixTime(completed.Int64)
		item.CompletedAt = &at
	}
	return item, nil
}

func (s *Store) MoveSession(ctx context.Context, id string, expectedIndex, nextIndex int, nextStepID, nextState string, now time.Time, eventPayload any) (Session, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	var completedAt any
	if nextState == SessionCompleted {
		completedAt = now.UnixNano()
	}
	result, err := tx.ExecContext(ctx, `UPDATE sessions SET current_index=?,current_step_id=?,state=?,updated_at_ns=?,completed_at_ns=?
		WHERE id=? AND current_index=?`, nextIndex, nextStepID, nextState, now.UnixNano(), completedAt, id, expectedIndex)
	if err != nil {
		return Session{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Session{}, err
	}
	if affected != 1 {
		return Session{}, ErrConflict
	}
	kind := "advanced"
	if nextState == SessionCompleted {
		kind = "completed"
	} else if eventPayload != nil {
		if value, ok := eventPayload.(map[string]any); ok {
			if delta, exists := value["delta"]; exists && fmt.Sprint(delta) == "-1" {
				kind = "rewound"
			}
		}
	}
	if err := appendEventTx(ctx, tx, id, kind, eventPayload, now); err != nil {
		return Session{}, err
	}
	if err := tx.Commit(); err != nil {
		return Session{}, err
	}
	return s.GetSession(ctx, id)
}

func (s *Store) SaveAnswer(ctx context.Context, input AnswerInput) (Answer, error) {
	encoded, err := json.Marshal(input.Value)
	if err != nil {
		return Answer{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Answer{}, err
	}
	defer tx.Rollback()
	existing, lookupErr := answerByKey(ctx, tx, input.SessionID, input.CheckID, input.AnswerKey)
	if lookupErr == nil {
		if !bytes.Equal(existing.encoded, encoded) || existing.Answer.Confidence != input.Confidence || existing.Answer.HintsUsed != input.HintsUsed {
			return Answer{}, ErrIdempotencyConflict
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return Answer{}, commitErr
		}
		return existing.Answer, nil
	}
	if !errors.Is(lookupErr, sql.ErrNoRows) {
		return Answer{}, lookupErr
	}
	id, err := newRecordID("ans")
	if err != nil {
		return Answer{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO session_answers(
		id,session_id,lesson_id,step_id,check_id,answer_key,answer_json,confidence,hints_used,
		correct,needs_review,feedback,reviewed_at_ns,created_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, input.SessionID, input.LessonID, input.StepID, input.CheckID, input.AnswerKey,
		encoded, input.Confidence, input.HintsUsed, boolInt(input.Correct), boolInt(input.NeedsReview),
		input.Feedback, nil, input.Now.UnixNano())
	if err != nil {
		return Answer{}, err
	}
	if !input.NeedsReview {
		if err := recordGradedEvidence(ctx, tx, input.LessonID, input.StepID, input.CheckID, id,
			input.Prompt, input.Concepts, input.Correct, input.Confidence, input.HintsUsed, input.Now); err != nil {
			return Answer{}, err
		}
	}
	if err := appendEventTx(ctx, tx, input.SessionID, "answered", map[string]any{
		"answerId": id, "checkId": input.CheckID, "correct": input.Correct,
		"needsReview": input.NeedsReview, "confidence": input.Confidence,
	}, input.Now); err != nil {
		return Answer{}, err
	}
	if err := tx.Commit(); err != nil {
		return Answer{}, err
	}
	return s.GetAnswer(ctx, id)
}

func (s *Store) GetAnswer(ctx context.Context, id string) (Answer, error) {
	item, err := answerByID(ctx, s.db, id)
	if err != nil {
		return Answer{}, err
	}
	return item.Answer, nil
}

func (s *Store) ReviewAnswer(ctx context.Context, input ReviewInput) (Answer, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Answer{}, err
	}
	defer tx.Rollback()
	existing, err := answerByID(ctx, tx, input.ID)
	if err != nil {
		return Answer{}, err
	}
	if !existing.Answer.NeedsReview {
		return Answer{}, ErrConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE session_answers SET correct=?,needs_review=0,feedback=?,reviewed_at_ns=? WHERE id=? AND needs_review=1`,
		boolInt(input.Correct), strings.TrimSpace(input.Feedback), input.Now.UnixNano(), input.ID)
	if err != nil {
		return Answer{}, err
	}
	if err := recordGradedEvidence(ctx, tx, existing.Answer.LessonID, existing.Answer.StepID, existing.Answer.CheckID,
		existing.Answer.ID, input.Prompt, input.Concepts, input.Correct, existing.Answer.Confidence, existing.Answer.HintsUsed, input.Now); err != nil {
		return Answer{}, err
	}
	if err := appendEventTx(ctx, tx, existing.Answer.SessionID, "reviewed", map[string]any{
		"answerId": input.ID, "checkId": existing.Answer.CheckID, "correct": input.Correct,
	}, input.Now); err != nil {
		return Answer{}, err
	}
	if err := tx.Commit(); err != nil {
		return Answer{}, err
	}
	return s.GetAnswer(ctx, input.ID)
}

// LessonCheckInput is one answer to an inline check on a lesson board. It is
// stored in the same mastery and mistake tables as a session answer or a
// practice attempt, so the classroom, practice page and mistake book agree.
type LessonCheckInput struct {
	LessonID   string
	StepID     string
	CheckID    string
	Prompt     string
	AnswerID   string
	Concepts   []ConceptEvidence
	Correct    bool
	Confidence string
	HintsUsed  int
	Now        time.Time
}

// RecordLessonCheck applies one graded inline check to concept mastery and the
// mistake book. It mirrors the evidence a session answer writes, without
// needing a running session.
func (s *Store) RecordLessonCheck(ctx context.Context, input LessonCheckInput) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := recordGradedEvidence(ctx, tx, input.LessonID, input.StepID, input.CheckID, input.AnswerID,
		input.Prompt, input.Concepts, input.Correct, input.Confidence, input.HintsUsed, input.Now); err != nil {
		return err
	}
	return tx.Commit()
}
func recordGradedEvidence(ctx context.Context, tx *sql.Tx, lessonID, stepID, checkID, answerID, prompt string, concepts []ConceptEvidence, correct bool, confidence string, hints int, now time.Time) error {
	if err := updateMasteryTx(ctx, tx, concepts, correct, confidence, hints, now); err != nil {
		return err
	}
	if strings.TrimSpace(lessonID) == "" {
		return nil
	}
	return updateMistakeTx(ctx, tx, lessonID, stepID, checkID, answerID, prompt, concepts, correct, now)
}

func updateMasteryTx(ctx context.Context, tx *sql.Tx, concepts []ConceptEvidence, correct bool, confidence string, hints int, now time.Time) error {
	for _, evidence := range concepts {
		conceptID := strings.TrimSpace(evidence.ConceptID)
		if conceptID == "" {
			continue
		}
		state := mastery.New(conceptID, evidence.Label)
		var known float64
		var attempts, correctCount, streak, fragile int
		var misconceptions []byte
		var lastSeen, updated int64
		err := tx.QueryRowContext(ctx, `SELECT p_known,attempts,correct,streak,fragile,misconceptions_json,last_seen_at_ns,updated_at_ns
			FROM concept_mastery WHERE concept_id=?`, conceptID).Scan(
			&known, &attempts, &correctCount, &streak, &fragile, &misconceptions, &lastSeen, &updated)
		if err == nil {
			state.PKnown = known
			state.Attempts = attempts
			state.Correct = correctCount
			state.Streak = streak
			state.Fragile = fragile
			if err := decodeJSON(misconceptions, &state.Misconceptions); err != nil {
				return err
			}
			state.LastSeen = unixTime(lastSeen)
			state.UpdatedAt = unixTime(updated)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if strings.TrimSpace(evidence.Label) != "" {
			state.Label = strings.TrimSpace(evidence.Label)
		}
		state = mastery.Apply(state, mastery.Evidence{Correct: correct, Confidence: confidence, HintsUsed: hints}, now)
		encoded, err := json.Marshal(state.Misconceptions)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO concept_mastery(
			concept_id,label,p_known,attempts,correct,streak,fragile,misconceptions_json,last_seen_at_ns,updated_at_ns
		) VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(concept_id) DO UPDATE SET label=excluded.label,p_known=excluded.p_known,
			attempts=excluded.attempts,correct=excluded.correct,streak=excluded.streak,fragile=excluded.fragile,
			misconceptions_json=excluded.misconceptions_json,last_seen_at_ns=excluded.last_seen_at_ns,updated_at_ns=excluded.updated_at_ns`,
			state.ConceptID, state.Label, state.PKnown, state.Attempts, state.Correct, state.Streak,
			state.Fragile, encoded, state.LastSeen.UnixNano(), state.UpdatedAt.UnixNano())
		if err != nil {
			return err
		}
	}
	return nil
}

func updateMistakeTx(ctx context.Context, tx *sql.Tx, lessonID, stepID, checkID, answerID, prompt string, concepts []ConceptEvidence, correct bool, now time.Time) error {
	var wrongCount int
	var firstWrong, lastWrong int64
	var resolved sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT wrong_count,first_wrong_at_ns,last_wrong_at_ns,resolved_at_ns
		FROM mistakes WHERE lesson_id=? AND check_id=?`, lessonID, checkID).Scan(&wrongCount, &firstWrong, &lastWrong, &resolved)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !correct {
		conceptIDs := make([]string, 0, len(concepts))
		for _, concept := range concepts {
			if value := strings.TrimSpace(concept.ConceptID); value != "" {
				conceptIDs = append(conceptIDs, value)
			}
		}
		encodedConcepts, marshalErr := json.Marshal(conceptIDs)
		if marshalErr != nil {
			return marshalErr
		}
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.ExecContext(ctx, `INSERT INTO mistakes(lesson_id,check_id,step_id,prompt,concept_ids_json,
				wrong_count,first_wrong_at_ns,last_wrong_at_ns,last_answer_id,resolved_at_ns,updated_at_ns)
				VALUES(?,?,?,?,?,1,?,?,?,NULL,?)`, lessonID, checkID, stepID, prompt, encodedConcepts,
				now.UnixNano(), now.UnixNano(), answerID, now.UnixNano())
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE mistakes SET step_id=?,prompt=?,concept_ids_json=?,wrong_count=?,
				last_wrong_at_ns=?,last_answer_id=?,resolved_at_ns=NULL,updated_at_ns=?
				WHERE lesson_id=? AND check_id=?`, stepID, prompt, encodedConcepts, wrongCount+1,
				now.UnixNano(), answerID, now.UnixNano(), lessonID, checkID)
		}
		return err
	}
	if errors.Is(err, sql.ErrNoRows) || resolved.Valid {
		return nil
	}
	lastWrongTime := unixTime(lastWrong)
	if now.UTC().Format("2006-01-02") > lastWrongTime.UTC().Format("2006-01-02") {
		_, err = tx.ExecContext(ctx, `UPDATE mistakes SET resolved_at_ns=?,last_answer_id=?,updated_at_ns=?
			WHERE lesson_id=? AND check_id=?`, now.UnixNano(), answerID, now.UnixNano(), lessonID, checkID)
	}
	return err
}

func (s *Store) AnswersForSession(ctx context.Context, sessionID string) ([]Answer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,session_id,lesson_id,step_id,check_id,answer_key,answer_json,
		confidence,hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns
		FROM session_answers WHERE session_id=? ORDER BY created_at_ns,id`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Answer, 0)
	for rows.Next() {
		item, err := scanAnswer(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item.Answer)
	}
	return result, rows.Err()
}

type storedAnswer struct {
	Answer
	encoded []byte
}

func answerByID(ctx context.Context, q queryer, id string) (storedAnswer, error) {
	row := q.QueryRowContext(ctx, `SELECT id,session_id,lesson_id,step_id,check_id,answer_key,answer_json,
		confidence,hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns
		FROM session_answers WHERE id=?`, id)
	item, err := scanAnswer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return storedAnswer{}, ErrNotFound
	}
	return item, err
}

func answerByKey(ctx context.Context, q queryer, sessionID, checkID, answerKey string) (storedAnswer, error) {
	row := q.QueryRowContext(ctx, `SELECT id,session_id,lesson_id,step_id,check_id,answer_key,answer_json,
		confidence,hints_used,correct,needs_review,feedback,reviewed_at_ns,created_at_ns
		FROM session_answers WHERE session_id=? AND check_id=? AND answer_key=?`, sessionID, checkID, answerKey)
	return scanAnswer(row)
}

type scanner interface {
	Scan(...any) error
}

func scanAnswer(row scanner) (storedAnswer, error) {
	var item storedAnswer
	var encoded []byte
	var correct, needsReview int
	var reviewed sql.NullInt64
	var created int64
	err := row.Scan(&item.ID, &item.SessionID, &item.LessonID, &item.StepID, &item.CheckID,
		&item.AnswerKey, &encoded, &item.Confidence, &item.HintsUsed, &correct, &needsReview,
		&item.Feedback, &reviewed, &created)
	if err != nil {
		return storedAnswer{}, err
	}
	if err := json.Unmarshal(encoded, &item.Value); err != nil {
		return storedAnswer{}, err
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

func (s *Store) ListEvents(ctx context.Context, sessionID string, limit int) ([]Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `SELECT sequence,kind,payload_json,at_ns FROM session_events
		WHERE session_id=? ORDER BY sequence DESC LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Event, 0)
	for rows.Next() {
		var item Event
		var payload []byte
		var at int64
		if err := rows.Scan(&item.Sequence, &item.Kind, &payload, &at); err != nil {
			return nil, err
		}
		if err := decodeJSON(payload, &item.Payload); err != nil {
			return nil, err
		}
		item.At = unixTime(at)
		result = append(result, item)
	}
	for left, right := 0, len(result)-1; left < right; left, right = left+1, right-1 {
		result[left], result[right] = result[right], result[left]
	}
	return result, rows.Err()
}

func (s *Store) ListMastery(ctx context.Context) ([]mastery.State, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT concept_id,label,p_known,attempts,correct,streak,fragile,
		misconceptions_json,last_seen_at_ns,updated_at_ns FROM concept_mastery ORDER BY p_known,label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]mastery.State, 0)
	for rows.Next() {
		var item mastery.State
		var misconceptions []byte
		var lastSeen, updated int64
		if err := rows.Scan(&item.ConceptID, &item.Label, &item.PKnown, &item.Attempts, &item.Correct,
			&item.Streak, &item.Fragile, &misconceptions, &lastSeen, &updated); err != nil {
			return nil, err
		}
		if err := decodeJSON(misconceptions, &item.Misconceptions); err != nil {
			return nil, err
		}
		item.LastSeen = unixTime(lastSeen)
		item.UpdatedAt = unixTime(updated)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) ListMistakes(ctx context.Context, includeResolved bool, limit int) ([]Mistake, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	query := `SELECT m.lesson_id,l.title,m.check_id,m.step_id,m.prompt,m.concept_ids_json,m.wrong_count,
		m.first_wrong_at_ns,m.last_wrong_at_ns,m.resolved_at_ns
		FROM mistakes m JOIN lessons l ON l.id=m.lesson_id`
	if !includeResolved {
		query += ` WHERE m.resolved_at_ns IS NULL`
	}
	query += ` ORDER BY CASE WHEN m.resolved_at_ns IS NULL THEN 0 ELSE 1 END,
		m.last_wrong_at_ns, m.lesson_id, m.check_id LIMIT ?`
	rows, err := s.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Mistake, 0)
	for rows.Next() {
		var item Mistake
		var concepts []byte
		var firstWrong, lastWrong int64
		var resolved sql.NullInt64
		if err := rows.Scan(&item.LessonID, &item.LessonTitle, &item.CheckID, &item.StepID, &item.Prompt,
			&concepts, &item.WrongCount, &firstWrong, &lastWrong, &resolved); err != nil {
			return nil, err
		}
		if err := decodeJSON(concepts, &item.ConceptIDs); err != nil {
			return nil, err
		}
		item.FirstWrongAt = unixTime(firstWrong)
		item.LastWrongAt = unixTime(lastWrong)
		item.DueAt = item.LastWrongAt.Add(24 * time.Hour)
		if resolved.Valid {
			at := unixTime(resolved.Int64)
			item.ResolvedAt = &at
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func appendEventTx(ctx context.Context, tx *sql.Tx, sessionID, kind string, payload any, at time.Time) error {
	var sequence int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0)+1 FROM session_events WHERE session_id=?`, sessionID).Scan(&sequence); err != nil {
		return err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO session_events(session_id,sequence,kind,payload_json,at_ns) VALUES(?,?,?,?,?)`,
		sessionID, sequence, kind, encoded, at.UnixNano())
	return err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func newRecordID(prefix string) (string, error) {
	random := make([]byte, 10)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(random), nil
}
