package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/flashcard"
	storage "ai_teacher_board/internal/storage/sqlite"
)

type planItem struct {
	Kind        string `json:"kind"`
	RefID       string `json:"refId,omitempty"`
	CourseID    string `json:"courseId,omitempty"`
	CourseTitle string `json:"courseTitle,omitempty"`
	CourseEmoji string `json:"courseEmoji,omitempty"`
	Title       string `json:"title"`
	Minutes     int    `json:"minutes"`
	LessonID    string `json:"lessonId,omitempty"`
	LessonReady bool   `json:"lessonReady,omitempty"`
	ExpectedDue bool   `json:"due,omitempty"`
}

type planDay struct {
	Date    string     `json:"date"`
	Label   string     `json:"label"`
	Minutes int        `json:"minutes"`
	Items   []planItem `json:"items"`
}

func (s *Service) dashboard(ctx context.Context) (any, error) {
	views, err := s.collectCourseViews(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := s.store.Stats(ctx)
	if err != nil {
		return nil, err
	}
	mastery, err := s.store.ListMastery(ctx)
	if err != nil {
		return nil, err
	}
	mistakes, err := s.store.ListMistakes(ctx, true, 100)
	if err != nil {
		return nil, err
	}
	cards, err := s.store.ListFlashcards(ctx, true)
	if err != nil {
		return nil, err
	}
	profile, err := s.store.GetProfile(ctx)
	if err != nil {
		return nil, err
	}
	requests, err := s.store.ListRequests(ctx, "pending", 50)
	if err != nil {
		return nil, err
	}
	continueLearning := make([]courseView, 0)
	for _, view := range views {
		if view.ActiveSessionID != "" || view.NextLessonTitle != "" {
			continueLearning = append(continueLearning, view)
		}
		if len(continueLearning) >= 6 {
			break
		}
	}
	plan, err := s.buildPlan(views, mistakes, cards, 7)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status": map[string]any{"status": "healthy", "pluginId": PluginID, "version": Version, "databaseSchema": storage.SchemaVersion},
		"stats":  stats, "courses": views, "continueLearning": continueLearning,
		"agenda": plan, "mistakes": mistakes, "mastery": mastery, "dueCards": cards,
		"profile": profile, "pendingRequests": requests,
	}, nil
}

func (s *Service) getPlan(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Days int `json:"days,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	if request.Days <= 0 || request.Days > 31 {
		request.Days = 7
	}
	views, err := s.collectCourseViews(ctx)
	if err != nil {
		return nil, err
	}
	mistakes, err := s.store.ListMistakes(ctx, false, 100)
	if err != nil {
		return nil, err
	}
	cards, err := s.store.ListFlashcards(ctx, true)
	if err != nil {
		return nil, err
	}
	return s.buildPlan(views, mistakes, cards, request.Days)
}

func (s *Service) buildPlan(views []courseView, mistakes []storage.Mistake, cards []flashcard.Card, days int) ([]planDay, error) {
	if days <= 0 || days > 31 {
		days = 7
	}
	now := s.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	result := make([]planDay, 0, days)
	for offset := 0; offset < days; offset++ {
		date := today.AddDate(0, 0, offset)
		result = append(result, planDay{Date: date.Format("2006-01-02"), Label: dayLabel(offset), Items: []planItem{}})
	}
	if len(mistakes) > 0 {
		usable := min(len(mistakes), 5)
		for _, mistake := range mistakes[:usable] {
			result[0].Items = append(result[0].Items, planItem{
				Kind: "review", RefID: mistake.LessonID + ":" + mistake.CheckID,
				CourseTitle: courseTitleForLesson(views, mistake.LessonID),
				Title:       "错题回练 · " + mistake.LessonTitle, Minutes: 5, ExpectedDue: true,
			})
		}
	}
	if len(cards) > 0 {
		result[0].Items = append(result[0].Items, planItem{
			Kind: "flashcards", Title: fmt.Sprintf("复习 %d 张到期闪卡", len(cards)), Minutes: min(20, 2+len(cards)), ExpectedDue: true,
		})
	}
	for _, view := range views {
		if view.NextLessonTitle == "" {
			continue
		}
		entry := planItem{
			Kind: "lesson", RefID: view.NextLessonID, CourseID: view.ID, CourseTitle: view.Title,
			CourseEmoji: view.Emoji, Title: view.NextLessonTitle, Minutes: max(5, minutesForNextLesson(view)),
			LessonID: view.NextLessonID, LessonReady: view.NextLessonReady,
		}
		target := findPlanDay(view.Settings, result, today, entry.Minutes)
		result[target].Items = append(result[target].Items, entry)
	}
	for index := range result {
		total := 0
		for _, item := range result[index].Items {
			total += item.Minutes
		}
		result[index].Minutes = total
	}
	return result, nil
}

func findPlanDay(settings course.Settings, days []planDay, today time.Time, minutes int) int {
	studyDays := settings.StudyDays
	if len(studyDays) == 0 {
		studyDays = []int{1, 2, 3, 4, 5, 6, 0}
	}
	allowed := make(map[int]struct{}, len(studyDays))
	for _, day := range studyDays {
		allowed[day] = struct{}{}
	}
	weekly := settings.WeeklyMinutes
	if weekly <= 0 {
		weekly = 120
	}
	dailyBudget := max(15, weekly/max(1, len(studyDays)))
	for index := range days {
		date := today.AddDate(0, 0, index)
		if _, ok := allowed[int(date.Weekday())]; !ok {
			continue
		}
		if len(days[index].Items) >= 4 {
			continue
		}
		if days[index].Minutes+minutes <= dailyBudget || len(days[index].Items) == 0 {
			return index
		}
	}
	return 0
}

func courseTitleForLesson(views []courseView, lessonID string) string {
	for _, view := range views {
		for _, unit := range view.Units {
			for _, lecture := range unit.Lectures {
				for _, item := range lecture.Lessons {
					if item.LessonID == lessonID {
						return view.Title
					}
				}
			}
		}
	}
	return ""
}

func minutesForNextLesson(view courseView) int {
	for _, unit := range view.Units {
		for _, lecture := range unit.Lectures {
			for _, item := range lecture.Lessons {
				if item.LessonID == view.NextLessonID && item.EstimatedMinutes > 0 {
					return item.EstimatedMinutes
				}
			}
		}
	}
	return 15
}

func dayLabel(offset int) string {
	if offset == 0 {
		return "今天"
	}
	if offset == 1 {
		return "明天"
	}
	return fmt.Sprintf("第 %d 天", offset+1)
}
