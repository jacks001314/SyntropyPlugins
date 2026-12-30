// Package course defines durable course blueprints for the teacher workbench.
package course

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ai_teacher_board/internal/lesson"
)

type Settings struct {
	Timeline      string `json:"timeline,omitempty"`
	Size          string `json:"size,omitempty"`
	WeeklyMinutes int    `json:"weeklyMinutes,omitempty"`
	Deadline      string `json:"deadline,omitempty"`
	StudyDays     []int  `json:"studyDays,omitempty"`
}

type Concept struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type Material struct {
	ID        string `json:"id,omitempty"`
	Title     string `json:"title"`
	Kind      string `json:"kind,omitempty"`
	Reference string `json:"reference,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Pages     int    `json:"pages,omitempty"`
}

type OutlineLesson struct {
	ID               string    `json:"id,omitempty"`
	Title            string    `json:"title"`
	Summary          string    `json:"summary,omitempty"`
	Objectives       []string  `json:"objectives,omitempty"`
	Concepts         []Concept `json:"concepts,omitempty"`
	EstimatedMinutes int       `json:"estimatedMinutes,omitempty"`
	Kind             string    `json:"kind,omitempty"`
	Depth            string    `json:"depth,omitempty"`
	LessonID         string    `json:"lessonId,omitempty"`
}

type Lecture struct {
	ID      string          `json:"id,omitempty"`
	Title   string          `json:"title"`
	Summary string          `json:"summary,omitempty"`
	Lessons []OutlineLesson `json:"lessons"`
}

type Unit struct {
	ID         string    `json:"id,omitempty"`
	Title      string    `json:"title"`
	Summary    string    `json:"summary,omitempty"`
	Objectives []string  `json:"objectives,omitempty"`
	Lectures   []Lecture `json:"lectures"`
}

// SkeletonUnit is one planned unit of a systematic course before its lectures
// and lessons are written out. It is kept on the course document so the UI and
// resumable expansion jobs share the same durable plan.
type SkeletonUnit struct {
	ID         string   `json:"id,omitempty"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary,omitempty"`
	Objectives []string `json:"objectives,omitempty"`
	Points     []string `json:"points,omitempty"`
	Lessons    int      `json:"lessons"`
}

type IntakeOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

type IntakeQuestion struct {
	ID      string         `json:"id"`
	Prompt  string         `json:"prompt"`
	Topic   string         `json:"topic,omitempty"`
	Multi   bool           `json:"multi,omitempty"`
	Options []IntakeOption `json:"options"`
}

type IntakeAnswer struct {
	Choice []string `json:"choice,omitempty"`
	Other  string   `json:"other,omitempty"`
}

type Intake struct {
	Questions []IntakeQuestion        `json:"questions,omitempty"`
	Answers   map[string]IntakeAnswer `json:"answers,omitempty"`
	At        time.Time               `json:"at,omitempty"`
}

type Milestone struct {
	ID     string `json:"id,omitempty"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
}

type RubricCriterion struct {
	ID        string `json:"id,omitempty"`
	Criterion string `json:"criterion"`
	Points    int    `json:"points,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type Project struct {
	ID                  string            `json:"id,omitempty"`
	Title               string            `json:"title"`
	Kind                string            `json:"kind,omitempty"`
	Brief               string            `json:"brief,omitempty"`
	Skills              []string          `json:"skills,omitempty"`
	Milestones          []Milestone       `json:"milestones,omitempty"`
	Rubric              []RubricCriterion `json:"rubric,omitempty"`
	StarterFiles        []string          `json:"starterFiles,omitempty"`
	StarterFileContents map[string]string `json:"starterFileContents,omitempty"`
	UnitID              string            `json:"unitId,omitempty"`
}

type SheetSection struct {
	Heading string   `json:"heading"`
	Items   []string `json:"items"`
}

type CheatSheet struct {
	ID       string         `json:"id,omitempty"`
	UnitID   string         `json:"unitId,omitempty"`
	Title    string         `json:"title"`
	Sections []SheetSection `json:"sections,omitempty"`
}

