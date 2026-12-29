package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"ai_teacher_board/internal/flashcard"
	"ai_teacher_board/internal/workbench"
)

func (s *Service) createFlashcards(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		IdempotencyKey string           `json:"idempotencyKey,omitempty"`
		Cards          []flashcard.Card `json:"cards"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	cards := request.Cards
	if err := flashcard.ValidateBatch(cards); err != nil {
		return nil, err
	}
	requestHash := hashRequest(cards)
	key := s.idempotencyKey("cards", request.IdempotencyKey)
	created, err := s.store.CreateFlashcards(ctx, cards, key, requestHash, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"cards": created}, nil
}

func (s *Service) listFlashcards(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		DueOnly bool `json:"dueOnly,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	cards, err := s.store.ListFlashcards(ctx, request.DueOnly)
	if err != nil {
		return nil, err
	}
	return map[string]any{"cards": cards, "due": countDueCards(cards, s.now())}, nil
}

func (s *Service) reviewFlashcard(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CardID string `json:"cardId"`
		Rating int    `json:"rating"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CardID = strings.TrimSpace(request.CardID)
	if request.CardID == "" {
		return nil, errors.New("cardId is required")
	}
	if request.Rating < 0 || request.Rating > 3 {
		return nil, errors.New("rating must be between 0 and 3")
	}
	card, err := s.store.GetFlashcard(ctx, request.CardID)
	if err != nil {
		return nil, err
	}
	card = flashcard.Review(card, request.Rating, s.now())
	return s.store.UpdateFlashcard(ctx, card)
}

func countDueCards(cards []flashcard.Card, now time.Time) int {
	count := 0
	for _, card := range cards {
		if !card.DueAt.After(now) {
			count += 1
		}
	}
	return count
}

func (s *Service) getProfile(ctx context.Context) (any, error) {
	return s.store.GetProfile(ctx)
}

func (s *Service) updateProfile(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Profile workbench.Profile `json:"profile"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Profile.Normalize()
	return s.store.SaveProfile(ctx, request.Profile, s.now())
}

func (s *Service) createRequest(ctx context.Context, raw json.RawMessage) (any, error) {
	var value workbench.Request
	if err := decodeStrict(raw, &value); err != nil {
		return nil, err
	}
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	if value.Kind == "intake" && value.Prompt == "" {
		if goal, ok := value.Payload["goal"].(string); ok {
			value.Prompt = strings.TrimSpace(goal)
		}
	}
	if value.Prompt == "" && value.Kind != "reexplain" {
		return nil, errors.New("prompt is required")
	}
	value.ID = ""
	value.Status = "pending"
	return s.store.CreateRequest(ctx, value, s.now())
}

func (s *Service) listRequests(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Status string `json:"status,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	items, err := s.store.ListRequests(ctx, strings.ToLower(strings.TrimSpace(request.Status)), request.Limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"requests": items}, nil
}

func (s *Service) updateRequest(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		RequestID string `json:"requestId"`
		Status    string `json:"status"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.RequestID = strings.TrimSpace(request.RequestID)
	request.Status = strings.ToLower(strings.TrimSpace(request.Status))
	if request.RequestID == "" {
		return nil, errors.New("requestId is required")
	}
	switch request.Status {
	case "pending", "in_progress", "completed", "dismissed":
	default:
		return nil, errors.New("unsupported request status")
	}
	return s.store.UpdateRequestStatus(ctx, request.RequestID, request.Status, s.now())
}

func (s *Service) library(ctx context.Context) (any, error) {
	views, err := s.collectCourseViews(ctx)
	if err != nil {
		return nil, err
	}
	materials := make([]map[string]any, 0)
	if records, listErr := s.store.ListMaterials(ctx); listErr == nil {
		for _, record := range records {
			materials = append(materials, map[string]any{
				"id": record.ID, "title": record.Title, "kind": record.Kind, "summary": record.Summary,
				"reference": record.Source, "courseId": record.CourseID, "persisted": true,
				"createdAt": record.CreatedAt, "updatedAt": record.UpdatedAt,
			})
		}
	}
	for _, view := range views {
		for _, material := range view.Materials {
			materials = append(materials, map[string]any{
				"id": material.ID, "title": material.Title, "kind": material.Kind, "reference": material.Reference,
				"summary": material.Summary, "pages": material.Pages, "courseId": view.ID, "courseTitle": view.Title,
			})
		}
		for _, unit := range view.Units {
			for _, lecture := range unit.Lectures {
				for _, item := range lecture.Lessons {
					if item.LessonID == "" {
						continue
					}
					value, getErr := s.store.GetLesson(ctx, item.LessonID)
					if getErr != nil {
						continue
					}
					for _, source := range value.Sources {
						materials = append(materials, map[string]any{
							"id": stableID("src", item.LessonID+"\x00"+source.Label), "title": source.Label,
							"kind": "source", "reference": source.Reference, "pages": source.PageNumber,
							"courseId": view.ID, "courseTitle": view.Title, "lessonId": item.LessonID,
							"lessonTitle": item.Title,
						})
					}
				}
			}
		}
	}
	return map[string]any{"materials": materials}, nil
}
