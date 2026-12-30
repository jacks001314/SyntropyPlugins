package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
)

type lessonView struct {
	course.OutlineLesson
	Status            string    `json:"status"`
	Available         bool      `json:"available"`
	TotalSteps        int       `json:"totalSteps"`
	TotalChecks       int       `json:"totalChecks"`
	CompletedSessions int       `json:"completedSessions"`
	ActiveSessionID   string    `json:"activeSessionId,omitempty"`
	LastStudiedAt     time.Time `json:"lastStudiedAt,omitempty"`
}

type lectureView struct {
	ID      string       `json:"id"`
	Title   string       `json:"title"`
	Summary string       `json:"summary,omitempty"`
	Lessons []lessonView `json:"lessons"`
}

type unitView struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Summary    string        `json:"summary,omitempty"`
	Objectives []string      `json:"objectives,omitempty"`
	Lectures   []lectureView `json:"lectures"`
}

type viewProject struct {
	course.Project
	UnitTitle string `json:"unitTitle,omitempty"`
	Ready     bool   `json:"ready"`
}

type courseView struct {
	ID               string                `json:"id"`
	Title            string                `json:"title"`
	Subtitle         string                `json:"subtitle,omitempty"`
	Emoji            string                `json:"emoji,omitempty"`
	Summary          string                `json:"summary,omitempty"`
	Goal             string                `json:"goal,omitempty"`
	Language         string                `json:"language,omitempty"`
	Level            string                `json:"level,omitempty"`
	Status           string                `json:"status"`
	Settings         course.Settings       `json:"settings"`
	Units            []unitView            `json:"units"`
	Skeleton         []course.SkeletonUnit `json:"skeleton,omitempty"`
	ExpandedUnits    int                   `json:"expandedUnits"`
	PlannedUnits     int                   `json:"plannedUnits"`
	Materials        []course.Material     `json:"materials"`
	Projects         []viewProject         `json:"projects,omitempty"`
	Intake           *course.Intake        `json:"intake,omitempty"`
	Sheets           []course.CheatSheet   `json:"sheets,omitempty"`
	TotalLessons     int                   `json:"totalLessons"`
	CompletedLessons int                   `json:"completedLessons"`
	TotalMinutes     int                   `json:"totalMinutes"`
	ProgressPercent  int                   `json:"progressPercent"`
	NextLessonID     string                `json:"nextLessonId,omitempty"`
	NextLessonTitle  string                `json:"nextLessonTitle,omitempty"`
	NextLessonReady  bool                  `json:"nextLessonReady"`
	ActiveLessonID   string                `json:"activeLessonId,omitempty"`
	ActiveSessionID  string                `json:"activeSessionId,omitempty"`
	Source           string                `json:"source"`
	CreatedAt        time.Time             `json:"createdAt,omitempty"`
	UpdatedAt        time.Time             `json:"updatedAt,omitempty"`
	LastStudiedAt    time.Time             `json:"lastStudiedAt,omitempty"`
}

