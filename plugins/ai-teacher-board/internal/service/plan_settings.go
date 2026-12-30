package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
)

type learnerSettings struct {
	WeeklyMinutes int               `json:"weeklyMinutes"`
	StudyDays     []int             `json:"studyDays"`
	BoardTheme    string            `json:"boardTheme"`
	BoardFont     string            `json:"boardFont"`
	BoardView     string            `json:"boardView"`
	TextSize      string            `json:"textSize"`
	VoiceRate     float64           `json:"voiceRate"`
	VoiceEngine   string            `json:"voiceEngine"`
	AutoPlay      bool              `json:"autoPlay"`
	Captions      bool              `json:"captions"`
	Deadline      string            `json:"deadline"`
	ExamDay       string            `json:"examDay"`
	ExamTitle     string            `json:"examTitle"`
	CheckedItems  map[string]bool   `json:"checkedItems,omitempty"`
	ExamNotes     map[string]string `json:"examNotes,omitempty"`
}

func (s *Service) readLearnerSettings(ctx context.Context) learnerSettings {
	value := defaultSettings()
	raw, _ := s.store.GetDocument(ctx, storage.DocumentSettings)
	if len(raw) > 0 && string(raw) != "{}" {
		_ = json.Unmarshal(raw, &value)
	}
	if len(value.StudyDays) == 0 {
		value.StudyDays = []int{1, 2, 3, 4, 5, 6, 0}
	}
	if value.WeeklyMinutes <= 0 {
		value.WeeklyMinutes = 300
	}
	if value.CheckedItems == nil {
		value.CheckedItems = map[string]bool{}
	}
	if value.ExamNotes == nil {
		value.ExamNotes = map[string]string{}
	}
	return value
}

func defaultSettings() learnerSettings {
	return learnerSettings{WeeklyMinutes: 300, StudyDays: []int{1, 2, 3, 4, 5, 6, 0}, BoardTheme: "auto", BoardFont: "hand", BoardView: "canvas", TextSize: "standard", VoiceRate: 1, VoiceEngine: "browser", AutoPlay: true, Captions: true, CheckedItems: map[string]bool{}, ExamNotes: map[string]string{}}
}

func (s *Service) getSettings(ctx context.Context) (any, error) {
	raw, err := s.store.GetDocument(ctx, storage.DocumentSettings)
	if err != nil {
		return nil, err
	}
	value := defaultSettings()
	if len(raw) > 0 && string(raw) != "{}" {
		_ = json.Unmarshal(raw, &value)
	}
	if len(value.StudyDays) == 0 {
		value.StudyDays = []int{1, 2, 3, 4, 5, 6, 0}
	}
	return map[string]any{"settings": value}, nil
}

func (s *Service) updateSettings(ctx context.Context, raw json.RawMessage) (any, error) {
	var patch map[string]any
	if err := decodeStrict(raw, &patch); err != nil {
		return nil, err
	}
	stored, err := s.store.GetDocument(ctx, storage.DocumentSettings)
	if err != nil {
		return nil, err
	}
	value := defaultSettings()
	if len(stored) > 0 && string(stored) != "{}" {
		_ = json.Unmarshal(stored, &value)
	}
	encoded, _ := json.Marshal(patch)
	_ = json.Unmarshal(encoded, &value)
	if len(value.StudyDays) == 0 {
		value.StudyDays = []int{1, 2, 3, 4, 5, 6, 0}
	}
	if value.WeeklyMinutes < 15 {
		value.WeeklyMinutes = 15
	}
	if value.WeeklyMinutes > 10080 {
		value.WeeklyMinutes = 10080
	}
	if value.BoardTheme != "auto" && value.BoardTheme != "light" && value.BoardTheme != "dark" {
		value.BoardTheme = "auto"
	}
	if value.BoardFont != "standard" && value.BoardFont != "hand" {
		value.BoardFont = "hand"
	}
	if value.BoardView != "canvas" && value.BoardView != "pages" {
		value.BoardView = "canvas"
	}
	if value.TextSize != "large" && value.TextSize != "larger" {
		value.TextSize = "standard"
	}
	if value.VoiceEngine != "off" && value.VoiceEngine != "cloud" {
		value.VoiceEngine = "browser"
	}
	if value.VoiceRate < 0.5 || value.VoiceRate > 2 {
		value.VoiceRate = 1
	}
	if err := s.store.SaveDocument(ctx, value, s.now()); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "settings": value}, nil
}

