package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/flashcard"
	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/practice"
	storage "ai_teacher_board/internal/storage/sqlite"
)

type coursePackLesson struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Summary    string              `json:"summary"`
	Objectives []string            `json:"objectives"`
	Concepts   []coursePackConcept `json:"concepts"`
	EstMinutes int                 `json:"estMinutes"`
	Kind       string              `json:"kind"`
	Depth      string              `json:"depth"`
}

type coursePackConcept struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"`
}

type coursePackLecture struct {
	ID      string             `json:"id"`
	Title   string             `json:"title"`
	Summary string             `json:"summary"`
	Lessons []coursePackLesson `json:"lessons"`
}

type coursePackUnit struct {
	ID         string              `json:"id"`
	Title      string              `json:"title"`
	Summary    string              `json:"summary"`
	Objectives []string            `json:"objectives"`
	Lectures   []coursePackLecture `json:"lectures"`
}

type coursePackProject struct {
	ID           string                   `json:"id"`
	Title        string                   `json:"title"`
	Kind         string                   `json:"kind"`
	Brief        string                   `json:"brief"`
	Skills       []string                 `json:"skills"`
	Milestones   []course.Milestone       `json:"milestones"`
	Rubric       []course.RubricCriterion `json:"rubric"`
	StarterFiles []coursePackStarterFile  `json:"starterFiles"`
	UnitID       string                   `json:"unitId"`
}

type coursePackStarterFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type coursePackCourse struct {
	Title    string              `json:"title"`
	Subtitle string              `json:"subtitle"`
	Emoji    string              `json:"emoji"`
	Summary  string              `json:"summary"`
	Goal     string              `json:"goal"`
	Level    string              `json:"level"`
	Language string              `json:"language"`
	EmojiAlt string              `json:"emojiAlt"`
	Units    []coursePackUnit    `json:"units"`
	Projects []coursePackProject `json:"projects"`
	Scope    string              `json:"scope"`
}

type coursePackBoard struct {
	Title    string        `json:"title"`
	LessonID string        `json:"lessonId"`
	Steps    []lesson.Step `json:"steps"`
}

type coursePackPractice struct {
	LessonID string          `json:"lessonId"`
	Items    []practice.Item `json:"items"`
}

