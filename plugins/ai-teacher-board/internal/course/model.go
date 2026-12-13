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

type Course struct {
	ID          string     `json:"id,omitempty"`
	Title       string     `json:"title"`
	Subtitle    string     `json:"subtitle,omitempty"`
	Emoji       string     `json:"emoji,omitempty"`
	Summary     string     `json:"summary,omitempty"`
	Goal        string     `json:"goal,omitempty"`
	Language    string     `json:"language,omitempty"`
	Level       string     `json:"level,omitempty"`
	Status      string     `json:"status,omitempty"`
	Settings    Settings   `json:"settings,omitempty"`
	Units       []Unit     `json:"units"`
	Materials   []Material `json:"materials,omitempty"`
	CreatedAt   time.Time  `json:"createdAt,omitempty"`
	UpdatedAt   time.Time  `json:"updatedAt,omitempty"`
	ConfirmedAt time.Time  `json:"confirmedAt,omitempty"`
}

func (c *Course) Normalize() error {
	c.ID = clean(c.ID, 120)
	c.Title = clean(c.Title, 300)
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
	if c.Status != "draft" && c.Status != "ready" && c.Status != "archived" {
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
	case "", "auto", "short", "standard", "full":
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
	if len(c.Units) == 0 || len(c.Units) > 24 {
		return errors.New("course requires between 1 and 24 units")
	}
	seenUnits := map[string]struct{}{}
	seenLectures := map[string]struct{}{}
	seenLessons := map[string]struct{}{}
	seenMaterials := map[string]struct{}{}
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
	if len(c.Materials) > 30 {
		return errors.New("course has more than 30 materials")
	}
	materials := make([]Material, 0, len(c.Materials))
	for _, material := range c.Materials {
		material.ID = ensureID(&material.ID, fmt.Sprintf("mat-%d", len(materials)+1))
		if _, duplicate := seenMaterials[material.ID]; duplicate {
			continue
		}
		seenMaterials[material.ID] = struct{}{}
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
	c.Materials = materials
	return nil
}

func (c Course) TotalLessons() int {
	total := 0
	for _, unit := range c.Units {
		for _, lecture := range unit.Lectures {
			total += len(lecture.Lessons)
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