func (s *Service) createCourse(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		IdempotencyKey string        `json:"idempotencyKey,omitempty"`
		Course         course.Course `json:"course"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	value := request.Course
	if value.Status == "" {
		value.Status = "intake"
	}
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	value.ID = ""
	value.CreatedAt = time.Time{}
	value.UpdatedAt = time.Time{}
	value.ConfirmedAt = time.Time{}
	if value.Status == "ready" {
		value.ConfirmedAt = s.now()
	}
	requestHash := hashRequest(value)
	id, err := s.newID("crs")
	if err != nil {
		return nil, err
	}
	now := s.now()
	value.ID = id
	value.CreatedAt = now
	value.UpdatedAt = now
	return s.store.CreateCourse(ctx, value, s.idempotencyKey("course", request.IdempotencyKey), requestHash)
}

func (s *Service) updateCourse(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Course course.Course `json:"course"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	value := request.Course
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	if value.ID == "" {
		return nil, errors.New("course.id is required")
	}
	existing, err := s.store.GetCourse(ctx, value.ID)
	if err != nil {
		return nil, err
	}
	if value.Status == "ready" && existing.ConfirmedAt.IsZero() {
		value.ConfirmedAt = s.now()
	} else {
		value.ConfirmedAt = existing.ConfirmedAt
	}
	// A client can only submit outlines with explicit lesson links, and those
	// cannot point to lessons belonging to a different user/topic. On a new
	// confirmation, start that revised outline clean while historical lessons
	// remain in storage. Later edits to a ready course keep its links intact.
	if value.Status == "ready" && existing.Status != "ready" {
		for ui := range value.Units {
			for li := range value.Units[ui].Lectures {
				for oi := range value.Units[ui].Lectures[li].Lessons {
					item := &value.Units[ui].Lectures[li].Lessons[oi]
					item.LessonID = ""
				}
			}
		}
	}
	value.CreatedAt = existing.CreatedAt
	value.Intake = mergeIntake(existing.Intake, value.Intake)
	value.Sheets = mergeSheets(existing.Sheets, value.Sheets)
	if _, err := s.store.UpdateCourse(ctx, value, s.now()); err != nil {
		return nil, err
	}
	if value.Status == "ready" {
		_ = s.store.DeleteBlueprintProposal(ctx, value.ID)
	}
	return s.courseViewByID(ctx, value.ID)
}