type Course struct {
	ID          string         `json:"id,omitempty"`
	Title       string         `json:"title"`
	Subtitle    string         `json:"subtitle,omitempty"`
	Emoji       string         `json:"emoji,omitempty"`
	Summary     string         `json:"summary,omitempty"`
	Goal        string         `json:"goal,omitempty"`
	Language    string         `json:"language,omitempty"`
	Level       string         `json:"level,omitempty"`
	Status      string         `json:"status,omitempty"`
	Scope       string         `json:"scope,omitempty"`
	Settings    Settings       `json:"settings,omitempty"`
	Units       []Unit         `json:"units"`
	Skeleton    []SkeletonUnit `json:"skeleton,omitempty"`
	Projects    []Project      `json:"projects,omitempty"`
	Intake      *Intake        `json:"intake,omitempty"`
	Sheets      []CheatSheet   `json:"sheets,omitempty"`
	Materials   []Material     `json:"materials,omitempty"`
	CreatedAt   time.Time      `json:"createdAt,omitempty"`
	UpdatedAt   time.Time      `json:"updatedAt,omitempty"`
	ConfirmedAt time.Time      `json:"confirmedAt,omitempty"`
}

func (c *Course) Normalize() error {
	c.ID = clean(c.ID, 120)
	c.Title = clean(c.Title, 300)
	if c.Title == "" && c.Status != "" && strings.ToLower(strings.TrimSpace(c.Status)) == "intake" {
		c.Title = clean(c.Goal, 300)
		if c.Title == "" {
			c.Title = "新课程"
		}
	}
	if c.Title == "" {
		return errors.New("course title is required")
	}
	c.Subtitle = clean(c.Subtitle, 600)
	c.Emoji = clean(c.Emoji, 16)
	c.Summary = clean(c.Summary, 4000)
	c.Goal = clean(c.Goal, 4000)
	c.Language = clean(c.Language, 32)
	if c.Language == "" {
		c.Language = "zh-CN"
	}
	c.Level = clean(c.Level, 64)
	c.Status = strings.ToLower(clean(c.Status, 32))
	if c.Status == "" {
		c.Status = "draft"
	}
	if c.Status != "intake" && c.Status != "blueprint" && c.Status != "draft" && c.Status != "skeleton" && c.Status != "ready" && c.Status != "archived" {
		return fmt.Errorf("unsupported course status %q", c.Status)
	}
	c.Settings.Timeline = strings.ToLower(clean(c.Settings.Timeline, 32))
	switch c.Settings.Timeline {
	case "", "intensive", "balanced", "relaxed":
	default:
		return fmt.Errorf("unsupported course timeline %q", c.Settings.Timeline)
	}
	if c.Settings.Timeline == "" {
		c.Settings.Timeline = "balanced"
	}
	c.Settings.Size = strings.ToLower(clean(c.Settings.Size, 32))
	switch c.Settings.Size {
	case "", "auto", "short", "standard", "full", "system":
	default:
		return fmt.Errorf("unsupported course size %q", c.Settings.Size)
	}
	if c.Settings.Size == "" {
		c.Settings.Size = "auto"
	}
	if c.Settings.WeeklyMinutes == 0 {
		c.Settings.WeeklyMinutes = 120
	}
	if c.Settings.WeeklyMinutes < 15 {
		c.Settings.WeeklyMinutes = 15
	}
	if c.Settings.WeeklyMinutes > 10080 {
		c.Settings.WeeklyMinutes = 10080
	}
	c.Settings.Deadline = clean(c.Settings.Deadline, 32)
	if c.Settings.Deadline != "" {
		if _, err := time.Parse("2006-01-02", c.Settings.Deadline); err != nil {
			return errors.New("deadline must use YYYY-MM-DD")
		}
	}
	if len(c.Settings.StudyDays) == 0 {
		c.Settings.StudyDays = []int{1, 2, 3, 4, 5, 6, 0}
	}
	seenDays := map[int]struct{}{}
	days := make([]int, 0, len(c.Settings.StudyDays))
	for _, day := range c.Settings.StudyDays {
		if day < 0 || day > 6 {
			return fmt.Errorf("study day %d is outside 0..6", day)
		}
		if _, duplicate := seenDays[day]; duplicate {
			continue
		}
		seenDays[day] = struct{}{}
		days = append(days, day)
	}
	c.Settings.StudyDays = days
	if err := normalizeIntake(c.Intake); err != nil {
		return err
	}
	if c.Status == "intake" {
		c.Units = []Unit{}
		c.Projects = []Project{}
		c.Sheets = []CheatSheet{}
		c.Materials = normalizeMaterials(c.Materials)
		return nil
	}
	if c.Status == "skeleton" {
		if err := normalizeSkeleton(c); err != nil {
			return err
		}
		if len(c.Units) == 0 {
			c.Materials = normalizeMaterials(c.Materials)
			if err := normalizeProjects(c); err != nil {
				return err
			}
			return nil
		}
	}
	if len(c.Units) == 0 || len(c.Units) > 24 {
		return errors.New("course requires between 1 and 24 units")
	}
	seenUnits := map[string]struct{}{}
	seenLectures := map[string]struct{}{}
	seenLessons := map[string]struct{}{}
	lessonCount := 0
	for unitIndex := range c.Units {
		unit := &c.Units[unitIndex]
		unit.ID = ensureID(&unit.ID, fmt.Sprintf("unt-%d", unitIndex+1))
		if _, duplicate := seenUnits[unit.ID]; duplicate {
			return fmt.Errorf("duplicate course unit %q", unit.ID)
		}
		seenUnits[unit.ID] = struct{}{}
		unit.Title = clean(unit.Title, 300)
		if unit.Title == "" {
			return fmt.Errorf("course unit %d requires a title", unitIndex+1)
		}
		unit.Summary = clean(unit.Summary, 1600)
		unit.Objectives = cleanList(unit.Objectives, 24, 600)
		if len(unit.Lectures) == 0 || len(unit.Lectures) > 48 {
			return fmt.Errorf("unit %q requires between 1 and 48 lectures", unit.ID)
		}
		for lectureIndex := range unit.Lectures {
			lecture := &unit.Lectures[lectureIndex]
			lecture.ID = ensureID(&lecture.ID, fmt.Sprintf("lec-%d-%d", unitIndex+1, lectureIndex+1))
			if _, duplicate := seenLectures[lecture.ID]; duplicate {
				return fmt.Errorf("duplicate course lecture %q", lecture.ID)
			}
			seenLectures[lecture.ID] = struct{}{}
			lecture.Title = clean(lecture.Title, 300)
			if lecture.Title == "" {
				return fmt.Errorf("unit %q lecture %d requires a title", unit.ID, lectureIndex+1)
			}
			lecture.Summary = clean(lecture.Summary, 1600)
			if len(lecture.Lessons) == 0 || len(lecture.Lessons) > 48 {
				return fmt.Errorf("lecture %q requires between 1 and 48 lessons", lecture.ID)
			}
			for lessonIndex := range lecture.Lessons {
				item := &lecture.Lessons[lessonIndex]
				item.ID = ensureID(&item.ID, fmt.Sprintf("ol-%d-%d-%d", unitIndex+1, lectureIndex+1, lessonIndex+1))
				if _, duplicate := seenLessons[item.ID]; duplicate {
					return fmt.Errorf("duplicate outline lesson %q", item.ID)
				}
				seenLessons[item.ID] = struct{}{}
				item.Title = clean(item.Title, 300)
				if item.Title == "" {
					return fmt.Errorf("lecture %q lesson %d requires a title", lecture.ID, lessonIndex+1)
				}
				item.Summary = clean(item.Summary, 1600)
				item.Objectives = cleanList(item.Objectives, 16, 600)
				item.Concepts = cleanConcepts(item.Concepts)
				item.EstimatedMinutes = clamp(item.EstimatedMinutes, 0, 240)
				item.Kind = strings.ToLower(clean(item.Kind, 32))
				if item.Kind == "" {
					item.Kind = "lesson"
				}
				switch item.Kind {
				case "lesson", "remedial", "review", "challenge":
				default:
					return fmt.Errorf("unsupported outline lesson kind %q", item.Kind)
				}
				item.Depth = strings.ToLower(clean(item.Depth, 32))
				switch item.Depth {
				case "", "intuition", "definition", "derivation", "application", "extension":
				default:
					return fmt.Errorf("unsupported outline lesson depth %q", item.Depth)
				}
				item.LessonID = clean(item.LessonID, 120)
				lessonCount += 1
			}
		}
	}
	if lessonCount > 160 {
		return errors.New("course has more than 160 lessons")
	}
	c.Materials = normalizeMaterials(c.Materials)
	if err := normalizeProjects(c); err != nil {
		return err
	}
	normalizeSheets(c)
	return nil
}

