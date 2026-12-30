// Package practice defines durable practice sets and attempts independent of a classroom.
package practice

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ai_teacher_board/internal/lesson"
)

type Item struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Prompt      string   `json:"prompt"`
	Options     []string `json:"options,omitempty"`
	Answer      any      `json:"answer,omitempty"`
	Tolerance   float64  `json:"tolerance,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Rubric      []string `json:"rubric,omitempty"`
	Difficulty  int      `json:"difficulty,omitempty"`
	Hints       []string `json:"hints,omitempty"`
	Explanation string   `json:"explanation,omitempty"`
	ConceptIDs  []string `json:"conceptIds,omitempty"`
}

// UnmarshalJSON accepts the DSH practice shape (object options, option ids
// and multi-answer arrays) by reusing the lesson check decoder.
func (i *Item) UnmarshalJSON(data []byte) error {
	var check lesson.Check
	if err := json.Unmarshal(data, &check); err != nil {
		return err
	}
	*i = Item{
		ID: check.ID, Kind: check.Kind, Prompt: check.Prompt, Options: check.Options,
		Answer: check.Answer, Tolerance: check.Tolerance, Unit: check.Unit, Rubric: check.Rubric,
		Difficulty: check.Difficulty, Hints: check.Hints, Explanation: check.Explanation,
		ConceptIDs: check.ConceptIDs,
	}
	return nil
}

type Set struct {
	ID        string    `json:"id,omitempty"`
	CourseID  string    `json:"courseId,omitempty"`
	LessonID  string    `json:"lessonId,omitempty"`
	Title     string    `json:"title"`
	Items     []Item    `json:"items"`
	CreatedAt time.Time `json:"createdAt,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

type PublicItem struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Prompt     string   `json:"prompt"`
	Options    []string `json:"options,omitempty"`
	Unit       string   `json:"unit,omitempty"`
	Difficulty int      `json:"difficulty,omitempty"`
	Hints      []string `json:"hints,omitempty"`
	ConceptIDs []string `json:"conceptIds,omitempty"`
}

type PublicSet struct {
	ID        string       `json:"id"`
	CourseID  string       `json:"courseId,omitempty"`
	LessonID  string       `json:"lessonId,omitempty"`
	Title     string       `json:"title"`
	Items     []PublicItem `json:"items"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

type Attempt struct {
	ID          string     `json:"id"`
	SetID       string     `json:"setId"`
	ItemID      string     `json:"itemId"`
	LessonID    string     `json:"lessonId"`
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

func (s *Set) Normalize() error {
	s.ID = clean(s.ID, 120)
	s.CourseID = clean(s.CourseID, 120)
	s.LessonID = clean(s.LessonID, 120)
	s.Title = clean(s.Title, 300)
	if s.Title == "" {
		return errors.New("practice set title is required")
	}
	if len(s.Items) == 0 || len(s.Items) > 60 {
		return fmt.Errorf("practice set requires between 1 and 60 items")
	}
	seen := map[string]struct{}{}
	for index := range s.Items {
		item := &s.Items[index]
		item.ID = clean(item.ID, 120)
		if item.ID == "" {
			item.ID = fmt.Sprintf("item-%d", index+1)
		}
		if _, duplicate := seen[item.ID]; duplicate {
			return fmt.Errorf("duplicate practice item %q", item.ID)
		}
		seen[item.ID] = struct{}{}
		check := lesson.Check{
			ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: append([]string(nil), item.Options...),
			Answer: item.Answer, Tolerance: item.Tolerance, Unit: item.Unit, Rubric: append([]string(nil), item.Rubric...),
			Difficulty: item.Difficulty, Hints: append([]string(nil), item.Hints...), Explanation: item.Explanation,
			ConceptIDs: append([]string(nil), item.ConceptIDs...),
		}
		probe := lesson.Lesson{
			Title: "practice",
			Steps: []lesson.Step{{
				ID: "practice-item", Say: "practice", Ops: []lesson.Op{}, Check: &check,
			}},
		}
		if err := probe.Normalize(); err != nil {
			return fmt.Errorf("practice item %q: %w", item.ID, err)
		}
		item.Kind = check.Kind
		item.Prompt = check.Prompt
		item.Options = check.Options
		item.Answer = check.Answer
		item.Tolerance = check.Tolerance
		item.Unit = check.Unit
		item.Rubric = check.Rubric
		item.Difficulty = check.Difficulty
		item.Hints = check.Hints
		item.Explanation = check.Explanation
		item.ConceptIDs = check.ConceptIDs
	}
	return nil
}

func (s Set) Public() PublicSet {
	items := make([]PublicItem, 0, len(s.Items))
	for _, item := range s.Items {
		items = append(items, item.Public())
	}
	return PublicSet{
		ID: s.ID, CourseID: s.CourseID, LessonID: s.LessonID, Title: s.Title,
		Items: items, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func (i Item) Public() PublicItem {
	return PublicItem{
		ID: i.ID, Kind: i.Kind, Prompt: i.Prompt, Options: append([]string(nil), i.Options...),
		Unit: i.Unit, Difficulty: i.Difficulty, Hints: append([]string(nil), i.Hints...),
		ConceptIDs: append([]string(nil), i.ConceptIDs...),
	}
}

func (i Item) Check() lesson.Check {
	return lesson.Check{
		ID: i.ID, Kind: i.Kind, Prompt: i.Prompt, Options: append([]string(nil), i.Options...),
		Answer: i.Answer, Tolerance: i.Tolerance, Unit: i.Unit, Rubric: append([]string(nil), i.Rubric...),
		Difficulty: i.Difficulty, Hints: append([]string(nil), i.Hints...), Explanation: i.Explanation,
		ConceptIDs: append([]string(nil), i.ConceptIDs...),
	}
}

func NormalizeConfidence(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "sure":
		return "sure"
	case "guess":
		return "guess"
	default:
		return "unsure"
	}
}

func clean(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
