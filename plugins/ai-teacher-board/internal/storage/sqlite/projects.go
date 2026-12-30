package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type ProjectScore struct {
	CriterionID string `json:"criterionId"`
	Criterion   string `json:"criterion"`
	Max         int    `json:"max"`
	Points      int    `json:"points"`
	Comment     string `json:"comment,omitempty"`
}

type ProjectReview struct {
	Total       int            `json:"total"`
	Max         int            `json:"max"`
	Summary     string         `json:"summary,omitempty"`
	Scores      []ProjectScore `json:"scores"`
	Strengths   []string       `json:"strengths,omitempty"`
	NextSteps   []string       `json:"nextSteps,omitempty"`
	NeedsReview bool           `json:"needsReview,omitempty"`
}

type ProjectSubmission struct {
	ID        string        `json:"id"`
	CourseID  string        `json:"courseId"`
	ProjectID string        `json:"projectId"`
	Notes     string        `json:"notes"`
	Review    ProjectReview `json:"review"`
	CreatedAt time.Time     `json:"createdAt"`
}

func (s *Store) CreateProjectSubmission(ctx context.Context, value ProjectSubmission, now time.Time) (ProjectSubmission, error) {
	id, err := newRecordID("sub")
	if err != nil {
		return ProjectSubmission{}, err
	}
	value.ID = id
	value.CreatedAt = now
	if value.Review.Scores == nil {
		value.Review.Scores = []ProjectScore{}
	}
	encoded, err := json.Marshal(value.Review)
	if err != nil {
		return ProjectSubmission{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO project_submissions(id,course_id,project_id,notes,review_json,created_at_ns) VALUES(?,?,?,?,?,?)`,
		value.ID, value.CourseID, value.ProjectID, value.Notes, encoded, now.UnixNano())
	if err != nil {
		return ProjectSubmission{}, err
	}
	return value, nil
}

func (s *Store) ListProjectSubmissions(ctx context.Context, courseID, projectID string) ([]ProjectSubmission, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,course_id,project_id,notes,review_json,created_at_ns FROM project_submissions WHERE course_id=? AND project_id=? ORDER BY created_at_ns DESC,id`, courseID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]ProjectSubmission, 0)
	for rows.Next() {
		var value ProjectSubmission
		var encoded []byte
		var created int64
		if err := rows.Scan(&value.ID, &value.CourseID, &value.ProjectID, &value.Notes, &encoded, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(encoded, &value.Review); err != nil {
			return nil, err
		}
		if value.Review.Scores == nil {
			value.Review.Scores = []ProjectScore{}
		}
		value.CreatedAt = unixTime(created)
		result = append(result, value)
	}
	return result, rows.Err()
}

var _ = sql.ErrNoRows