func normalizeSkeleton(c *Course) error {
	if len(c.Skeleton) == 0 {
		return errors.New("system course skeleton requires between 1 and 24 units")
	}
	if len(c.Skeleton) > 24 {
		c.Skeleton = c.Skeleton[:24]
	}
	seen := map[string]struct{}{}
	plannedLessons := 0
	for index := range c.Skeleton {
		unit := &c.Skeleton[index]
		unit.ID = ensureID(&unit.ID, fmt.Sprintf("ske-%d", index+1))
		if _, duplicate := seen[unit.ID]; duplicate {
			unit.ID = fmt.Sprintf("ske-%d-%d", index+1, len(seen)+1)
		}
		seen[unit.ID] = struct{}{}
		unit.Title = clean(unit.Title, 300)
		if unit.Title == "" {
			unit.Title = fmt.Sprintf("单元 %d", index+1)
		}
		unit.Summary = clean(unit.Summary, 1600)
		unit.Objectives = cleanList(unit.Objectives, 8, 600)
		unit.Points = cleanList(unit.Points, 20, 300)
		if unit.Lessons < 1 {
			unit.Lessons = 1
		}
		if unit.Lessons > 24 {
			unit.Lessons = 24
		}
		plannedLessons += unit.Lessons
	}
	if plannedLessons > 160 {
		return errors.New("system course skeleton plans more than 160 lessons")
	}
	return nil
}

