// Package sqlite owns the AI teacher board's durable, single-writer database.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ai_teacher_board/internal/lesson"
	_ "modernc.org/sqlite"
)

const SchemaVersion = 12

var (
	ErrNotFound            = errors.New("record not found")
	ErrConflict            = errors.New("record changed")
	ErrIdempotencyConflict = errors.New("idempotency key was already used for a different request")
	ErrLessonTooLarge      = errors.New("lesson has too many steps")
)

type Store struct {
	db  *sql.DB
	dir string
}

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type LessonSummary struct {
	ID                string    `json:"id"`
	Title             string    `json:"title"`
	CourseID          string    `json:"courseId,omitempty"`
	UnitID            string    `json:"unitId,omitempty"`
	LectureID         string    `json:"lectureId,omitempty"`
	OutlineLessonID   string    `json:"outlineLessonId,omitempty"`
	CourseTitle       string    `json:"courseTitle,omitempty"`
	UnitTitle         string    `json:"unitTitle,omitempty"`
	Summary           string    `json:"summary,omitempty"`
	Language          string    `json:"language,omitempty"`
	Level             string    `json:"level,omitempty"`
	Kind              string    `json:"kind,omitempty"`
	EstimatedMinutes  int       `json:"estimatedMinutes,omitempty"`
	Tags              []string  `json:"tags,omitempty"`
	TotalSteps        int       `json:"totalSteps"`
	TotalChecks       int       `json:"totalChecks"`
	CompletedSessions int       `json:"completedSessions"`
	ActiveSessionID   string    `json:"activeSessionId,omitempty"`
	SourceFormat      string    `json:"sourceFormat,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
	LastStudiedAt     time.Time `json:"lastStudiedAt,omitempty"`
}

type Stats struct {
	Lessons          int64 `json:"lessons"`
	Sessions         int64 `json:"sessions"`
	ActiveSessions   int64 `json:"activeSessions"`
	Answers          int64 `json:"answers"`
	PendingReviews   int64 `json:"pendingReviews"`
	OpenMistakes     int64 `json:"openMistakes"`
	ConceptsTaught   int64 `json:"conceptsTaught"`
	ConceptsMastered int64 `json:"conceptsMastered"`
}

func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("SQLite database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		return nil, err
	}
	database, err := sql.Open("sqlite", absolute)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	store := &Store{db: database, dir: filepath.Dir(absolute)}
	if err := store.migrate(context.Background()); err != nil {
		_ = database.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) migrate(ctx context.Context) error {
	for _, statement := range []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA foreign_keys=ON`,
		`PRAGMA busy_timeout=5000`,
		`PRAGMA synchronous=NORMAL`,
		`CREATE TABLE IF NOT EXISTS schema_meta (singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL)`,
		`INSERT OR IGNORE INTO schema_meta(singleton,version) VALUES(1,0)`,
	} {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize SQLite: %w", err)
		}
	}
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_meta WHERE singleton=1`).Scan(&version); err != nil {
		return err
	}
	if version > SchemaVersion {
		return fmt.Errorf("database schema %d is newer than supported %d", version, SchemaVersion)
	}
	if version == 0 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE lessons (
				id TEXT PRIMARY KEY,
				idempotency_key TEXT NOT NULL UNIQUE,
				request_hash TEXT NOT NULL,
				title TEXT NOT NULL,
				course_title TEXT NOT NULL,
				unit_title TEXT NOT NULL,
				summary TEXT NOT NULL,
				language TEXT NOT NULL,
				level TEXT NOT NULL,
				kind TEXT NOT NULL,
				depth TEXT NOT NULL,
				estimated_minutes INTEGER NOT NULL,
				tags_json BLOB NOT NULL,
				objectives_json BLOB NOT NULL,
				concepts_json BLOB NOT NULL,
				sources_json BLOB NOT NULL,
				source_format TEXT NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE TABLE lesson_steps (
				lesson_id TEXT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
				step_index INTEGER NOT NULL,
				step_id TEXT NOT NULL,
				title TEXT NOT NULL,
				say TEXT NOT NULL,
				source TEXT NOT NULL,
				goal INTEGER NOT NULL,
				concept_ids_json BLOB NOT NULL,
				ops_json BLOB NOT NULL,
				aside_json BLOB,
				check_json BLOB,
				PRIMARY KEY(lesson_id, step_index),
				UNIQUE(lesson_id, step_id)
			)`,
			`CREATE INDEX lesson_steps_lesson_order ON lesson_steps(lesson_id, step_index)`,
			`CREATE TABLE lesson_appends (
				idempotency_key TEXT PRIMARY KEY,
				lesson_id TEXT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
				request_hash TEXT NOT NULL,
				created_at_ns INTEGER NOT NULL
			)`,
			`CREATE TABLE sessions (
				id TEXT PRIMARY KEY,
				lesson_id TEXT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
				idempotency_key TEXT NOT NULL UNIQUE,
				request_hash TEXT NOT NULL,
				mode TEXT NOT NULL,
				state TEXT NOT NULL,
				current_index INTEGER NOT NULL,
				current_step_id TEXT NOT NULL,
				started_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL,
				completed_at_ns INTEGER
			)`,
			`CREATE INDEX sessions_lesson_activity ON sessions(lesson_id, state, updated_at_ns DESC)`,
			`CREATE INDEX sessions_activity ON sessions(state, updated_at_ns DESC)`,
			`CREATE TABLE session_answers (
				id TEXT PRIMARY KEY,
				session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
				lesson_id TEXT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
				step_id TEXT NOT NULL,
				check_id TEXT NOT NULL,
				answer_key TEXT NOT NULL,
				answer_json BLOB NOT NULL,
				confidence TEXT NOT NULL,
				hints_used INTEGER NOT NULL,
				correct INTEGER NOT NULL,
				needs_review INTEGER NOT NULL,
				feedback TEXT NOT NULL,
				reviewed_at_ns INTEGER,
				created_at_ns INTEGER NOT NULL,
				UNIQUE(session_id, check_id, answer_key)
			)`,
			`CREATE INDEX session_answers_session ON session_answers(session_id, created_at_ns, id)`,
			`CREATE INDEX session_answers_pending ON session_answers(needs_review, created_at_ns)`,
			`CREATE TABLE session_events (
				session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
				sequence INTEGER NOT NULL,
				kind TEXT NOT NULL,
				payload_json BLOB NOT NULL,
				at_ns INTEGER NOT NULL,
				PRIMARY KEY(session_id, sequence)
			)`,
			`CREATE TABLE concept_mastery (
				concept_id TEXT PRIMARY KEY,
				label TEXT NOT NULL,
				p_known REAL NOT NULL,
				attempts INTEGER NOT NULL,
				correct INTEGER NOT NULL,
				streak INTEGER NOT NULL,
				fragile INTEGER NOT NULL,
				misconceptions_json BLOB NOT NULL,
				last_seen_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE TABLE mistakes (
				lesson_id TEXT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
				check_id TEXT NOT NULL,
				step_id TEXT NOT NULL,
				prompt TEXT NOT NULL,
				concept_ids_json BLOB NOT NULL,
				wrong_count INTEGER NOT NULL,
				first_wrong_at_ns INTEGER NOT NULL,
				last_wrong_at_ns INTEGER NOT NULL,
				last_answer_id TEXT NOT NULL,
				resolved_at_ns INTEGER,
				updated_at_ns INTEGER NOT NULL,
				PRIMARY KEY(lesson_id, check_id)
			)`,
			`CREATE INDEX mistakes_open ON mistakes(resolved_at_ns, last_wrong_at_ns)`,
			`UPDATE schema_meta SET version=1 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 2 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`ALTER TABLE lessons ADD COLUMN course_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE lessons ADD COLUMN unit_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE lessons ADD COLUMN lecture_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE lessons ADD COLUMN outline_lesson_id TEXT NOT NULL DEFAULT ''`,
			`CREATE INDEX lessons_course_order ON lessons(course_id, unit_id, lecture_id, created_at_ns)`,
			`CREATE TABLE courses (
				id TEXT PRIMARY KEY,
				idempotency_key TEXT NOT NULL UNIQUE,
				request_hash TEXT NOT NULL,
				title TEXT NOT NULL,
				goal TEXT NOT NULL,
				status TEXT NOT NULL,
				language TEXT NOT NULL,
				document_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX courses_activity ON courses(updated_at_ns DESC)`,
			`CREATE TABLE practice_sets (
				id TEXT PRIMARY KEY,
				idempotency_key TEXT NOT NULL UNIQUE,
				request_hash TEXT NOT NULL,
				course_id TEXT NOT NULL,
				lesson_id TEXT NOT NULL,
				title TEXT NOT NULL,
				items_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX practice_sets_activity ON practice_sets(updated_at_ns DESC)`,
			`CREATE TABLE practice_attempts (
				id TEXT PRIMARY KEY,
				set_id TEXT NOT NULL REFERENCES practice_sets(id) ON DELETE CASCADE,
				item_id TEXT NOT NULL,
				lesson_id TEXT NOT NULL,
				answer_key TEXT NOT NULL,
				answer_json BLOB NOT NULL,
				confidence TEXT NOT NULL,
				hints_used INTEGER NOT NULL,
				correct INTEGER NOT NULL,
				needs_review INTEGER NOT NULL,
				feedback TEXT NOT NULL,
				reviewed_at_ns INTEGER,
				created_at_ns INTEGER NOT NULL,
				UNIQUE(set_id,item_id,answer_key)
			)`,
			`CREATE INDEX practice_attempts_set ON practice_attempts(set_id,created_at_ns,id)`,
			`CREATE TABLE flashcards (
				id TEXT PRIMARY KEY,
				idempotency_key TEXT NOT NULL UNIQUE,
				request_hash TEXT NOT NULL,
				course_id TEXT NOT NULL,
				lesson_id TEXT NOT NULL,
				concept_id TEXT NOT NULL,
				front TEXT NOT NULL,
				back TEXT NOT NULL,
				ease REAL NOT NULL,
				interval_days INTEGER NOT NULL,
				reps INTEGER NOT NULL,
				lapses INTEGER NOT NULL,
				due_at_ns INTEGER NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX flashcards_due ON flashcards(due_at_ns)`,
			`CREATE TABLE learner_profile (
				singleton INTEGER PRIMARY KEY CHECK(singleton=1),
				display_name TEXT NOT NULL,
				goals_json BLOB NOT NULL,
				strengths_json BLOB NOT NULL,
				weaknesses_json BLOB NOT NULL,
				preferences_json BLOB NOT NULL,
				notes TEXT NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE TABLE agent_requests (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL,
				status TEXT NOT NULL,
				course_id TEXT NOT NULL,
				lesson_id TEXT NOT NULL,
				session_id TEXT NOT NULL,
				step_id TEXT NOT NULL,
				check_id TEXT NOT NULL,
				prompt TEXT NOT NULL,
				payload_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX agent_requests_status ON agent_requests(status,created_at_ns)`,
			`UPDATE schema_meta SET version=2 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 2: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 3 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE chat_messages (
				id TEXT PRIMARY KEY,
				role TEXT NOT NULL,
				content TEXT NOT NULL,
				created_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX chat_messages_created ON chat_messages(created_at_ns, id)`,
			`UPDATE schema_meta SET version=3 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 3: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 4 {
		// v3 stored chat messages with only a random id, so two turns written in
		// the same nanosecond could sort in either order. v4 adds a monotonic
		// insertion sequence and rebuilds the table preserving row order.
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`ALTER TABLE chat_messages RENAME TO chat_messages_v3`,
			`CREATE TABLE chat_messages (
				seq INTEGER PRIMARY KEY AUTOINCREMENT,
				id TEXT NOT NULL UNIQUE,
				role TEXT NOT NULL,
				content TEXT NOT NULL,
				created_at_ns INTEGER NOT NULL
			)`,
			`INSERT INTO chat_messages(id, role, content, created_at_ns)
				SELECT id, role, content, created_at_ns FROM chat_messages_v3 ORDER BY created_at_ns, rowid`,
			`DROP TABLE chat_messages_v3`,
			`CREATE INDEX chat_messages_created ON chat_messages(created_at_ns, seq)`,
			`UPDATE schema_meta SET version=4 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 4: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 5 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS materials (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL,
				title TEXT NOT NULL,
				content TEXT NOT NULL,
				summary TEXT NOT NULL,
				source TEXT NOT NULL,
				course_id TEXT NOT NULL,
				pages INTEGER NOT NULL DEFAULT 0,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS materials_updated ON materials(updated_at_ns DESC)`,
			`CREATE TABLE IF NOT EXISTS study_items (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL,
				title TEXT NOT NULL,
				subtitle TEXT NOT NULL,
				source_query TEXT NOT NULL,
				content_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS study_items_kind ON study_items(kind,updated_at_ns DESC)`,
			`CREATE TABLE IF NOT EXISTS app_settings (
				singleton INTEGER PRIMARY KEY CHECK(singleton=1),
				document_json BLOB NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`UPDATE schema_meta SET version=5 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 5: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 6 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS lesson_asides (
				id TEXT PRIMARY KEY,
				lesson_id TEXT NOT NULL REFERENCES lessons(id) ON DELETE CASCADE,
				kind TEXT NOT NULL,
				anchor_step_id TEXT NOT NULL,
				label TEXT NOT NULL,
				steps_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS lesson_asides_lesson ON lesson_asides(lesson_id,created_at_ns,id)`,
			`CREATE TABLE IF NOT EXISTS setting_documents (
				singleton INTEGER PRIMARY KEY CHECK(singleton=1),
				document_json BLOB NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS plan_exams (
				id TEXT PRIMARY KEY,
				title TEXT NOT NULL,
				day TEXT NOT NULL,
				course_id TEXT NOT NULL,
				created_at_ns INTEGER NOT NULL
			)`,
			`UPDATE schema_meta SET version=6 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 6: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 7 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS papers (
				id TEXT PRIMARY KEY,
				exam_id TEXT NOT NULL,
				course_id TEXT NOT NULL,
				title TEXT NOT NULL,
				unit_id TEXT NOT NULL,
				requested_minutes INTEGER NOT NULL,
				items_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				started_at_ns INTEGER,
				finished_at_ns INTEGER,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS papers_exam ON papers(exam_id,created_at_ns DESC)`,
			`CREATE INDEX IF NOT EXISTS papers_course ON papers(course_id,created_at_ns DESC)`,
			`CREATE TABLE IF NOT EXISTS paper_answers (
				paper_id TEXT NOT NULL REFERENCES papers(id) ON DELETE CASCADE,
				item_id TEXT NOT NULL,
				answer_json BLOB NOT NULL,
				update_seq INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL,
				PRIMARY KEY(paper_id,item_id)
			)`,
			`UPDATE schema_meta SET version=7 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 7: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 8 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS project_submissions (
				id TEXT PRIMARY KEY,
				course_id TEXT NOT NULL,
				project_id TEXT NOT NULL,
				notes TEXT NOT NULL,
				review_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS project_submissions_project ON project_submissions(course_id,project_id,created_at_ns DESC)`,
			`UPDATE schema_meta SET version=8 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 8: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 9 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS craft_jobs (
				id TEXT PRIMARY KEY,
				course_id TEXT NOT NULL DEFAULT '',
				kind TEXT NOT NULL,
				status TEXT NOT NULL,
				phase TEXT NOT NULL DEFAULT '',
				done INTEGER NOT NULL DEFAULT 0,
				total INTEGER NOT NULL DEFAULT 0,
				label TEXT NOT NULL DEFAULT '',
				partial_text TEXT NOT NULL DEFAULT '',
				preview_json BLOB,
				result_json BLOB,
				error TEXT NOT NULL DEFAULT '',
				elapsed_ms INTEGER NOT NULL DEFAULT 0,
				request_id TEXT NOT NULL DEFAULT '',
				request_json BLOB,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL,
				finished_at_ns INTEGER
			)`,
			`CREATE INDEX IF NOT EXISTS craft_jobs_course ON craft_jobs(course_id,updated_at_ns DESC)`,
			`CREATE INDEX IF NOT EXISTS craft_jobs_activity ON craft_jobs(updated_at_ns DESC)`,
			`UPDATE schema_meta SET version=9 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 9: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 10 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS material_pages (
				material_id TEXT NOT NULL,
				page_no INTEGER NOT NULL,
				text TEXT NOT NULL,
				PRIMARY KEY (material_id, page_no)
			)`,
			`CREATE TABLE IF NOT EXISTS material_uploads (
				id TEXT PRIMARY KEY,
				name TEXT NOT NULL,
				folder_id TEXT NOT NULL DEFAULT '',
				size_bytes INTEGER NOT NULL,
				chunk_count INTEGER NOT NULL,
				chunk_bytes INTEGER NOT NULL,
				received_mask TEXT NOT NULL DEFAULT '',
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`UPDATE schema_meta SET version=10 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 10: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 11 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS material_originals (
				material_id TEXT PRIMARY KEY,
				info_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`ALTER TABLE material_uploads ADD COLUMN mode TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE material_uploads ADD COLUMN material_id TEXT NOT NULL DEFAULT ''`,
			`UPDATE schema_meta SET version=11 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 11: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 12 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		statements := []string{
			`CREATE TABLE IF NOT EXISTS exam_assessments (
				id TEXT PRIMARY KEY,
				course_id TEXT NOT NULL DEFAULT '',
				title TEXT NOT NULL,
				status TEXT NOT NULL DEFAULT '',
				document_json BLOB NOT NULL,
				created_at_ns INTEGER NOT NULL,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS exam_assessments_updated ON exam_assessments(updated_at_ns DESC)`,
			`CREATE TABLE IF NOT EXISTS exam_attempts (
				id TEXT PRIMARY KEY,
				exam_id TEXT NOT NULL,
				status TEXT NOT NULL DEFAULT '',
				document_json BLOB NOT NULL,
				started_at_ns INTEGER,
				submitted_at_ns INTEGER,
				graded_at_ns INTEGER,
				updated_at_ns INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS exam_attempts_exam ON exam_attempts(exam_id, updated_at_ns DESC)`,
			`UPDATE schema_meta SET version=12 WHERE singleton=1`,
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("migrate teacher database to version 12: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// DataDir is the directory that holds the database. The plugin keeps other
// durable files beside it (for example upload staging areas).
func (s *Store) DataDir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_meta WHERE singleton=1`).Scan(&version)
	return version, err
}

func (s *Store) CreateLesson(ctx context.Context, value lesson.Lesson, idempotencyKey, requestHash string) (lesson.Lesson, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return lesson.Lesson{}, err
	}
	defer tx.Rollback()
	encoded, err := encodeLesson(value)
	if err != nil {
		return lesson.Lesson{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO lessons(
		id,idempotency_key,request_hash,title,course_id,unit_id,lecture_id,outline_lesson_id,
		course_title,unit_title,summary,language,level,kind,depth,
		estimated_minutes,tags_json,objectives_json,concepts_json,sources_json,source_format,created_at_ns,updated_at_ns
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, idempotencyKey, requestHash, value.Title, value.CourseID, value.UnitID, value.LectureID,
		value.OutlineLessonID, value.CourseTitle, value.UnitTitle, value.Summary, value.Language, value.Level,
		value.Kind, value.Depth, value.EstimatedMinutes, encoded.tags, encoded.objectives, encoded.concepts,
		encoded.sources, value.SourceFormat, value.CreatedAt.UnixNano(), value.UpdatedAt.UnixNano())
	if err != nil {
		_ = tx.Rollback()
		existingID, existingHash, lookupErr := s.lessonIdentityByKey(ctx, idempotencyKey)
		if lookupErr == nil {
			if existingHash != requestHash {
				return lesson.Lesson{}, ErrIdempotencyConflict
			}
			return s.GetLesson(ctx, existingID)
		}
		return lesson.Lesson{}, err
	}
	for index, step := range value.Steps {
		if err := insertStep(ctx, tx, value.ID, index, step); err != nil {
			return lesson.Lesson{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return lesson.Lesson{}, err
	}
	return s.GetLesson(ctx, value.ID)
}

type encodedLesson struct {
	tags       []byte
	objectives []byte
	concepts   []byte
	sources    []byte
}

func encodeLesson(value lesson.Lesson) (encodedLesson, error) {
	tags, err := json.Marshal(value.Tags)
	if err != nil {
		return encodedLesson{}, err
	}
	objectives, err := json.Marshal(value.Objectives)
	if err != nil {
		return encodedLesson{}, err
	}
	concepts, err := json.Marshal(value.Concepts)
	if err != nil {
		return encodedLesson{}, err
	}
	sources, err := json.Marshal(value.Sources)
	if err != nil {
		return encodedLesson{}, err
	}
	return encodedLesson{tags: tags, objectives: objectives, concepts: concepts, sources: sources}, nil
}

func insertStep(ctx context.Context, tx *sql.Tx, lessonID string, index int, step lesson.Step) error {
	conceptIDs, err := json.Marshal(step.ConceptIDs)
	if err != nil {
		return err
	}
	ops, err := json.Marshal(step.Ops)
	if err != nil {
		return err
	}
	var aside, check any
	if step.Aside != nil {
		encoded, encodeErr := json.Marshal(step.Aside)
		if encodeErr != nil {
			return encodeErr
		}
		aside = encoded
	}
	if step.Check != nil {
		encoded, encodeErr := json.Marshal(step.Check)
		if encodeErr != nil {
			return encodeErr
		}
		check = encoded
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO lesson_steps(
		lesson_id,step_index,step_id,title,say,source,goal,concept_ids_json,ops_json,aside_json,check_json
	) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		lessonID, index, step.ID, step.Title, step.Say, step.Source, step.Goal,
		conceptIDs, ops, aside, check)
	return err
}

func (s *Store) lessonIdentityByKey(ctx context.Context, key string) (string, string, error) {
	var id, hash string
	err := s.db.QueryRowContext(ctx, `SELECT id,request_hash FROM lessons WHERE idempotency_key=?`, key).Scan(&id, &hash)
	return id, hash, err
}

func (s *Store) GetLesson(ctx context.Context, id string) (lesson.Lesson, error) {
	return loadLesson(ctx, s.db, id)
}

func loadLesson(ctx context.Context, q queryer, id string) (lesson.Lesson, error) {
	var value lesson.Lesson
	var tags, objectives, concepts, sources []byte
	var created, updated int64
	err := q.QueryRowContext(ctx, `SELECT id,title,course_id,unit_id,lecture_id,outline_lesson_id,
		course_title,unit_title,summary,language,level,kind,depth,
		estimated_minutes,tags_json,objectives_json,concepts_json,sources_json,source_format,created_at_ns,updated_at_ns
		FROM lessons WHERE id=?`, id).Scan(
		&value.ID, &value.Title, &value.CourseID, &value.UnitID, &value.LectureID, &value.OutlineLessonID,
		&value.CourseTitle, &value.UnitTitle, &value.Summary, &value.Language, &value.Level,
		&value.Kind, &value.Depth, &value.EstimatedMinutes,
		&tags, &objectives, &concepts, &sources, &value.SourceFormat, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return lesson.Lesson{}, ErrNotFound
	}
	if err != nil {
		return lesson.Lesson{}, err
	}
	if err := decodeJSON(tags, &value.Tags); err != nil {
		return lesson.Lesson{}, err
	}
	if err := decodeJSON(objectives, &value.Objectives); err != nil {
		return lesson.Lesson{}, err
	}
	if err := decodeJSON(concepts, &value.Concepts); err != nil {
		return lesson.Lesson{}, err
	}
	if err := decodeJSON(sources, &value.Sources); err != nil {
		return lesson.Lesson{}, err
	}
	value.CreatedAt = unixTime(created)
	value.UpdatedAt = unixTime(updated)
	rows, err := q.QueryContext(ctx, `SELECT step_id,title,say,source,goal,concept_ids_json,ops_json,aside_json,check_json
		FROM lesson_steps WHERE lesson_id=? ORDER BY step_index`, id)
	if err != nil {
		return lesson.Lesson{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var step lesson.Step
		var conceptIDs, ops, aside, check []byte
		if err := rows.Scan(&step.ID, &step.Title, &step.Say, &step.Source, &step.Goal, &conceptIDs, &ops, &aside, &check); err != nil {
			return lesson.Lesson{}, err
		}
		if err := decodeJSON(conceptIDs, &step.ConceptIDs); err != nil {
			return lesson.Lesson{}, err
		}
		if err := decodeJSON(ops, &step.Ops); err != nil {
			return lesson.Lesson{}, err
		}
		if len(aside) > 0 {
			step.Aside = &lesson.Aside{}
			if err := decodeJSON(aside, step.Aside); err != nil {
				return lesson.Lesson{}, err
			}
		}
		if len(check) > 0 {
			step.Check = &lesson.Check{}
			if err := decodeJSON(check, step.Check); err != nil {
				return lesson.Lesson{}, err
			}
		}
		value.Steps = append(value.Steps, step)
	}
	if err := rows.Err(); err != nil {
		return lesson.Lesson{}, err
	}
	return value, nil
}

func (s *Store) ListLessons(ctx context.Context, search string) ([]LessonSummary, error) {
	query := `SELECT l.id,l.title,l.course_id,l.unit_id,l.lecture_id,l.outline_lesson_id,
		l.course_title,l.unit_title,l.summary,l.language,l.level,l.kind,
		l.estimated_minutes,l.tags_json,l.source_format,l.created_at_ns,l.updated_at_ns,
		(SELECT COUNT(*) FROM lesson_steps st WHERE st.lesson_id=l.id),
		(SELECT COUNT(*) FROM lesson_steps st WHERE st.lesson_id=l.id AND st.check_json IS NOT NULL),
		(SELECT COUNT(*) FROM sessions se WHERE se.lesson_id=l.id AND se.state='completed'),
		COALESCE((SELECT se.id FROM sessions se WHERE se.lesson_id=l.id AND se.state='active' ORDER BY se.updated_at_ns DESC LIMIT 1),''),
		COALESCE((SELECT MAX(se.updated_at_ns) FROM sessions se WHERE se.lesson_id=l.id),0)
		FROM lessons l`
	var args []any
	search = strings.TrimSpace(search)
	if search != "" {
		query += ` WHERE l.title LIKE ? OR l.course_title LIKE ? OR l.unit_title LIKE ? OR l.tags_json LIKE ?`
		pattern := "%" + search + "%"
		args = append(args, pattern, pattern, pattern, pattern)
	}
	query += ` ORDER BY l.updated_at_ns DESC,l.id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]LessonSummary, 0)
	for rows.Next() {
		var item LessonSummary
		var tags []byte
		var created, updated, lastStudied int64
		if err := rows.Scan(&item.ID, &item.Title, &item.CourseID, &item.UnitID, &item.LectureID,
			&item.OutlineLessonID, &item.CourseTitle, &item.UnitTitle, &item.Summary,
			&item.Language, &item.Level, &item.Kind, &item.EstimatedMinutes, &tags, &item.SourceFormat,
			&created, &updated, &item.TotalSteps, &item.TotalChecks, &item.CompletedSessions,
			&item.ActiveSessionID, &lastStudied); err != nil {
			return nil, err
		}
		if err := decodeJSON(tags, &item.Tags); err != nil {
			return nil, err
		}
		item.CreatedAt = unixTime(created)
		item.UpdatedAt = unixTime(updated)
		item.LastStudiedAt = unixTime(lastStudied)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) LookupAppend(ctx context.Context, idempotencyKey string) (lessonID, requestHash string, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT lesson_id,request_hash FROM lesson_appends WHERE idempotency_key=?`, idempotencyKey).Scan(&lessonID, &requestHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return lessonID, requestHash, true, nil
}

func (s *Store) AppendSteps(ctx context.Context, lessonID, idempotencyKey, requestHash string, steps []lesson.Step, now time.Time) (lesson.Lesson, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return lesson.Lesson{}, err
	}
	defer tx.Rollback()
	var existingLesson, existingHash string
	err = tx.QueryRowContext(ctx, `SELECT lesson_id,request_hash FROM lesson_appends WHERE idempotency_key=?`, idempotencyKey).Scan(&existingLesson, &existingHash)
	if err == nil {
		if existingLesson != lessonID || existingHash != requestHash {
			return lesson.Lesson{}, ErrIdempotencyConflict
		}
		value, loadErr := loadLesson(ctx, tx, lessonID)
		if loadErr != nil {
			return lesson.Lesson{}, loadErr
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return lesson.Lesson{}, commitErr
		}
		return value, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return lesson.Lesson{}, err
	}
	var count int
	var maxIndex int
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
	if _, err := tx.ExecContext(ctx, `INSERT INTO lesson_appends(idempotency_key,lesson_id,request_hash,created_at_ns) VALUES(?,?,?,?)`, idempotencyKey, lessonID, requestHash, now.UnixNano()); err != nil {
		return lesson.Lesson{}, err
	}
	if err := tx.Commit(); err != nil {
		return lesson.Lesson{}, err
	}
	return s.GetLesson(ctx, lessonID)
}

// CompleteRequestForCourse marks pending UI requests completed once their exact
// course has been saved. Inputs are scoped by course ID and request kind.
func (s *Store) CompleteRequestsForCourse(ctx context.Context, courseID string, kinds ...string) error {
	now := time.Now().UTC()
	for _, kind := range kinds {
		_, err := s.db.ExecContext(ctx, `UPDATE agent_requests SET status='completed',updated_at_ns=? WHERE course_id=? AND kind=? AND status IN ('pending','in_progress')`, now.UnixNano(), courseID, kind)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var stats Stats
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM lessons),
		(SELECT COUNT(*) FROM sessions),
		(SELECT COUNT(*) FROM sessions WHERE state='active'),
		(SELECT COUNT(*) FROM session_answers),
		(SELECT COUNT(*) FROM session_answers WHERE needs_review=1) + (SELECT COUNT(*) FROM practice_attempts WHERE needs_review=1),
		(SELECT COUNT(*) FROM mistakes WHERE resolved_at_ns IS NULL),
		(SELECT COUNT(*) FROM concept_mastery),
		(SELECT COUNT(*) FROM concept_mastery WHERE p_known>=0.9)`).Scan(
		&stats.Lessons, &stats.Sessions, &stats.ActiveSessions, &stats.Answers,
		&stats.PendingReviews, &stats.OpenMistakes, &stats.ConceptsTaught, &stats.ConceptsMastered)
	return stats, err
}

func decodeJSON(data []byte, target any) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode persisted JSON: %w", err)
	}
	return nil
}

func unixTime(value int64) time.Time {
	if value == 0 {
		return time.Time{}
	}
	return time.Unix(0, value).UTC()
}