type coursePackCard struct {
	ID       string `json:"id"`
	Front    string `json:"front"`
	Back     string `json:"back"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Tag      string `json:"tag"`
}

type coursePackSheet struct {
	Title    string `json:"title"`
	Sections []struct {
		Title   string            `json:"title"`
		Heading string            `json:"heading"`
		Items   []json.RawMessage `json:"items"`
	} `json:"sections"`
}

// importCoursePack mirrors DSH's src/core/coursepack.js: it never trusts the
// file, assigns fresh ids, remaps every lesson/unit/concept reference and
// imports boards, practice, sheets and flashcard decks alongside the blueprint.
func (s *Service) importCoursePack(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		JSON string `json:"json"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(request.JSON)) == 0 {
		return nil, errors.New("course pack JSON is required")
	}
	if len(request.JSON) > 8*1024*1024 {
		return nil, errors.New("course pack is too large")
	}
	var pack struct {
		Format    string                        `json:"format"`
		Version   int                           `json:"version"`
		Course    coursePackCourse              `json:"course"`
		Boards    map[string]coursePackBoard    `json:"boards"`
		Practice  map[string]coursePackPractice `json:"practice"`
		Sheets    map[string]coursePackSheet    `json:"sheets"`
		Cards     []coursePackCard              `json:"cards"`
		UnitCards map[string][]coursePackCard   `json:"unitCards"`
	}
	if err := json.Unmarshal([]byte(request.JSON), &pack); err != nil {
		return nil, fmt.Errorf("invalid course pack: %w", err)
	}
	if pack.Format != "aha-tutor.coursepack" {
		return nil, errors.New("not a DSH aha-tutor course pack")
	}
	if pack.Version < 1 || pack.Version > 1 {
		return nil, errors.New("unsupported course pack version")
	}
	if len(pack.Course.Units) == 0 {
		return nil, errors.New("course pack has no units")
	}
	if len(pack.Course.Units) > 24 {
		pack.Course.Units = pack.Course.Units[:24]
	}
	oldLessonToOutline := map[string]string{}
	oldLessonToUnit := map[string]string{}
	oldUnitToNew := map[string]string{}
	oldConceptToNew := map[string]string{}
	units := make([]course.Unit, 0, len(pack.Course.Units))
	for unitIndex, srcUnit := range pack.Course.Units {
		newUnitID := fmt.Sprintf("unt-%d", unitIndex+1)
		if srcUnit.ID != "" {
			oldUnitToNew[srcUnit.ID] = newUnitID
		}
		lectures := make([]course.Lecture, 0, len(srcUnit.Lectures))
		for lectureIndex, srcLecture := range srcUnit.Lectures {
			lessons := make([]course.OutlineLesson, 0, len(srcLecture.Lessons))
			for lessonIndex, srcLesson := range srcLecture.Lessons {
				outlineID := fmt.Sprintf("ol-%d-%d-%d", unitIndex+1, lectureIndex+1, lessonIndex+1)
				if srcLesson.ID != "" {
					oldLessonToOutline[srcLesson.ID] = outlineID
					oldLessonToUnit[srcLesson.ID] = newUnitID
				}
				concepts := make([]course.Concept, 0, len(srcLesson.Concepts))
				for conceptIndex, c := range srcLesson.Concepts {
					label := firstNonEmpty(strings.TrimSpace(c.Name), strings.TrimSpace(c.Label), strings.TrimSpace(c.ID))
					conceptID := fmt.Sprintf("cpt-%d-%d-%d-%d", unitIndex+1, lectureIndex+1, lessonIndex+1, conceptIndex+1)
					if c.ID != "" {
						oldConceptToNew[c.ID] = conceptID
					}
					if label != "" {
						concepts = append(concepts, course.Concept{ID: conceptID, Label: label})
					}
				}
				lessons = append(lessons, course.OutlineLesson{
					ID: outlineID, Title: srcLesson.Title, Summary: srcLesson.Summary, Objectives: srcLesson.Objectives,
					Concepts: concepts, EstimatedMinutes: srcLesson.EstMinutes, Kind: srcLesson.Kind, Depth: srcLesson.Depth,
				})
			}
			if len(lessons) == 0 {
				continue
			}
			lectures = append(lectures, course.Lecture{ID: fmt.Sprintf("lec-%d-%d", unitIndex+1, lectureIndex+1), Title: srcLecture.Title, Summary: srcLecture.Summary, Lessons: lessons})
		}
		if len(lectures) == 0 {
			lectures = []course.Lecture{{ID: fmt.Sprintf("lec-%d-1", unitIndex+1), Title: srcUnit.Title, Lessons: []course.OutlineLesson{{ID: fmt.Sprintf("ol-%d-1-1", unitIndex+1), Title: srcUnit.Title, Kind: "lesson"}}}}
		}
		units = append(units, course.Unit{ID: newUnitID, Title: srcUnit.Title, Summary: srcUnit.Summary, Objectives: srcUnit.Objectives, Lectures: lectures})
	}
	projects := make([]course.Project, 0, len(pack.Course.Projects))
	for projectIndex, src := range pack.Course.Projects {
		project := course.Project{
			ID: fmt.Sprintf("prj-%d", projectIndex+1), Title: src.Title, Kind: src.Kind, Brief: src.Brief,
			Skills: src.Skills, Milestones: src.Milestones, Rubric: src.Rubric,
			StarterFileContents: map[string]string{},
		}
		if mapped := oldUnitToNew[src.UnitID]; mapped != "" {
			project.UnitID = mapped
		}
		for _, file := range src.StarterFiles {
			path := strings.TrimSpace(file.Path)
			if path == "" {
				continue
			}
			project.StarterFiles = append(project.StarterFiles, path)
			project.StarterFileContents[path] = file.Content
		}
		projects = append(projects, project)
	}
	now := s.now()
	value := course.Course{
		Title: pack.Course.Title, Subtitle: pack.Course.Subtitle, Emoji: pack.Course.Emoji, Summary: pack.Course.Summary,
		Goal: pack.Course.Goal, Level: pack.Course.Level, Language: pack.Course.Language, Status: "ready", Scope: pack.Course.Scope,
		Settings: course.Settings{Timeline: "balanced", Size: "standard", WeeklyMinutes: 300, StudyDays: []int{1, 2, 3, 4, 5, 6, 0}},
		Units:    units, Projects: projects, CreatedAt: now, UpdatedAt: now,
	}
	if strings.TrimSpace(value.Goal) == "" {
		value.Goal = value.Summary
	}
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	id, err := s.newID("crs")
	if err != nil {
		return nil, err
	}
	value.ID = id
	created, err := s.store.CreateCourse(ctx, value, s.idempotencyKey("import", ""), hashRequest(request.JSON))
	if err != nil {
		return nil, err
	}
	remapConcepts := func(ids []string) []string {
		out := make([]string, 0, len(ids))
		for _, old := range ids {
			if mapped := oldConceptToNew[old]; mapped != "" {
				out = append(out, mapped)
			}
		}
		return out
	}
	importedBoards := 0
	importedPractice := 0
	importedCards := 0
	importedSheets := 0
	for oldLessonID, board := range pack.Boards {
		outlineID := oldLessonToOutline[oldLessonID]
		if outlineID == "" {
			continue
		}
		unitID := oldLessonToUnit[oldLessonID]
		lectureID := unitID // resolved from the stored course below
		outlineTitle := strings.TrimSpace(board.Title)
		unitTitle := ""
		for _, unit := range created.Units {
			if unit.ID != unitID {
				continue
			}
			unitTitle = unit.Title
			for _, lecture := range unit.Lectures {
				for _, entry := range lecture.Lessons {
					if entry.ID == outlineID {
						lectureID = lecture.ID
						if outlineTitle == "" {
							outlineTitle = entry.Title
						}
					}
				}
			}
		}
		if outlineTitle == "" {
			outlineTitle = "导入板书"
		}
		steps := make([]lesson.Step, 0, len(board.Steps))
		for stepIndex, step := range board.Steps {
			step.ID = firstNonEmpty(strings.TrimSpace(step.ID), fmt.Sprintf("step-%d", stepIndex+1))
			step.Ops = normalizeBoardOps(step.Ops)
			if step.Check != nil {
				step.Check.ConceptIDs = remapConcepts(step.Check.ConceptIDs)
			}
			steps = append(steps, step)
		}
		lessonValue := lesson.Lesson{
			Title: outlineTitle, CourseID: created.ID, UnitID: unitID, LectureID: lectureID, OutlineLessonID: outlineID,
			CourseTitle: created.Title, UnitTitle: unitTitle, Language: created.Language, Level: created.Level,
			SourceFormat: "dsh-aha-tutor.coursepack/v1", Steps: steps,
		}
		if err := lessonValue.Normalize(); err != nil {
			continue
		}
		lessonValue.SourceFormat = "dsh-aha-tutor.coursepack/v1"
		persisted, err := s.persistLesson(ctx, lessonValue, s.idempotencyKey("import-lesson", ""))
		if err != nil {
			continue
		}
		if _, err := s.store.AttachCourseLesson(ctx, created.ID, outlineID, persisted.ID, now); err != nil {
			continue
		}
		importedBoards++
	}
	// Reload the course with the newly attached lesson ids so practice sets can
	// point at the real lesson ids and every view stays consistent.
	reloaded, err := s.store.GetCourse(ctx, created.ID)
	if err != nil {
		return nil, err
	}
	created = reloaded
	for oldLessonID, set := range pack.Practice {
		outlineID := oldLessonToOutline[oldLessonID]
		if outlineID == "" || len(set.Items) == 0 {
			continue
		}
		lessonID := ""
		for _, unit := range reloaded.Units {
			for _, lecture := range unit.Lectures {
				for _, entry := range lecture.Lessons {
					if entry.ID == outlineID {
						lessonID = entry.LessonID
					}
				}
			}
		}
		items := make([]practice.Item, 0, len(set.Items))
		for index, item := range set.Items {
			item.ID = fmt.Sprintf("item-%d", index+1)
			item.ConceptIDs = remapConcepts(item.ConceptIDs)
			items = append(items, item)
		}
		ps := practice.Set{CourseID: created.ID, LessonID: lessonID, Title: "导入练习 · " + firstNonEmpty(oldLessonID, outlineID), Items: items}
		if err := ps.Normalize(); err != nil {
			continue
		}
		ps.ID = ""
		ps.CreatedAt, ps.UpdatedAt = now, now
		psid, err := s.newID("prs")
		if err != nil {
			continue
		}
		ps.ID = psid
		key := s.idempotencyKey("import-practice", "")
		ps.Title = ps.Title + " · " + key
		if _, err := s.store.CreatePracticeSet(ctx, ps, key, hashRequest(items)); err != nil {
			continue
		}
		importedPractice++
	}
	// Sheets are keyed by old unit ids in DSH coursepacks.
	if len(pack.Sheets) > 0 {
		sheets := append([]course.CheatSheet(nil), reloaded.Sheets...)
		for oldUnitID, src := range pack.Sheets {
			newUnitID := oldUnitToNew[oldUnitID]
			if newUnitID == "" {
				continue
			}
			sheet := course.CheatSheet{ID: fmt.Sprintf("sheet-%s", newUnitID), UnitID: newUnitID, Title: src.Title}
			for _, section := range src.Sections {
				heading := firstNonEmpty(strings.TrimSpace(section.Title), strings.TrimSpace(section.Heading))
				line := course.SheetSection{Heading: heading}
				for _, rawItem := range section.Items {
					var text string
					if json.Unmarshal(rawItem, &text) == nil {
						line.Items = append(line.Items, text)
						continue
					}
					var object struct {
						Text string `json:"text"`
						Body string `json:"body"`
						Tex  string `json:"tex"`
					}
					if json.Unmarshal(rawItem, &object) == nil {
						valueText := firstNonEmpty(object.Text, object.Body, object.Tex)
						if valueText != "" {
							line.Items = append(line.Items, valueText)
						}
					}
				}
				if heading != "" && len(line.Items) > 0 {
					sheet.Sections = append(sheet.Sections, line)
				}
			}
			if sheet.Title != "" && len(sheet.Sections) > 0 {
				sheets = append(sheets, sheet)
				importedSheets++
			}
		}
		reloaded.Sheets = sheets
		if updated, err := s.store.UpdateCourse(ctx, reloaded, now); err == nil {
			created = updated
		}
	}
	importedCards += s.importPackCards(ctx, created.ID, pack.Cards)
	for oldUnitID, deck := range pack.UnitCards {
		newUnitID := oldUnitToNew[oldUnitID]
		if newUnitID == "" {
			continue
		}
		importedCards += s.importPackCards(ctx, created.ID, deck, newUnitID)
	}
	finalView := s.courseViewFor(created)
	return map[string]any{
		"ok": true, "course": finalView,
		"imported": map[string]int{"boards": importedBoards, "practice": importedPractice, "sheets": importedSheets, "cards": importedCards},
	}, nil
}