func normalizeIntake(intake *Intake) error {
	if intake == nil {
		return nil
	}
	if len(intake.Questions) > 8 {
		intake.Questions = intake.Questions[:8]
	}
	questions := make([]IntakeQuestion, 0, len(intake.Questions))
	known := map[string]map[string]struct{}{}
	for index, question := range intake.Questions {
		question.ID = strings.TrimSpace(question.ID)
		if question.ID == "" {
			question.ID = fmt.Sprintf("q%d", index+1)
		}
		if _, duplicate := known[question.ID]; duplicate {
			return fmt.Errorf("duplicate intake question %q", question.ID)
		}
		question.Prompt = clean(question.Prompt, 500)
		question.Topic = strings.ToLower(clean(question.Topic, 32))
		if question.Topic == "" {
			question.Topic = "other"
		}
		options := make([]IntakeOption, 0, len(question.Options))
		optionIDs := map[string]struct{}{}
		for optionIndex, option := range question.Options {
			if len(options) >= 8 {
				break
			}
			option.Label = clean(option.Label, 260)
			option.Detail = clean(option.Detail, 600)
			if option.Label == "" {
				continue
			}
			option.ID = clean(option.ID, 16)
			if option.ID == "" {
				option.ID = fmt.Sprintf("%c", 'a'+len(options))
			}
			if _, duplicate := optionIDs[option.ID]; duplicate {
				option.ID = fmt.Sprintf("%c%d", 'a'+len(options), optionIndex+1)
			}
			optionIDs[option.ID] = struct{}{}
			options = append(options, option)
		}
		if question.Prompt == "" || len(options) < 2 {
			continue
		}
		question.Options = options
		questions = append(questions, question)
		known[question.ID] = optionIDs
	}
	intake.Questions = questions
	answers := make(map[string]IntakeAnswer, len(intake.Answers))
	for questionID, answer := range intake.Answers {
		options, ok := known[questionID]
		if !ok {
			continue
		}
		seen := map[string]struct{}{}
		choice := make([]string, 0, len(answer.Choice))
		for _, value := range answer.Choice {
			value = clean(value, 16)
			if _, valid := options[value]; !valid {
				continue
			}
			if _, duplicate := seen[value]; duplicate {
				continue
			}
			seen[value] = struct{}{}
			choice = append(choice, value)
		}
		multi := false
		for _, question := range questions {
			if question.ID == questionID {
				multi = question.Multi
				break
			}
		}
		if !multi && len(choice) > 1 {
			choice = choice[:1]
		}
		other := clean(answer.Other, 1200)
		if len(choice) > 0 || other != "" {
			answers[questionID] = IntakeAnswer{Choice: choice, Other: other}
		}
	}
	if len(answers) == 0 {
		answers = nil
	}
	intake.Answers = answers
	return nil
}

