package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/practice"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func (s *Service) createPracticeSet(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		IdempotencyKey string       `json:"idempotencyKey,omitempty"`
		Practice       practice.Set `json:"practice"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	value := request.Practice
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	value.ID = ""
	value.CreatedAt = time.Time{}
	value.UpdatedAt = time.Time{}
	requestHash := hashRequest(value)
	id, err := s.newID("prs")
	if err != nil {
		return nil, err
	}
	now := s.now()
	value.ID = id
	value.CreatedAt = now
	value.UpdatedAt = now
	created, err := s.store.CreatePracticeSet(ctx, value, s.idempotencyKey("practice", request.IdempotencyKey), requestHash)
	if err != nil {
		return nil, err
	}
	return created.Public(), nil
}

func (s *Service) listPracticeSets(ctx context.Context) (any, error) {
	sets, err := s.store.ListPracticeSets(ctx)
	if err != nil {
		return nil, err
	}
	attempts, err := s.store.ListPracticeAttempts(ctx, "")
	if err != nil {
		return nil, err
	}
	return map[string]any{"sets": practiceSetViews(sets, attempts)}, nil
}

func (s *Service) startPracticeSet(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		SetID string `json:"setId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.SetID = strings.TrimSpace(request.SetID)
	if request.SetID == "" {
		return nil, errors.New("setId is required")
	}
	set, err := s.store.GetPracticeSet(ctx, request.SetID)
	if err != nil {
		return nil, err
	}
	attempts, err := s.store.ListPracticeAttempts(ctx, request.SetID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"set": set.Public(), "attempts": attempts}, nil
}

func (s *Service) listPracticeAttempts(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		SetID       string `json:"setId,omitempty"`
		NeedsReview *bool  `json:"needsReview,omitempty"`
		Limit       int    `json:"limit,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	request.SetID = strings.TrimSpace(request.SetID)
	if request.Limit <= 0 || request.Limit > 200 {
		request.Limit = 100
	}
	attempts, err := s.store.ListPracticeAttempts(ctx, request.SetID)
	if err != nil {
		return nil, err
	}
	result := make([]practice.Attempt, 0, min(len(attempts), request.Limit))
	for index := len(attempts) - 1; index >= 0 && len(result) < request.Limit; index-- {
		attempt := attempts[index]
		if request.NeedsReview != nil && attempt.NeedsReview != *request.NeedsReview {
			continue
		}
		result = append(result, attempt)
	}
	return map[string]any{"attempts": result, "count": len(result)}, nil
}

type practiceAnswerRequest struct {
	SetID      string `json:"setId"`
	ItemID     string `json:"itemId"`
	Answer     any    `json:"answer"`
	AnswerKey  string `json:"answerKey,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	HintsUsed  int    `json:"hintsUsed,omitempty"`
}