func (s *Service) importPackCards(ctx context.Context, courseID string, source []coursePackCard, unitID ...string) int {
	if len(source) == 0 {
		return 0
	}
	now := s.now()
	cards := make([]flashcard.Card, 0, len(source))
	for _, item := range source {
		front := firstNonEmpty(strings.TrimSpace(item.Front), strings.TrimSpace(item.Question))
		back := firstNonEmpty(strings.TrimSpace(item.Back), strings.TrimSpace(item.Answer))
		if front == "" || back == "" {
			continue
		}
		cards = append(cards, flashcard.Card{
			ID: fmt.Sprintf("card-import-%d", len(cards)+1), CourseID: courseID,
			LessonID: firstNonEmpty(unitID...), Front: front, Back: back, DueAt: now, CreatedAt: now, UpdatedAt: now,
		})
	}
	if len(cards) == 0 {
		return 0
	}
	key := s.idempotencyKey("import-cards", "")
	for index := range cards {
		cards[index].ID = fmt.Sprintf("card-%s-%d", key, index+1)
	}
	if err := flashcard.ValidateBatch(cards); err != nil {
		return 0
	}
	created, err := s.store.CreateFlashcards(ctx, cards, key, hashRequest(cards), now)
	if err != nil {
		return 0
	}
	return len(created)
}