func normalizeMaterials(values []Material) []Material {
	materials := make([]Material, 0, len(values))
	seen := map[string]struct{}{}
	for _, material := range values {
		if len(materials) >= 30 {
			break
		}
		material.ID = ensureID(&material.ID, fmt.Sprintf("mat-%d", len(materials)+1))
		if _, duplicate := seen[material.ID]; duplicate {
			continue
		}
		seen[material.ID] = struct{}{}
		material.Title = clean(material.Title, 500)
		material.Kind = clean(material.Kind, 64)
		material.Reference = clean(material.Reference, 2000)
		material.Summary = clean(material.Summary, 2000)
		material.Pages = clamp(material.Pages, 0, 100000)
		if material.Title == "" && material.Reference == "" {
			continue
		}
		if material.Title == "" {
			material.Title = material.Reference
		}
		materials = append(materials, material)
	}
	return materials
}

func normalizeProjects(c *Course) error {
	if c.Status == "blueprint" && len(c.Projects) == 0 {
		return errors.New("course blueprint requires at least one project")
	}
	if len(c.Projects) > 8 {
		c.Projects = c.Projects[:8]
	}
	units := make(map[string]struct{}, len(c.Units)+len(c.Skeleton))
	for _, unit := range c.Units {
		units[unit.ID] = struct{}{}
	}
	// During skeleton -> blueprint expansion, projects already reference the
	// planned unit ids (unt-N) before the full unit outlines exist. Keep those
	// links valid until the corresponding units are expanded and saved.
	for index, unit := range c.Skeleton {
		id := unit.ID
		if id == "" {
			id = fmt.Sprintf("unt-%d", index+1)
		}
		units[id] = struct{}{}
	}
	projects := make([]Project, 0, len(c.Projects))
	seen := map[string]struct{}{}
	for index, project := range c.Projects {
		project.ID = ensureID(&project.ID, fmt.Sprintf("prj-%d", index+1))
		if _, duplicate := seen[project.ID]; duplicate {
			project.ID = fmt.Sprintf("prj-%d", index+1)
			for suffix := 1; ; suffix++ {
				if _, exists := seen[project.ID]; !exists {
					break
				}
				project.ID = fmt.Sprintf("prj-%d-%d", index+1, suffix)
			}
		}
		project.Title = clean(project.Title, 300)
		if project.Title == "" {
			continue
		}
		project.Kind = strings.ToLower(clean(project.Kind, 32))
		if project.Kind == "" {
			project.Kind = "practice"
		}
		switch project.Kind {
		case "code", "writing", "analysis", "design", "practice", "other":
		default:
			project.Kind = "other"
		}
		project.Brief = clean(project.Brief, 4000)
		project.Skills = cleanList(project.Skills, 16, 160)
		project.UnitID = clean(project.UnitID, 120)
		if project.UnitID != "" {
			if _, ok := units[project.UnitID]; !ok {
				project.UnitID = ""
			}
		}
		if len(project.Milestones) > 12 {
			project.Milestones = project.Milestones[:12]
		}
		milestones := make([]Milestone, 0, len(project.Milestones))
		for mi := range project.Milestones {
			m := &project.Milestones[mi]
			m.ID = clean(m.ID, 120)
			if m.ID == "" {
				m.ID = fmt.Sprintf("%s-m%d", project.ID, len(milestones)+1)
			}
			m.Title = clean(m.Title, 500)
			m.Detail = clean(m.Detail, 1600)
			if m.Title != "" {
				milestones = append(milestones, *m)
			}
		}
		project.Milestones = milestones
		if len(project.Rubric) > 12 {
			project.Rubric = project.Rubric[:12]
		}
		rubric := make([]RubricCriterion, 0, len(project.Rubric))
		for ri := range project.Rubric {
			r := &project.Rubric[ri]
			r.ID = clean(r.ID, 120)
			if r.ID == "" {
				r.ID = fmt.Sprintf("%s-r%d", project.ID, len(rubric)+1)
			}
			r.Criterion = clean(r.Criterion, 500)
			r.Detail = clean(r.Detail, 1600)
			r.Points = clamp(r.Points, 0, 100)
			if r.Criterion != "" {
				rubric = append(rubric, *r)
			}
		}
		project.Rubric = rubric
		project.StarterFiles = cleanList(project.StarterFiles, 24, 240)
		if len(project.StarterFileContents) > 0 {
			kept := make(map[string]string, len(project.StarterFileContents))
			for path, content := range project.StarterFileContents {
				path = clean(path, 240)
				if path == "" {
					continue
				}
				kept[path] = clean(content, 20000)
			}
			if len(kept) > 0 {
				project.StarterFileContents = kept
			} else {
				project.StarterFileContents = nil
			}
		}
		seen[project.ID] = struct{}{}
		projects = append(projects, project)
	}
	c.Projects = projects
	return nil
}

