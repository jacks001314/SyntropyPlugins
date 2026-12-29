// Package workbench contains cross-screen learner state and agent handoff requests.
package workbench

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type Profile struct {
	DisplayName string    `json:"displayName,omitempty"`
	Goals       []string  `json:"goals,omitempty"`
	Strengths   []string  `json:"strengths,omitempty"`
	Weaknesses  []string  `json:"weaknesses,omitempty"`
	Preferences []string  `json:"preferences,omitempty"`
	Notes       string    `json:"notes,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt,omitempty"`
}

func (p *Profile) Normalize() {
	p.DisplayName = clean(p.DisplayName, 120)
	p.Goals = cleanList(p.Goals, 24, 600)
	p.Strengths = cleanList(p.Strengths, 24, 600)
	p.Weaknesses = cleanList(p.Weaknesses, 24, 600)
	p.Preferences = cleanList(p.Preferences, 24, 600)
	p.Notes = clean(p.Notes, 8000)
}

// ChatMessage is one persisted turn of the plugin-owned teacher conversation.
// It never flows through task or desktop conversation storage.
type ChatMessage struct {
	ID        string    `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
}

type Request struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Status    string         `json:"status"`
	CourseID  string         `json:"courseId,omitempty"`
	LessonID  string         `json:"lessonId,omitempty"`
	SessionID string         `json:"sessionId,omitempty"`
	StepID    string         `json:"stepId,omitempty"`
	CheckID   string         `json:"checkId,omitempty"`
	Prompt    string         `json:"prompt,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
	Response  string         `json:"response,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

func (r *Request) Normalize() error {
	r.Kind = strings.ToLower(clean(r.Kind, 32))
	switch r.Kind {
	case "intake", "question", "reexplain", "correction", "check_item", "practice", "project", "sheet":
	default:
		return fmt.Errorf("unsupported request kind %q", r.Kind)
	}
	r.Status = strings.ToLower(clean(r.Status, 32))
	if r.Status == "" {
		r.Status = "pending"
	}
	switch r.Status {
	case "pending", "in_progress", "completed", "dismissed":
	default:
		return fmt.Errorf("unsupported request status %q", r.Status)
	}
	r.CourseID = clean(r.CourseID, 120)
	r.LessonID = clean(r.LessonID, 120)
	r.SessionID = clean(r.SessionID, 120)
	r.StepID = clean(r.StepID, 120)
	r.CheckID = clean(r.CheckID, 120)
	r.Prompt = clean(r.Prompt, 8000)
	if (r.Kind == "question" || r.Kind == "correction" || r.Kind == "check_item") && r.Prompt == "" {
		return errors.New("request prompt is required")
	}
	if r.Payload == nil {
		r.Payload = map[string]any{}
	}
	return nil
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
