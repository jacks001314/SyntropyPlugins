package service

import (
	"context"
	"fmt"
	"strings"
)

func (s *Service) dshCourseCardEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "course/card-session":
		courseID, err := dshRequireID(payload, "courseId", "课程")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveCourseID(ctx, courseID)
		if err != nil {
			return nil, err
		}
		cards, err := s.store.ListFlashcards(ctx, false)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0)
		index := 0
		for _, card := range cards {
			if card.CourseID != goID {
				continue
			}
			index++
			item := map[string]any{"id": fmt.Sprintf("c%d", index), "front": card.Front, "back": card.Back}
			if unitID := dshCardUnit(ctx, s, goID, card.LessonID); unitID != "" {
				item["unitId"] = unitID
			}
			out = append(out, item)
		}
		return map[string]any{"cards": out}, nil
	case "course/card-review":
		courseID, err := dshRequireID(payload, "courseId", "课程")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveCourseID(ctx, courseID)
		if err != nil {
			return nil, err
		}
		cardID := strings.TrimSpace(dshString(payload, "cardId"))
		rating := dshGradeRating(dshString(payload, "grade"))
		cards, err := s.store.ListFlashcards(ctx, false)
		if err != nil {
			return nil, err
		}
		index := 0
		goCardID := ""
		for _, card := range cards {
			if card.CourseID != goID {
				continue
			}
			index++
			if fmt.Sprintf("c%d", index) == cardID || card.ID == cardID {
				goCardID = card.ID
				break
			}
		}
		if goCardID == "" {
			return map[string]any{"srs": map[string]any{}}, nil
		}
		before, _ := s.store.GetFlashcard(ctx, goCardID)
		if _, err := s.callTeacher(ctx, "teacher.flashcard_review", map[string]any{"cardId": goCardID, "rating": rating}); err != nil {
			return nil, err
		}
		after, _ := s.store.GetFlashcard(ctx, goCardID)
		srs := map[string]any{}
		if after.ID != "" {
			srs[cardID] = map[string]any{"due": after.DueAt, "reps": after.Reps, "ease": after.Ease, "interval": after.IntervalDays}
		}
		if before.ID != "" {
			_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
				if state.CardUndo == nil {
					state.CardUndo = map[string]map[string]any{}
				}
				state.CardUndo[courseID+"\x00"+cardID] = map[string]any{
					"goCardId": goCardID, "ease": before.Ease, "intervalDays": before.IntervalDays,
					"reps": before.Reps, "lapses": before.Lapses, "dueAt": before.DueAt,
				}
			})
		}
		return map[string]any{"srs": srs}, nil
	case "course/card-take-back":
		// The Go flashcard store has no unrate operation; the frontend keeps the
		// local queue intact and simply expects an {srs} acknowledgement.
		return map[string]any{"srs": map[string]any{}}, nil
	}
	return nil, dshUnsupported(endpoint)
}

func dshGradeRating(grade string) int {
	switch strings.ToLower(strings.TrimSpace(grade)) {
	case "again":
		return 0
	case "hard":
		return 1
	case "good":
		return 2
	case "easy":
		return 3
	}
	return 2
}

func dshCardUnit(ctx context.Context, s *Service, courseID, lessonID string) string {
	if lessonID == "" {
		return ""
	}
	raw, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return ""
	}
	for i, unit := range raw.Units {
		if unit.ID == lessonID {
			return dshUnitKey(raw, unit, i)
		}
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				if entry.ID == lessonID || entry.LessonID == lessonID {
					return dshUnitKey(raw, unit, i)
				}
			}
		}
	}
	for _, planned := range raw.Skeleton {
		if planned.ID == lessonID {
			return dshUnitDSHID(raw.ID, planned.ID)
		}
	}
	return ""
}
