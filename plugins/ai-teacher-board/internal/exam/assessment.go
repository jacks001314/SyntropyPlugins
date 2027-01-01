package exam

import (
	"encoding/json"
	"time"
)

// Assessment is the standalone exam-system paper. Unlike the lighter mock-paper
// Item, it carries rich media for stems and options, source references and
// optional rubrics, so documents and agent-authored questions render directly.
type Assessment struct {
	ID           string           `json:"id"`
	Title        string           `json:"title"`
	Instructions string           `json:"instructions,omitempty"`
	CourseID     string           `json:"courseId,omitempty"`
	CourseTitle  string           `json:"courseTitle,omitempty"`
	DurationMin  int              `json:"durationMinutes"`
	StartAt      *time.Time       `json:"startAt,omitempty"`
	DeadlineAt   *time.Time       `json:"deadlineAt,omitempty"`
	PassScore    float64          `json:"passScore,omitempty"`
	Status       string           `json:"status"`
	Source       string           `json:"source"`
	Items        []AssessmentItem `json:"items"`
	TotalPoints  float64          `json:"totalPoints"`
	Files        []AssessmentFile `json:"files,omitempty"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
}

type AssessmentItem struct {
	ID          string          `json:"id"`
	Number      int             `json:"number"`
	Kind        string          `json:"kind"`
	Prompt      string          `json:"prompt"`
	SVG         string          `json:"svg,omitempty"`
	Plot        json.RawMessage `json:"plot,omitempty"`
	Options     []string        `json:"options,omitempty"`
	Media       []Media         `json:"media,omitempty"`
	Answer      any             `json:"answer,omitempty"`
	Tolerance   float64         `json:"tolerance,omitempty"`
	Unit        string          `json:"unit,omitempty"`
	Rubric      []string        `json:"rubric,omitempty"`
	Explanation string          `json:"explanation,omitempty"`
	Difficulty  int             `json:"difficulty,omitempty"`
	Points      float64         `json:"points"`
	Source      string          `json:"source,omitempty"`
	Page        int             `json:"page,omitempty"`
}

type Media struct {
	Path    string `json:"path,omitempty"`
	URL     string `json:"url,omitempty"`
	Alt     string `json:"alt,omitempty"`
	Caption string `json:"caption,omitempty"`
}

type AssessmentFile struct {
	Name      string `json:"name"`
	Stored    string `json:"stored,omitempty"`
	Kind      string `json:"kind"`
	SizeBytes int    `json:"sizeBytes"`
	Pages     int    `json:"pages,omitempty"`
	Source    string `json:"source,omitempty"`
	Extracted string `json:"extracted,omitempty"`
	// Layout is the work-directory file produced by the exam page's pdf.js
	// layout transcription (formulas, super/subscripts, original figures).
	// It is what the authoring agent reads for PDF uploads instead of the
	// lossy Go text extraction kept in Extracted.
	Layout  string `json:"layout,omitempty"`
	Warning string `json:"warning,omitempty"`
}

type AssessmentAttempt struct {
	ID            string                     `json:"id"`
	ExamID        string                     `json:"examId"`
	Status        string                     `json:"status"`
	StartedAt     *time.Time                 `json:"startedAt,omitempty"`
	SubmittedAt   *time.Time                 `json:"submittedAt,omitempty"`
	GradedAt      *time.Time                 `json:"gradedAt,omitempty"`
	DeadlineAt    *time.Time                 `json:"deadlineAt,omitempty"`
	Answers       map[string]any             `json:"answers"`
	Grades        map[string]AssessmentGrade `json:"grades,omitempty"`
	Score         float64                    `json:"score,omitempty"`
	MaxScore      float64                    `json:"maxScore,omitempty"`
	Feedback      string                     `json:"feedback,omitempty"`
	GradedBy      string                     `json:"gradedBy,omitempty"`
	Error         string                     `json:"error,omitempty"`
	AutoSubmitted bool                       `json:"autoSubmitted,omitempty"`
	UpdatedAt     time.Time                  `json:"updatedAt"`
}

type AssessmentGrade struct {
	ItemID      string   `json:"itemId"`
	Points      float64  `json:"points"`
	Max         float64  `json:"max"`
	Correct     bool     `json:"correct"`
	Partial     bool     `json:"partial"`
	Feedback    string   `json:"feedback,omitempty"`
	Reference   string   `json:"reference,omitempty"`
	KeyPoints   []string `json:"keyPoints,omitempty"`
	NeedsReview bool     `json:"needsReview,omitempty"`
	GradedBy    string   `json:"gradedBy,omitempty"`
}

// AssessmentSummary is what the exam list renders without loading every item.
type AssessmentSummary struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	CourseID        string     `json:"courseId,omitempty"`
	CourseTitle     string     `json:"courseTitle,omitempty"`
	DurationMinutes int        `json:"durationMinutes"`
	StartAt         *time.Time `json:"startAt,omitempty"`
	DeadlineAt      *time.Time `json:"deadlineAt,omitempty"`
	PassScore       float64    `json:"passScore,omitempty"`
	Status          string     `json:"status"`
	Source          string     `json:"source"`
	QuestionCount   int        `json:"questionCount"`
	TotalPoints     float64    `json:"totalPoints"`
	AttemptStatus   string     `json:"attemptStatus,omitempty"`
	Score           float64    `json:"score,omitempty"`
	MaxScore        float64    `json:"maxScore,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}
