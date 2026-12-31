package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/lesson"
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

func (s *Store) ensureBlueprintTables(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS blueprint_proposals (
			course_id TEXT PRIMARY KEY REFERENCES courses(id) ON DELETE CASCADE,
			document_json BLOB NOT NULL,
			updated_at_ns INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS blueprint_history (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			course_id TEXT NOT NULL REFERENCES courses(id) ON DELETE CASCADE,
			document_json BLOB NOT NULL,
			replaced_at_ns INTEGER NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

type blueprintProposal struct {
	ID          string        `json:"id"`
	CourseID    string        `json:"courseId"`
	Instruction string        `json:"instruction"`
	Course      course.Course `json:"course"`
	CreatedAt   time.Time     `json:"createdAt"`
}

// SaveBlueprintProposal stores a revision preview without touching the live
// course. It is kept in the existing KV table so older databases upgrade
// without a destructive schema migration.
func (s *Store) SaveBlueprintProposal(ctx context.Context, courseID, instruction string, value course.Course, now time.Time) error {
	if err := s.ensureBlueprintTables(ctx); err != nil {
		return err
	}
	id, err := newRecordID("bp")
	if err != nil {
		return err
	}
	payload, err := json.Marshal(blueprintProposal{ID: id, CourseID: courseID, Instruction: instruction, Course: value, CreatedAt: now})
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO blueprint_proposals(course_id,document_json,updated_at_ns) VALUES(?,?,?)
		ON CONFLICT(course_id) DO UPDATE SET document_json=excluded.document_json,updated_at_ns=excluded.updated_at_ns`,
		courseID, payload, now.UnixNano())
	return err
}

func (s *Store) GetBlueprintProposal(ctx context.Context, courseID string) (course.Course, bool, error) {
	if err := s.ensureBlueprintTables(ctx); err != nil {
		return course.Course{}, false, err
	}
	var payload []byte
	err := s.db.QueryRowContext(ctx, `SELECT document_json FROM blueprint_proposals WHERE course_id=?`, courseID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return course.Course{}, false, nil
	}
	if err != nil {
		return course.Course{}, false, err
	}
	var value blueprintProposal
	if err := json.Unmarshal(payload, &value); err != nil {
		return course.Course{}, false, err
	}
	return value.Course, true, nil
}

func (s *Store) DeleteBlueprintProposal(ctx context.Context, courseID string) error {
	if err := s.ensureBlueprintTables(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM blueprint_proposals WHERE course_id=?`, courseID)
	return err
}

// ApplyBlueprintProposal keeps all learning tables intact. Existing generated
// lessons stay addressable from history, while the revised outline starts
// without stale attachments. The old course document is first saved as an
// undo snapshot.
func (s *Store) ApplyBlueprintProposal(ctx context.Context, revision course.Course, now time.Time) (course.Course, error) {
	if err := s.ensureBlueprintTables(ctx); err != nil {
		return course.Course{}, err
	}
	existing, err := s.GetCourse(ctx, revision.ID)
	if err != nil {
		return course.Course{}, err
	}
	proposal, found, err := s.GetBlueprintProposal(ctx, existing.ID)
	if err != nil {
		return course.Course{}, err
	}
	if !found {
		return course.Course{}, ErrNotFound
	}
	// Defensive consistency pass: a historical lesson is only attached while
	// the outline entry points back to that exact lesson.
	for ui := range revision.Units {
		for li := range revision.Units[ui].Lectures {
			for oi := range revision.Units[ui].Lectures[li].Lessons {
				revision.Units[ui].Lectures[li].Lessons[oi].LessonID = ""
			}
		}
	}
	_ = proposal
	previous, err := json.Marshal(existing)
	if err != nil {
		return course.Course{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return course.Course{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO blueprint_history(course_id,document_json,replaced_at_ns) VALUES(?,?,?)`,
		existing.ID, previous, now.UnixNano()); err != nil {
		return course.Course{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM blueprint_proposals WHERE course_id=?`, existing.ID); err != nil {
		return course.Course{}, err
	}
	encoded, err := json.Marshal(revision)
	if err != nil {
		return course.Course{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE courses SET title=?,goal=?,status=?,language=?,document_json=?,updated_at_ns=? WHERE id=?`,
		revision.Title, revision.Goal, revision.Status, revision.Language, encoded, now.UnixNano(), revision.ID); err != nil {
		return course.Course{}, err
	}
	if err := tx.Commit(); err != nil {
		return course.Course{}, err
	}
	return s.GetCourse(ctx, revision.ID)
}

// UpdateLessonOnOutline replaces the steps of the lesson currently attached to
// one outline entry, keeping the lesson ID and its learning history.
func (s *Store) UpdateLessonOnOutline(ctx context.Context, courseID, outlineLessonID string, value lesson.Lesson, now time.Time) (lesson.Lesson, error) {
	courseValue, err := s.GetCourse(ctx, courseID)
	if err != nil {
		return lesson.Lesson{}, err
	}
	var current lesson.Lesson
	found := false
	for _, unit := range courseValue.Units {
		for _, lecture := range unit.Lectures {
			for _, item := range lecture.Lessons {
				if item.ID == outlineLessonID && item.LessonID != "" {
					current, err = s.GetLesson(ctx, item.LessonID)
					if err != nil {
						return lesson.Lesson{}, err
					}
					found = current.OutlineLessonID == item.ID
				}
			}
		}
	}
	if !found {
		return lesson.Lesson{}, ErrNotFound
	}
	value.ID = current.ID
	value.CreatedAt = current.CreatedAt
	value.UpdatedAt = now
	if err := value.Normalize(); err != nil {
		return lesson.Lesson{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return lesson.Lesson{}, err
	}
	defer tx.Rollback()
	tags, _ := json.Marshal(value.Tags)
	objectives, _ := json.Marshal(value.Objectives)
	concepts, _ := json.Marshal(value.Concepts)
	sources, _ := json.Marshal(value.Sources)
	if _, err = tx.ExecContext(ctx, `UPDATE lessons SET title=?,summary=?,estimated_minutes=?,depth=?,tags_json=?,objectives_json=?,concepts_json=?,sources_json=?,updated_at_ns=? WHERE id=?`,
		value.Title, value.Summary, value.EstimatedMinutes, value.Depth, tags, objectives, concepts, sources, now.UnixNano(), value.ID); err != nil {
		return lesson.Lesson{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM lesson_steps WHERE lesson_id=?`, value.ID); err != nil {
		return lesson.Lesson{}, err
	}
	for index, step := range value.Steps {
		conceptIDs, _ := json.Marshal(step.ConceptIDs)
		ops, _ := json.Marshal(step.Ops)
		var aside, check []byte
		if step.Aside != nil {
			aside, _ = json.Marshal(step.Aside)
		}
		if step.Check != nil {
			check, _ = json.Marshal(step.Check)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO lesson_steps(lesson_id,step_index,step_id,title,say,source,goal,concept_ids_json,ops_json,aside_json,check_json)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`, value.ID, index, step.ID, step.Title, step.Say, step.Source, step.Goal, conceptIDs, ops, aside, check); err != nil {
			return lesson.Lesson{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return lesson.Lesson{}, err
	}
	return s.GetLesson(ctx, value.ID)
}

// MaterialsBackup is the legacy course-stored materials plus library materials.
// v5 stores the library in its own table; keeping this helper central lets
// library and migration share the same JSON shape.
type MaterialRecord struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Summary   string    `json:"summary"`
	Source    string    `json:"source"`
	CourseID  string    `json:"courseId,omitempty"`
	Pages     int       `json:"pages,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (s *Store) CreateMaterial(ctx context.Context, value MaterialRecord, now time.Time) (MaterialRecord, error) {
	if strings.TrimSpace(value.ID) == "" {
		id, err := newRecordID("mat")
		if err != nil {
			return MaterialRecord{}, err
		}
		value.ID = id
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO materials(id,kind,title,content,summary,source,course_id,pages,created_at_ns,updated_at_ns)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, value.ID, value.Kind, value.Title, value.Content, value.Summary, value.Source, value.CourseID, value.Pages, now.UnixNano(), now.UnixNano())
	if err != nil {
		return MaterialRecord{}, err
	}
	return s.GetMaterial(ctx, value.ID)
}

func (s *Store) GetMaterial(ctx context.Context, id string) (MaterialRecord, error) {
	var value MaterialRecord
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT id,kind,title,content,summary,source,course_id,pages,created_at_ns,updated_at_ns FROM materials WHERE id=?`, id).Scan(
		&value.ID, &value.Kind, &value.Title, &value.Content, &value.Summary, &value.Source, &value.CourseID, &value.Pages, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return MaterialRecord{}, ErrNotFound
	}
	if err != nil {
		return MaterialRecord{}, err
	}
	value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
	return value, nil
}

func (s *Store) ListMaterials(ctx context.Context) ([]MaterialRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,title,content,summary,source,course_id,pages,created_at_ns,updated_at_ns FROM materials ORDER BY updated_at_ns DESC,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]MaterialRecord, 0)
	for rows.Next() {
		var value MaterialRecord
		var created, updated int64
		if err := rows.Scan(&value.ID, &value.Kind, &value.Title, &value.Content, &value.Summary, &value.Source, &value.CourseID, &value.Pages, &created, &updated); err != nil {
			return nil, err
		}
		value.CreatedAt, value.UpdatedAt = unixTime(created), unixTime(updated)
		result = append(result, value)
	}
	return result, rows.Err()
}

func (s *Store) DeleteMaterial(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM material_pages WHERE material_id=?`, id); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM material_originals WHERE material_id=?`, id); err != nil {
		return err
	}
	_ = os.Remove(s.MaterialOriginalPath(id))
	result, err := s.db.ExecContext(ctx, `DELETE FROM materials WHERE id=?`, id)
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

// SaveMaterialOriginal stores the original PDF bytes of a material, so the
// page reader (pdf.js in the app view) can render formulas, figures and
// layout exactly as the file prints them. Only the hash is kept in the row;
// the bytes go to <dataDir>/originals/<id>.pdf.
func (s *Store) SaveMaterialOriginal(ctx context.Context, materialID string, data []byte, now time.Time) (int, error) {
	if strings.TrimSpace(materialID) == "" {
		return 0, ErrNotFound
	}
	dir := filepath.Join(s.dir, "originals")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	target := filepath.Join(dir, materialID+".pdf")
	temp := target + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return 0, err
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return 0, err
	}
	digest := sha256.Sum256(data)
	info := MaterialOriginal{ID: materialID, Bytes: len(data), SHA256: hex.EncodeToString(digest[:]), UpdatedAt: now}
	encoded, err := json.Marshal(info)
	if err != nil {
		return 0, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO material_originals(material_id,info_json,created_at_ns,updated_at_ns) VALUES(?,?,?,?)
		ON CONFLICT(material_id) DO UPDATE SET info_json=excluded.info_json,updated_at_ns=excluded.updated_at_ns`,
		materialID, encoded, now.UnixNano(), now.UnixNano()); err != nil {
		return 0, err
	}
	return len(data), nil
}

// MaterialOriginal is the metadata of a kept PDF original.
type MaterialOriginal struct {
	ID        string    `json:"id"`
	Bytes     int       `json:"bytes"`
	SHA256    string    `json:"sha256"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// MaterialOriginalFor returns the metadata of a material's kept original.
func (s *Store) MaterialOriginalFor(ctx context.Context, materialID string) (MaterialOriginal, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT info_json FROM material_originals WHERE material_id=?`, materialID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return MaterialOriginal{}, ErrNotFound
	}
	if err != nil {
		return MaterialOriginal{}, err
	}
	var info MaterialOriginal
	if err := json.Unmarshal(raw, &info); err != nil {
		return MaterialOriginal{}, err
	}
	return info, nil
}

// MaterialOriginalPath is where the kept PDF bytes of a material live on disk.
func (s *Store) MaterialOriginalPath(materialID string) string {
	return filepath.Join(s.dir, "originals", materialID+".pdf")
}

// DeleteMaterialOriginal removes the kept PDF bytes and its row.
func (s *Store) DeleteMaterialOriginal(ctx context.Context, materialID string) error {
	if err := os.Remove(s.MaterialOriginalPath(materialID)); err != nil && !os.IsNotExist(err) {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM material_originals WHERE material_id=?`, materialID)
	return err
}

// MaterialPage is one page of text read from a paged document (a PDF): the
// library keeps it so the reader can open a page and lessons can cite one.
type MaterialPage struct {
	Page int    `json:"page"`
	Text string `json:"text"`
}

// ReplaceMaterialPages stores the full page texts of a material. The rendered
// text of all pages is also written to materials.content so search, digests
// and lesson prompts that read the content keep working unchanged.
func (s *Store) ReplaceMaterialPages(ctx context.Context, materialID string, pages []MaterialPage, content string, now time.Time) error {
	if strings.TrimSpace(materialID) == "" {
		return ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM material_pages WHERE material_id=?`, materialID); err != nil {
		return err
	}
	for _, page := range pages {
		if _, err := tx.ExecContext(ctx, `INSERT INTO material_pages(material_id,page_no,text) VALUES(?,?,?)`, materialID, page.Page, page.Text); err != nil {
			return err
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE materials SET content=?,pages=?,updated_at_ns=? WHERE id=?`, content, len(pages), now.UnixNano(), materialID)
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
	return tx.Commit()
}

// ListMaterialPages returns the stored page texts in page order.
func (s *Store) ListMaterialPages(ctx context.Context, materialID string) ([]MaterialPage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT page_no,text FROM material_pages WHERE material_id=? ORDER BY page_no`, materialID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]MaterialPage, 0)
	for rows.Next() {
		var page MaterialPage
		if err := rows.Scan(&page.Page, &page.Text); err != nil {
			return nil, err
		}
		result = append(result, page)
	}
	return result, rows.Err()
}