// normalizeBoardOps keeps valid DSH figure ops and downgrades unsafe or
// malformed ones into a caption-preserving placeholder instead of failing the
// whole board. This mirrors DSH's MissingFigure fallback and is shared by
// coursepack import and model-generated lessons.
func normalizeBoardOps(ops []lesson.Op) []lesson.Op {
	out := make([]lesson.Op, 0, len(ops))
	for index, op := range ops {
		probe := op
		if strings.TrimSpace(probe.ID) == "" {
			probe.ID = fmt.Sprintf("imp-%d", index+1)
			op.ID = probe.ID
		}
		if err := lesson.ValidateOperation(&probe); err != nil {
			switch op.Type {
			case "svg", "chart", "plot", "anim":
				caption := firstNonEmpty(op.Caption, op.Text)
				out = append(out, lesson.Op{Type: "missing", ID: op.ID, Of: op.Type, Caption: caption, Formula: op.Formula, At: op.At})
			default:
				out = append(out, lesson.Op{Type: "note", ID: op.ID, Text: firstNonEmpty(op.Text, op.Caption, "内容未能导入"), At: op.At})
			}
			continue
		}
		// Preserve the author's full figure payload (chart/plot/anim fields are
		// decoded into Op.Chart/Plot/Anim by UnmarshalJSON and normalized by the
		// browser using DSH's own chart/plot/sanitize modules).
		out = append(out, op)
	}
	return out
}

// keep storage import used on older builds where sqlite helpers are behind
var _ = storage.ErrNotFound