func (s *Service) savePlan(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		WeeklyMinutes int   `json:"weeklyMinutes"`
		StudyDays     []int `json:"studyDays"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	if request.WeeklyMinutes <= 0 {
		return nil, errors.New("weeklyMinutes is required")
	}
	for _, day := range request.StudyDays {
		if day < 0 || day > 6 {
			return nil, errors.New("studyDays must be between 0 and 6")
		}
	}
	if len(request.StudyDays) == 0 {
		request.StudyDays = []int{1, 2, 3, 4, 5, 6, 0}
	}
	stored, _ := s.store.GetDocument(ctx, storage.DocumentSettings)
	value := defaultSettings()
	if len(stored) > 0 && string(stored) != "{}" {
		_ = json.Unmarshal(stored, &value)
	}
	value.WeeklyMinutes = request.WeeklyMinutes
	value.StudyDays = request.StudyDays
	if err := s.store.SaveDocument(ctx, value, s.now()); err != nil {
		return nil, err
	}
	views, err := s.collectCourseViews(ctx)
	if err != nil {
		return nil, err
	}
	// The plan settings are stored globally; keep existing per-course settings too.
	_ = views
	return map[string]any{"ok": true, "settings": value}, nil
}

func validDay(value string) bool {
	_, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	return err == nil
}

func (s *Service) addPlanExam(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Title    string `json:"title"`
		Day      string `json:"day"`
		CourseID string `json:"courseId,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Title = bounded(strings.TrimSpace(request.Title), 200)
	request.Day = strings.TrimSpace(request.Day)
	if request.Title == "" || !validDay(request.Day) {
		return nil, errors.New("title and day (YYYY-MM-DD) are required")
	}
	if _, err := s.store.CreateExam(ctx, storage.ExamRecord{Title: request.Title, Day: request.Day, CourseID: strings.TrimSpace(request.CourseID)}, s.now()); err != nil {
		return nil, err
	}
	exams, err := s.store.ListExams(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "exams": exams}, nil
}

func (s *Service) removePlanExam(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ID string `json:"id"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.ID = strings.TrimSpace(request.ID)
	if request.ID == "" {
		return nil, errors.New("id is required")
	}
	if err := s.store.DeleteExam(ctx, request.ID); err != nil {
		return nil, err
	}
	exams, err := s.store.ListExams(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "exams": exams}, nil
}

func (s *Service) togglePlanItem(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Key     string `json:"key"`
		Checked bool   `json:"checked"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Key = bounded(strings.TrimSpace(request.Key), 240)
	if request.Key == "" {
		return nil, errors.New("key is required")
	}
	stored, _ := s.store.GetDocument(ctx, storage.DocumentSettings)
	value := defaultSettings()
	if len(stored) > 0 && string(stored) != "{}" {
		_ = json.Unmarshal(stored, &value)
	}
	if value.CheckedItems == nil {
		value.CheckedItems = map[string]bool{}
	}
	if request.Checked {
		value.CheckedItems[request.Key] = true
	} else {
		delete(value.CheckedItems, request.Key)
	}
	if err := s.store.SaveDocument(ctx, value, s.now()); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "checkedItems": value.CheckedItems}, nil
}

func (s *Service) saveExamNotes(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
		Notes  string `json:"notes"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.ExamID = bounded(strings.TrimSpace(request.ExamID), 120)
	request.Notes = bounded(strings.TrimSpace(request.Notes), 8000)
	if request.ExamID == "" {
		return nil, errors.New("examId is required")
	}
	exams, err := s.store.ListExams(ctx)
	if err != nil {
		return nil, err
	}
	found := false
	for _, exam := range exams {
		if exam.ID == request.ExamID {
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("examId does not identify a stored exam")
	}
	value := s.readLearnerSettings(ctx)
	if value.ExamNotes == nil {
		value.ExamNotes = map[string]string{}
	}
	if request.Notes == "" {
		delete(value.ExamNotes, request.ExamID)
	} else {
		value.ExamNotes[request.ExamID] = request.Notes
	}
	if err := s.store.SaveDocument(ctx, value, s.now()); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "examNotes": value.ExamNotes}, nil
}

var _ = course.Settings{}
