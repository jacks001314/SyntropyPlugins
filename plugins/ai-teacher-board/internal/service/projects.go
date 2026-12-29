package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func (s *Service) projectGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CourseID  string `json:"courseId"`
		ProjectID string `json:"projectId,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.ProjectID = strings.TrimSpace(request.ProjectID)
	if request.CourseID == "" {
		return nil, errors.New("courseId is required")
	}
	courseValue, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	var project *course.Project
	for index := range courseValue.Projects {
		if request.ProjectID == "" || courseValue.Projects[index].ID == request.ProjectID {
			project = &courseValue.Projects[index]
			break
		}
	}
	if project == nil {
		return nil, storage.ErrNotFound
	}
	submissions, err := s.store.ListProjectSubmissions(ctx, request.CourseID, project.ID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"project": project, "courseId": request.CourseID, "courseTitle": courseValue.Title, "submissions": submissions, "starterFiles": project.StarterFiles}, nil
}

func (s *Service) projectSubmit(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CourseID  string `json:"courseId"`
		ProjectID string `json:"projectId"`
		Notes     string `json:"notes"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.ProjectID = strings.TrimSpace(request.ProjectID)
	request.Notes = bounded(strings.TrimSpace(request.Notes), 6000)
	if request.CourseID == "" || request.ProjectID == "" {
		return nil, errors.New("courseId and projectId are required")
	}
	if request.Notes == "" {
		return nil, errors.New("请写下项目说明或完成情况")
	}
	courseValue, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	var project *course.Project
	for index := range courseValue.Projects {
		if courseValue.Projects[index].ID == request.ProjectID {
			project = &courseValue.Projects[index]
			break
		}
	}
	if project == nil {
		return nil, storage.ErrNotFound
	}
	review := s.reviewProjectDeterministic(*project, request.Notes)
	submission, err := s.store.CreateProjectSubmission(ctx, storage.ProjectSubmission{
		CourseID: request.CourseID, ProjectID: request.ProjectID, Notes: request.Notes, Review: review,
	}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "submission": submission}, nil
}

// reviewProjectDeterministic keeps project submission usable offline: it records
// the rubric criteria without inventing scores, so a teacher can review them.
func (s *Service) reviewProjectDeterministic(project course.Project, notes string) storage.ProjectReview {
	review := storage.ProjectReview{NeedsReview: true, Summary: "项目提交已保存。请对照里程碑逐项自检，或回课堂让老师复核。"}
	for _, criterion := range project.Rubric {
		review.Max += criterion.Points
		review.Scores = append(review.Scores, storage.ProjectScore{
			CriterionID: criterion.ID, Criterion: criterion.Criterion, Max: criterion.Points, Points: 0,
			Comment: "等待老师对照证据评分。",
		})
	}
	if review.Max == 0 {
		review.Max = 100
	}
	if len(project.Milestones) > 0 {
		review.Strengths = append(review.Strengths, "已保存 "+strconv.Itoa(len(project.Milestones))+" 个里程碑的项目说明")
	} else {
		review.Strengths = append(review.Strengths, "已保存项目说明，可以继续补充证据")
	}
	review.NextSteps = append(review.NextSteps, "对照评分标准补充结果、关键步骤与截图或代码链接")
	if len(strings.TrimSpace(notes)) > 0 {
		review.Summary = "项目提交已保存，当前由老师复核评分。"
	}
	return review
}