func normalizeSheets(c *Course) {
	if len(c.Sheets) > 24 {
		c.Sheets = c.Sheets[:24]
	}
	sheets := make([]CheatSheet, 0, len(c.Sheets))
	seen := map[string]struct{}{}
	for index, sheet := range c.Sheets {
		sheet.ID = clean(sheet.ID, 120)
		if sheet.ID == "" {
			sheet.ID = fmt.Sprintf("sheet-%d", index+1)
		}
		if _, duplicate := seen[sheet.ID]; duplicate {
			continue
		}
		sheet.UnitID = clean(sheet.UnitID, 120)
		sheet.Title = clean(sheet.Title, 300)
		if sheet.Title == "" {
			continue
		}
		if len(sheet.Sections) > 16 {
			sheet.Sections = sheet.Sections[:16]
		}
		sections := make([]SheetSection, 0, len(sheet.Sections))
		for _, section := range sheet.Sections {
			section.Heading = clean(section.Heading, 300)
			section.Items = cleanList(section.Items, 24, 1200)
			if section.Heading != "" && len(section.Items) > 0 {
				sections = append(sections, section)
			}
		}
		sheet.Sections = sections
		seen[sheet.ID] = struct{}{}
		sheets = append(sheets, sheet)
	}
	c.Sheets = sheets
}

func (c Course) TotalLessons() int {
	total := 0
	for _, unit := range c.Units {
		for _, lecture := range unit.Lectures {
			total += len(lecture.Lessons)
		}
	}
	if total == 0 && c.Status == "skeleton" {
		for _, unit := range c.Skeleton {
			total += unit.Lessons
		}
	}
	return total
}

func (c Course) TotalMinutes() int {
	total := 0
	for _, unit := range c.Units {
		for _, lecture := range unit.Lectures {
			for _, item := range lecture.Lessons {
				if item.EstimatedMinutes > 0 {
					total += item.EstimatedMinutes
				} else {
					total += 15
				}
			}
		}
	}
	return total
}

func (c *Course) AttachLesson(outlineLessonID, lessonID string) bool {
	for unitIndex := range c.Units {
		for lectureIndex := range c.Units[unitIndex].Lectures {
			for itemIndex := range c.Units[unitIndex].Lectures[lectureIndex].Lessons {
				item := &c.Units[unitIndex].Lectures[lectureIndex].Lessons[itemIndex]
				if item.ID == outlineLessonID {
					item.LessonID = lessonID
					return true
				}
			}
		}
	}
	return false
}

func LessonStub(courseTitle, unitTitle, title, summary string) Course {
	return Course{
		Title:  courseTitle,
		Status: "ready",
		Units: []Unit{{
			Title: unitTitle,
			Lectures: []Lecture{{
				Title: unitTitle,
				Lessons: []OutlineLesson{{
					Title: title, Summary: summary, Kind: "lesson",
				}},
			}},
		}},
	}
}

func ensureID(value *string, prefix string) string {
	*value = clean(*value, 120)
	if *value == "" {
		*value = prefix
	}
	return *value
}

func clean(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

func cleanList(values []string, max, limit int) []string {
	if len(values) > max {
		values = values[:max]
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = clean(value, limit); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func cleanConcepts(values []Concept) []Concept {
	if len(values) > 100 {
		values = values[:100]
	}
	result := make([]Concept, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value.ID = clean(value.ID, 120)
		value.Label = clean(value.Label, 300)
		if value.ID == "" {
			continue
		}
		if _, duplicate := seen[value.ID]; duplicate {
			continue
		}
		seen[value.ID] = struct{}{}
		if value.Label == "" {
			value.Label = value.ID
		}
		result = append(result, value)
	}
	return result
}

func clamp(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

var _ = lesson.SchemaVersion
