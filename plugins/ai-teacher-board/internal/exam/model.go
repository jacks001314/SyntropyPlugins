package exam

import (
	"time"
)

// Item is one question on a mock paper. It embeds the same grading shape as a
// practice item, so lesson.Grade and lesson.Check stay the single source of
// truth for answer checking.
type Item struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Prompt      string   `json:"prompt"`
	Options     []string `json:"options,omitempty"`
	Answer      any      `json:"answer,omitempty"`
	Tolerance   float64  `json:"tolerance,omitempty"`
	Rubric      []string `json:"rubric,omitempty"`
	Explanation string   `json:"explanation,omitempty"`
	ConceptIDs  []string `json:"conceptIds,omitempty"`
	Points      int      `json:"points"`
}

type PublicItem struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Prompt     string   `json:"prompt"`
	Options    []string `json:"options,omitempty"`
	ConceptIDs []string `json:"conceptIds,omitempty"`
	Points     int      `json:"points"`
}

type Paper struct {
	ID               string     `json:"id"`
	ExamID           string     `json:"examId"`
	CourseID         string     `json:"courseId"`
	CourseTitle      string     `json:"courseTitle,omitempty"`
	Title            string     `json:"title"`
	UnitID           string     `json:"unitId,omitempty"`
	RequestedMinutes int        `json:"requestedMinutes"`
	Items            []Item     `json:"items"`
	CreatedAt        time.Time  `json:"createdAt"`
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

type PublicPaper struct {
	ID               string       `json:"id"`
	ExamID           string       `json:"examId"`
	CourseID         string       `json:"courseId"`
	CourseTitle      string       `json:"courseTitle,omitempty"`
	Title            string       `json:"title"`
	UnitID           string       `json:"unitId,omitempty"`
	RequestedMinutes int          `json:"requestedMinutes"`
	Items            []PublicItem `json:"items"`
	CreatedAt        time.Time    `json:"createdAt"`
	StartedAt        *time.Time   `json:"startedAt,omitempty"`
	FinishedAt       *time.Time   `json:"finishedAt,omitempty"`
	UpdatedAt        time.Time    `json:"updatedAt"`
	Finished         bool         `json:"finished"`
	Answered         int          `json:"answered"`
	TotalPoints      int          `json:"totalPoints"`
	EarnedPoints     int          `json:"earnedPoints"`
	NeedsReview      int          `json:"needsReview"`
}

type ResultItem struct {
	PublicItem
	Answer        any      `json:"answer,omitempty"`
	CorrectAnswer any      `json:"correctAnswer,omitempty"`
	Rubric        []string `json:"rubric,omitempty"`
	Explanation   string   `json:"explanation,omitempty"`
	Correct       bool     `json:"correct"`
	NeedsReview   bool     `json:"needsReview"`
	Earned        int      `json:"earned"`
	Feedback      string   `json:"feedback,omitempty"`
	Answered      bool     `json:"answered"`
}

func (p Paper) Public() PublicPaper {
	out := PublicPaper{
		ID: p.ID, ExamID: p.ExamID, CourseID: p.CourseID, CourseTitle: p.CourseTitle,
		Title: p.Title, UnitID: p.UnitID, RequestedMinutes: p.RequestedMinutes,
		CreatedAt: p.CreatedAt, StartedAt: p.StartedAt, FinishedAt: p.FinishedAt, UpdatedAt: p.UpdatedAt,
		Finished: p.FinishedAt != nil, Items: make([]PublicItem, 0, len(p.Items)),
	}
	for _, item := range p.Items {
		out.Items = append(out.Items, PublicItem{
			ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: append([]string(nil), item.Options...),
			ConceptIDs: append([]string(nil), item.ConceptIDs...), Points: item.Points,
		})
		out.TotalPoints += item.Points
	}
	return out
}