func (s *Service) answerPractice(ctx context.Context, raw json.RawMessage) (any, error) {
	var request practiceAnswerRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.SetID = strings.TrimSpace(request.SetID)
	request.ItemID = strings.TrimSpace(request.ItemID)
	if request.SetID == "" || request.ItemID == "" {
		return nil, errors.New("setId and itemId are required")
	}
	set, err := s.store.GetPracticeSet(ctx, request.SetID)
	if err != nil {
		return nil, err
	}
	item, found := findPracticeItem(set, request.ItemID)
	if !found {
		return nil, storage.ErrNotFound
	}
	check := item.Check()
	grade := lesson.Grade(check, request.Answer)
	lessonID, lessonValue, lessonErr := s.practiceLesson(ctx, set)
	if lessonErr != nil && !errors.Is(lessonErr, storage.ErrNotFound) {
		return nil, lessonErr
	}
	attempt, err := s.store.SavePracticeAttempt(ctx, storage.PracticeAttemptInput{
		SetID: set.ID, LessonID: lessonID, Item: item, AnswerKey: s.idempotencyKey("practice-answer", request.AnswerKey),
		Value: request.Answer, Confidence: practice.NormalizeConfidence(request.Confidence),
		HintsUsed: max(0, request.HintsUsed), Correct: grade.Correct, NeedsReview: grade.NeedsReview,
		Feedback: grade.Feedback, Concepts: practiceConceptEvidence(check.ConceptIDs, lessonValue), Now: s.now(),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"attempt": attempt, "set": set.Public(), "explanation": item.Explanation}, nil
}

func (s *Service) reviewPractice(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		AttemptID string `json:"attemptId"`
		Correct   bool   `json:"correct"`
		Feedback  string `json:"feedback,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.AttemptID = strings.TrimSpace(request.AttemptID)
	if request.AttemptID == "" {
		return nil, errors.New("attemptId is required")
	}
	attempt, err := s.store.GetPracticeAttempt(ctx, request.AttemptID)
	if err != nil {
		return nil, err
	}
	set, err := s.store.GetPracticeSet(ctx, attempt.SetID)
	if err != nil {
		return nil, err
	}
	item, found := findPracticeItem(set, attempt.ItemID)
	if !found {
		return nil, storage.ErrNotFound
	}
	_, lessonValue, lessonErr := s.practiceLesson(ctx, set)
	if lessonErr != nil && !errors.Is(lessonErr, storage.ErrNotFound) {
		return nil, lessonErr
	}
	feedback := bounded(strings.TrimSpace(request.Feedback), 3000)
	if feedback == "" {
		feedback = "答案已由老师复核。"
	}
	updated, err := s.store.ReviewPracticeAttempt(ctx, attempt.ID, request.Correct, feedback, item.Prompt,
		practiceConceptEvidence(item.ConceptIDs, lessonValue), s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"attempt": updated}, nil
}

// practiceLesson resolves the persisted lesson a practice set belongs to.
// Sets made from an outline carry the outline id until a lesson is prepared;
// evidence tables join lessons(id), so resolve the link before recording it.
func (s *Service) practiceLesson(ctx context.Context, set practice.Set) (string, lesson.Lesson, error) {
	if strings.TrimSpace(set.LessonID) == "" {
		return "", lesson.Lesson{}, nil
	}
	value, err := s.store.GetLesson(ctx, set.LessonID)
	if err == nil {
		return set.LessonID, value, nil
	}
	if !errors.Is(err, storage.ErrNotFound) {
		return "", lesson.Lesson{}, err
	}
	// The set may refer to an outline lesson that has not been prepared yet, or
	// to a lesson that has since been linked. Resolve the outline to the real
	// lesson when possible; otherwise keep the set usable as standalone
	// practice (mastery evidence is still recorded, but mistakes cannot join a
	// lesson row that does not exist).
	if strings.TrimSpace(set.CourseID) != "" {
		if courseValue, getErr := s.store.GetCourse(ctx, set.CourseID); getErr == nil {
			for ui := range courseValue.Units {
				for li := range courseValue.Units[ui].Lectures {
					for _, entry := range courseValue.Units[ui].Lectures[li].Lessons {
						if entry.ID != set.LessonID {
							continue
						}
						if strings.TrimSpace(entry.LessonID) == "" {
							return "", lesson.Lesson{}, nil
						}
						linked, linkErr := s.store.GetLesson(ctx, entry.LessonID)
						if linkErr != nil {
							return "", lesson.Lesson{}, linkErr
						}
						return entry.LessonID, linked, nil
					}
				}
			}
		}
	}
	return "", lesson.Lesson{}, nil
}

func practiceSetViews(sets []practice.Set, attempts []practice.Attempt) []map[string]any {
	bySet := make(map[string][]practice.Attempt)
	for _, attempt := range attempts {
		bySet[attempt.SetID] = append(bySet[attempt.SetID], attempt)
	}
	result := make([]map[string]any, 0, len(sets))
	for _, set := range sets {
		items := bySet[set.ID]
		correct := 0
		review := 0
		answered := make(map[string]struct{})
		var last time.Time
		for _, item := range items {
			answered[item.ItemID] = struct{}{}
			if item.Correct && !item.NeedsReview {
				correct += 1
			}
			if item.NeedsReview {
				review += 1
			}
			if item.CreatedAt.After(last) {
				last = item.CreatedAt
			}
		}
		result = append(result, map[string]any{
			"set": set.Public(), "attempted": len(answered), "correct": correct,
			"needsReview": review, "lastAttemptAt": last,
		})
	}
	return result
}

func findPracticeItem(set practice.Set, id string) (practice.Item, bool) {
	for _, item := range set.Items {
		if item.ID == id {
			return item, true
		}
	}
	return practice.Item{}, false
}

func practiceConceptEvidence(ids []string, value lesson.Lesson) []storage.ConceptEvidence {
	labels := make(map[string]string)
	for _, concept := range value.Concepts {
		labels[concept.ID] = concept.Label
	}
	result := make([]storage.ConceptEvidence, 0, len(ids))
	for _, id := range ids {
		label := labels[id]
		if label == "" {
			label = id
		}
		result = append(result, storage.ConceptEvidence{ConceptID: id, Label: label})
	}
	return result
}