func (s *Service) getCourse(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CourseID string `json:"courseId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	if request.CourseID == "" {
		return nil, errors.New("courseId is required")
	}
	return s.courseViewByID(ctx, request.CourseID)
}

func (s *Service) listCourses(ctx context.Context) (any, error) {
	views, err := s.collectCourseViews(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"courses": views}, nil
}

func (s *Service) validateLessonCourseLink(ctx context.Context, value lesson.Lesson) error {
	if value.CourseID == "" {
		if value.UnitID != "" || value.LectureID != "" || value.OutlineLessonID != "" {
			return errors.New("courseId is required when a lesson references a course outline")
		}
		return nil
	}
	courseValue, err := s.store.GetCourse(ctx, value.CourseID)
	if err != nil {
		return fmt.Errorf("courseId does not identify a stored course: %w", err)
	}
	if value.OutlineLessonID == "" {
		return nil
	}
	for _, unit := range courseValue.Units {
		if value.UnitID != "" && unit.ID != value.UnitID {
			continue
		}
		for _, lecture := range unit.Lectures {
			if value.LectureID != "" && lecture.ID != value.LectureID {
				continue
			}
			for _, outline := range lecture.Lessons {
				if outline.ID == value.OutlineLessonID {
					return nil
				}
			}
		}
	}
	return fmt.Errorf(
		"outlineLessonId %q is not part of course %q with unitId %q and lectureId %q",
		value.OutlineLessonID, value.CourseID, value.UnitID, value.LectureID,
	)
}

func (s *Service) courseViewByID(ctx context.Context, id string) (courseView, error) {
	views, err := s.collectCourseViews(ctx)
	if err != nil {
		return courseView{}, err
	}
	for _, view := range views {
		if view.ID == id {
			return view, nil
		}
	}
	return courseView{}, storage.ErrNotFound
}

func (s *Service) collectCourseViews(ctx context.Context) ([]courseView, error) {
	courses, err := s.store.ListCourses(ctx)
	if err != nil {
		return nil, err
	}
	lessons, err := s.store.ListLessons(ctx, "")
	if err != nil {
		return nil, err
	}
	byID := make(map[string]storage.LessonSummary, len(lessons))
	byOutline := make(map[string]storage.LessonSummary)
	knownCourse := make(map[string]struct{}, len(courses))
	for _, item := range lessons {
		byID[item.ID] = item
		if item.OutlineLessonID != "" {
			byOutline[item.OutlineLessonID] = item
		}
	}
	views := make([]courseView, 0, len(courses)+1)
	for _, item := range courses {
		knownCourse[item.ID] = struct{}{}
		views = append(views, buildStoredCourseView(item, byOutline, byID))
	}
	legacy := make(map[string][]storage.LessonSummary)
	for _, item := range lessons {
		if _, stored := knownCourse[item.CourseID]; stored && item.OutlineLessonID != "" {
			continue
		}
		title := strings.TrimSpace(item.CourseTitle)
		if title == "" {
			title = "个人课堂"
		}
		legacy[title] = append(legacy[title], item)
	}
	for title, items := range legacy {
		views = append(views, buildLegacyCourseView(title, items))
	}
	sort.SliceStable(views, func(i, j int) bool {
		left, right := views[i], views[j]
		if !left.LastStudiedAt.Equal(right.LastStudiedAt) {
			return left.LastStudiedAt.After(right.LastStudiedAt)
		}
		if !left.UpdatedAt.Equal(right.UpdatedAt) {
			return left.UpdatedAt.After(right.UpdatedAt)
		}
		return strings.ToLower(left.Title) < strings.ToLower(right.Title)
	})
	return views, nil
}

func buildStoredCourseView(value course.Course, byOutline map[string]storage.LessonSummary, byID map[string]storage.LessonSummary) courseView {
	view := courseView{
		ID: value.ID, Title: value.Title, Subtitle: value.Subtitle, Emoji: value.Emoji,
		Summary: value.Summary, Goal: value.Goal, Language: value.Language, Level: value.Level,
		Status: value.Status, Settings: value.Settings, Materials: value.Materials,
		Skeleton: append([]course.SkeletonUnit(nil), value.Skeleton...), ExpandedUnits: len(value.Units), PlannedUnits: len(value.Skeleton),
		Source: "course", CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
		Units: make([]unitView, 0, len(value.Units)), Intake: value.Intake, Sheets: value.Sheets,
		Projects: make([]viewProject, 0, len(value.Projects)),
	}
	unitTitles := make(map[string]string, len(value.Units))
	for _, unit := range value.Units {
		unitTitles[unit.ID] = unit.Title
	}
	for _, project := range value.Projects {
		view.Projects = append(view.Projects, viewProject{Project: project, UnitTitle: unitTitles[project.UnitID], Ready: len(project.Milestones) > 0 && len(project.Rubric) > 0})
	}
	if view.Units == nil {
		view.Units = []unitView{}
	}
	if view.Sheets == nil {
		view.Sheets = []course.CheatSheet{}
	}
	if view.Projects == nil {
		view.Projects = []viewProject{}
	}
	if view.Status == "intake" {
		return view
	}
	linked := make(map[string]struct{})
	for _, unit := range value.Units {
		unitOut := unitView{ID: unit.ID, Title: unit.Title, Summary: unit.Summary, Objectives: unit.Objectives, Lectures: make([]lectureView, 0, len(unit.Lectures))}
		for _, lecture := range unit.Lectures {
			lectureOut := lectureView{ID: lecture.ID, Title: lecture.Title, Summary: lecture.Summary, Lessons: make([]lessonView, 0, len(lecture.Lessons))}
			for _, outline := range lecture.Lessons {
				item := outline
				summary, found := byOutline[item.ID]
				if !found && item.LessonID != "" {
					summary, found = byID[item.LessonID]
				}
				if found && item.LessonID != "" && item.LessonID == summary.ID && summary.OutlineLessonID == item.ID {
					linked[summary.ID] = struct{}{}
				} else {
					found = false
				}
				entry := lessonView{OutlineLesson: item}
				entry.Status = lessonStatus(found, summary)
				entry.Available = found
				if found {
					entry.TotalSteps = summary.TotalSteps
					entry.TotalChecks = summary.TotalChecks
					entry.CompletedSessions = summary.CompletedSessions
					entry.ActiveSessionID = summary.ActiveSessionID
					entry.LastStudiedAt = summary.LastStudiedAt
					if entry.EstimatedMinutes == 0 {
						entry.EstimatedMinutes = estimateMinutes(summary)
					}
					if summary.LastStudiedAt.After(view.LastStudiedAt) {
						view.LastStudiedAt = summary.LastStudiedAt
					}
				}
				view.TotalLessons += 1
				view.TotalMinutes += minutesForLesson(entry)
				if entry.Status == "completed" {
					view.CompletedLessons += 1
				}
				if value.Status == "ready" && view.NextLessonTitle == "" && entry.Status != "completed" {
					view.NextLessonID = entry.LessonID
					view.NextLessonTitle = entry.Title
					view.NextLessonReady = entry.Available
				}
				if entry.ActiveSessionID != "" && view.ActiveSessionID == "" {
					view.ActiveSessionID = entry.ActiveSessionID
					view.ActiveLessonID = entry.LessonID
				}
				lectureOut.Lessons = append(lectureOut.Lessons, entry)
			}
			unitOut.Lectures = append(unitOut.Lectures, lectureOut)
		}
		view.Units = append(view.Units, unitOut)
	}
	for _, item := range byID {
		if item.CourseID != value.ID {
			continue
		}
		// Do not resurface a superseded generated lesson after a blueprint revision.
		if item.OutlineLessonID != "" {
			continue
		}
		if _, already := linked[item.ID]; already {
			continue
		}
		entry := lessonView{
			OutlineLesson: course.OutlineLesson{
				ID: item.ID, Title: item.Title, Summary: item.Summary,
				EstimatedMinutes: estimateMinutes(item), LessonID: item.ID,
			},
			Status: lessonStatus(true, item), Available: true, TotalSteps: item.TotalSteps,
			TotalChecks: item.TotalChecks, CompletedSessions: item.CompletedSessions,
			ActiveSessionID: item.ActiveSessionID, LastStudiedAt: item.LastStudiedAt,
		}
		if entry.EstimatedMinutes == 0 {
			entry.EstimatedMinutes = 15
		}
		view.Units = append(view.Units, unitView{
			ID: "unt-more", Title: "其他课堂",
			Lectures: []lectureView{{ID: "lec-more", Title: "其他课堂", Lessons: []lessonView{entry}}},
		})
		view.TotalLessons += 1
		view.TotalMinutes += entry.EstimatedMinutes
		if entry.Status == "completed" {
			view.CompletedLessons += 1
		}
		if value.Status == "ready" && view.NextLessonTitle == "" && entry.Status != "completed" {
			view.NextLessonID = entry.LessonID
			view.NextLessonTitle = entry.Title
			view.NextLessonReady = true
		}
		if entry.LastStudiedAt.After(view.LastStudiedAt) {
			view.LastStudiedAt = entry.LastStudiedAt
		}
	}
	if view.Status == "skeleton" && len(value.Units) == 0 {
		// Before expansion there are no concrete outline lessons yet; expose the
		// planned skeleton lesson count so cards and course headers stay useful.
		view.TotalLessons = value.TotalLessons()
	}
	view.ProgressPercent = percent(view.CompletedLessons, view.TotalLessons)
	if view.Materials == nil {
		view.Materials = []course.Material{}
	}
	return view
}

func buildLegacyCourseView(title string, items []storage.LessonSummary) courseView {
	view := courseView{
		ID: stableID("legacy", strings.ToLower(title)), Title: title, Status: "ready",
		Settings: course.Settings{Timeline: "balanced", Size: "auto", WeeklyMinutes: 120, StudyDays: []int{1, 2, 3, 4, 5, 6, 0}},
		Units:    []unitView{}, Materials: []course.Material{}, Source: "legacy",
	}
	units := make(map[string]*unitView)
	order := make([]string, 0)
	for _, summary := range items {
		unitTitle := strings.TrimSpace(summary.UnitTitle)
		if unitTitle == "" {
			unitTitle = "课堂内容"
		}
		unit := units[unitTitle]
		if unit == nil {
			unit = &unitView{ID: stableID("unt", title+"\x00"+unitTitle), Title: unitTitle, Lectures: []lectureView{}}
			units[unitTitle] = unit
			order = append(order, unitTitle)
		}
		entry := lessonView{
			OutlineLesson: course.OutlineLesson{
				ID: stableID("ol", summary.ID), Title: summary.Title, Summary: summary.Summary,
				EstimatedMinutes: estimateMinutes(summary), Kind: summary.Kind, LessonID: summary.ID,
			},
			Status: lessonStatus(true, summary), Available: true, TotalSteps: summary.TotalSteps,
			TotalChecks: summary.TotalChecks, CompletedSessions: summary.CompletedSessions,
			ActiveSessionID: summary.ActiveSessionID, LastStudiedAt: summary.LastStudiedAt,
		}
		if entry.EstimatedMinutes == 0 {
			entry.EstimatedMinutes = 15
		}
		if len(unit.Lectures) == 0 {
			unit.Lectures = append(unit.Lectures, lectureView{ID: stableID("lec", title+"\x00"+unitTitle), Title: unitTitle, Lessons: []lessonView{}})
		}
		unit.Lectures[0].Lessons = append(unit.Lectures[0].Lessons, entry)
		view.TotalLessons += 1
		view.TotalMinutes += entry.EstimatedMinutes
		if entry.Status == "completed" {
			view.CompletedLessons += 1
		}
		if view.NextLessonTitle == "" && entry.Status != "completed" {
			view.NextLessonID = summary.ID
			view.NextLessonTitle = summary.Title
			view.NextLessonReady = true
		}
		if summary.ActiveSessionID != "" && view.ActiveSessionID == "" {
			view.ActiveSessionID = summary.ActiveSessionID
			view.ActiveLessonID = summary.ID
		}
		if summary.LastStudiedAt.After(view.LastStudiedAt) {
			view.LastStudiedAt = summary.LastStudiedAt
		}
		if summary.UpdatedAt.After(view.UpdatedAt) {
			view.UpdatedAt = summary.UpdatedAt
		}
	}
	for _, unitTitle := range order {
		view.Units = append(view.Units, *units[unitTitle])
	}
	view.ProgressPercent = percent(view.CompletedLessons, view.TotalLessons)
	return view
}

func lessonStatus(found bool, summary storage.LessonSummary) string {
	if !found {
		return "new"
	}
	if summary.ActiveSessionID != "" {
		return "learning"
	}
	if summary.CompletedSessions > 0 {
		return "completed"
	}
	return "new"
}

func estimateMinutes(summary storage.LessonSummary) int {
	if summary.EstimatedMinutes > 0 {
		return summary.EstimatedMinutes
	}
	if summary.TotalSteps > 0 {
		return max(5, min(60, summary.TotalSteps*3))
	}
	return 0
}

func minutesForLesson(item lessonView) int {
	if item.EstimatedMinutes > 0 {
		return item.EstimatedMinutes
	}
	return 15
}

func percent(completed, total int) int {
	if total <= 0 {
		return 0
	}
	value := (completed*100 + total/2) / total
	return min(100, max(0, value))
}

func stableID(prefix, source string) string {
	sum := sha256.Sum256([]byte(source))
	return prefix + "-" + hex.EncodeToString(sum[:8])
}

func mergeIntake(existing, incoming *course.Intake) *course.Intake {
	if incoming != nil {
		return incoming
	}
	return existing
}

func mergeSheets(existing, incoming []course.CheatSheet) []course.CheatSheet {
	if len(incoming) == 0 {
		return existing
	}
	byID := make(map[string]course.CheatSheet, len(existing)+len(incoming))
	for _, sheet := range existing {
		byID[sheet.ID] = sheet
	}
	for _, sheet := range incoming {
		byID[sheet.ID] = sheet
	}
	merged := make([]course.CheatSheet, 0, len(byID))
	for _, sheet := range existing {
		merged = append(merged, byID[sheet.ID])
		delete(byID, sheet.ID)
	}
	for _, sheet := range incoming {
		if retained, ok := byID[sheet.ID]; ok {
			merged = append(merged, retained)
			delete(byID, sheet.ID)
		}
	}
	return merged
}
