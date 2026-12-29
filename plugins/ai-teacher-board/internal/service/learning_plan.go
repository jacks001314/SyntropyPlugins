package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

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
	settings := s.readLearnerSettings(ctx)
	exams, _ := s.store.ListExams(ctx)
	plan, err := s.buildPlan(views, mistakes, cards, exams, settings, 7)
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
	settings := s.readLearnerSettings(ctx)
	exams, _ := s.store.ListExams(ctx)
	days, err := s.buildPlan(views, mistakes, cards, exams, settings, request.Days)
	if err != nil {
		return nil, err
	}
	return map[string]any{"days": days, "settings": settings, "exams": exams, "checkedItems": settings.CheckedItems}, nil
}

func (s *Service) buildPlan(views []courseView, mistakes []storage.Mistake, cards []flashcard.Card, exams []storage.ExamRecord, settings learnerSettings, days int) ([]planDay, error) {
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
		weekly = 300
	}
	dailyBudget := max(15, weekly/max(1, len(studyDays)))

	// The exam itself is an all-day marker; lessons/reviews are scheduled on study days.
	for _, exam := range exams {
		for index := range result {
			if result[index].Date == exam.Day {
				result[index].Items = append(result[index].Items, planItem{Kind: "exam", RefID: exam.ID, CourseID: exam.CourseID, Title: exam.Title})
				break
			}
		}
	}
	// A linked exam raises the review/lesson priority for its course.
	examPriority := make(map[string]string)
	for _, exam := range exams {
		if exam.CourseID == "" || exam.Day < result[0].Date {
			continue
		}
		if current, ok := examPriority[exam.CourseID]; !ok || exam.Day < current {
			examPriority[exam.CourseID] = exam.Day
		}
	}

	// Reviews (mistakes + due cards) are placed first on eligible days, up to 30% of the day's budget.
	reviewDay := nextStudyDay(result, today, allowed, 0)
	if reviewDay >= 0 && len(mistakes) > 0 {
		reviewBudget := max(5, dailyBudget*3/10)
		used := 0
		for _, mistake := range mistakes {
			if used+5 > reviewBudget && used > 0 {
				break
			}
			result[reviewDay].Items = append(result[reviewDay].Items, planItem{
				Kind: "review", RefID: mistake.LessonID + ":" + mistake.CheckID,
				CourseTitle: courseTitleForLesson(views, mistake.LessonID),
				Title:       "错题回练 · " + mistake.LessonTitle, Minutes: 5, ExpectedDue: true,
			})
			used += 5
			if used >= reviewBudget {
				break
			}
		}
	}
	if reviewDay >= 0 && len(cards) > 0 {
		reviewBudget := max(10, dailyBudget*3/10)
		used := 0
		for _, item := range result[reviewDay].Items {
			if item.Kind == "review" || item.Kind == "flashcards" {
				used += item.Minutes
			}
		}
		cardMinutes := min(20, 2+len(cards))
		if used+cardMinutes <= reviewBudget || used == 0 {
			result[reviewDay].Items = append(result[reviewDay].Items, planItem{
				Kind: "flashcards", Title: fmt.Sprintf("复习 %d 张到期闪卡", len(cards)), Minutes: cardMinutes, ExpectedDue: true,
			})
		}
	}

	// Stay ahead of exams: a course with the nearest exam goes first, then fair rotation.
	ordered := append([]courseView(nil), views...)
	sort.SliceStable(ordered, func(i, j int) bool {
		di, iok := examPriority[ordered[i].ID]
		dj, jok := examPriority[ordered[j].ID]
		if iok != jok {
			return iok
		}
		if iok && di != dj {
			return di < dj
		}
		return false
	})
	for _, view := range ordered {
		if view.NextLessonTitle == "" {
			continue
		}
		entry := planItem{
			Kind: "lesson", RefID: view.NextLessonID + view.ID, CourseID: view.ID, CourseTitle: view.Title,
			CourseEmoji: view.Emoji, Title: view.NextLessonTitle, Minutes: max(5, minutesForNextLesson(view)),
			LessonID: view.NextLessonID, LessonReady: view.NextLessonReady,
		}
		target := nextCapacityDay(result, today, allowed, dailyBudget, entry.Minutes)
		if target < 0 {
			target = reviewDay
		}
		if target >= 0 {
			result[target].Items = append(result[target].Items, entry)
		}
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

func nextStudyDay(days []planDay, today time.Time, allowed map[int]struct{}, fromOffset int) int {
	for index := fromOffset; index < len(days); index++ {
		date := today.AddDate(0, 0, index)
		if _, ok := allowed[int(date.Weekday())]; ok {
			return index
		}
	}
	return -1
}

func nextCapacityDay(days []planDay, today time.Time, allowed map[int]struct{}, dailyBudget, minutes int) int {
	for index := range days {
		date := today.AddDate(0, 0, index)
		if _, ok := allowed[int(date.Weekday())]; !ok {
			continue
		}
		used := 0
		for _, item := range days[index].Items {
			if item.Kind == "lesson" || item.Kind == "review" || item.Kind == "flashcards" {
				used += item.Minutes
			}
		}
		if used+minutes <= dailyBudget {
			return index
		}
	}
	return -1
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
