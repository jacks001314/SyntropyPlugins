package service

import (
	"context"
	"encoding/json"
	"fmt"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
)

// dshGenericJobResult converts a stored Go job result into the shape the
// aha-tutor frontend expects when the job was followed through job/get rather
// than through the original endpoint response.
func (s *Service) dshGenericJobResult(ctx context.Context, kind string, raw any) any {
	object := dshMap(raw)
	if object == nil {
		return raw
	}
	state, _ := s.getDSHState(ctx)
	switch kind {
	case "confirm":
		return s.dshConfirmResultView(raw)
	case "questions", "start", "blueprint", "skeleton", "revise", "expand":
		courseID := dshString(object, "courseId")
		if courseID == "" {
			courseID = dshString(dshMap(object["course"]), "id")
		}
		if courseID == "" {
			return object
		}
		return map[string]any{"courseId": dshID("course", courseID)}
	case "lesson":
		var value lesson.Lesson
		if encoded, err := json.Marshal(object); err == nil && json.Unmarshal(encoded, &value) == nil && value.ID != "" {
			board, _ := dshMapBoard(value)
			return map[string]any{"board": board}
		}
		if boardObject := dshMap(object["board"]); boardObject != nil {
			return map[string]any{"board": boardObject}
		}
		return object
	case "practice", "quiz", "drill":
		setID := dshString(object, "id")
		if setID == "" {
			setID = dshString(dshMap(object["set"]), "id")
		}
		if set, err := s.store.GetPracticeSet(ctx, setID); err == nil {
			items := dshPracticeItemsFromSet(set, state)
			payload := map[string]any{"items": items, "setId": set.ID}
			return map[string]any{"practice": payload, "quiz": payload, "drill": payload, "items": items}
		}
		if items := dshSlice(object["items"]); len(items) > 0 {
			payload := map[string]any{"items": items}
			return map[string]any{"practice": payload, "quiz": payload, "drill": payload, "items": items}
		}
		return object
	case "paper":
		paperObject := dshMap(object["paper"])
		if paperObject == nil {
			paperObject = object
		}
		paperID := dshString(paperObject, "id")
		if paperID == "" {
			return object
		}
		if stored, err := s.store.GetPaper(ctx, paperID); err == nil {
			examRecord := storage.ExamRecord{ID: stored.ExamID, CourseID: stored.CourseID, Title: stored.Title}
			if stored.ExamID != "" {
				if found, findErr := s.dshExamFind(ctx, stored.ExamID); findErr == nil {
					examRecord = found
				}
			}
			paper, _ := s.dshMapPaper(ctx, stored, examRecord, state)
			return map[string]any{"paperId": dshID("paper", stored.ID), "paper": paper}
		}
		total := dshInt(paperObject, "totalPoints")
		return map[string]any{
			"paperId": dshID("paper", paperID),
			"paper": map[string]any{
				"id": dshID("paper", paperID), "n": 1, "title": dshString(paperObject, "title"),
				"total": total, "fullTotal": total, "questions": len(dshSlice(paperObject["items"])),
				"minutes": dshInt(paperObject, "requestedMinutes"), "createdAt": paperObject["createdAt"],
			},
		}
	case "sheet":
		sheetObject := dshMap(object["sheet"])
		if sheetObject == nil {
			sheetObject = object
		}
		sections := make([]any, 0)
		ids := make([]string, 0)
		for index, value := range dshSlice(sheetObject["sections"]) {
			section := dshMap(value)
			if section == nil {
				continue
			}
			id := fmt.Sprintf("sec%d", index+1)
			ids = append(ids, id)
			items := make([]any, 0)
			for _, item := range dshSlice(section["items"]) {
				if text, ok := item.(string); ok {
					items = append(items, map[string]any{"text": text})
					continue
				}
				items = append(items, item)
			}
			sections = append(sections, map[string]any{
				"id": id, "title": firstNonEmpty(dshString(section, "heading"), dshString(section, "title")), "items": items,
			})
		}
		return map[string]any{"sheet": map[string]any{
			"id": dshID("sheet", dshString(sheetObject, "id")), "title": dshString(sheetObject, "title"),
			"sections": sections,
			"layout":   map[string]any{"columns": 2, "fontSize": 12, "highlight": true, "order": ids, "hidden": []string{}},
		}}
	case "digest":
		material := dshMap(object["material"])
		if material == nil {
			return object
		}
		materialID := dshString(material, "id")
		record, err := s.store.GetMaterial(ctx, materialID)
		if err != nil {
			return map[string]any{"material": material}
		}
		mapped := dshMapMaterial(record, state)
		if item := dshMap(object["item"]); item != nil {
			var stored storage.StudyItem
			if encoded, marshalErr := json.Marshal(item); marshalErr == nil && json.Unmarshal(encoded, &stored) == nil {
				mapped["digest"] = dshMapDigest(stored)
			}
		}
		return map[string]any{"material": mapped}
	case "studio", "short":
		item := dshMap(object["item"])
		if item == nil {
			return object
		}
		var stored storage.StudyItem
		if encoded, marshalErr := json.Marshal(item); marshalErr == nil && json.Unmarshal(encoded, &stored) == nil {
			return map[string]any{"item": dshMapStudyItem(stored, state)}
		}
		return object
	case "assist":
		threadID := dshString(object, "threadId")
		steps := dshMapRawBoard(object["steps"])
		return map[string]any{
			"threadId": dshID("thread", threadID), "turn": 0,
			"board": map[string]any{"steps": steps}, "pictures": []any{},
		}
	case "flashcards":
		return map[string]any{"cards": dshSlice(object["cards"]), "count": dshInt(object, "count")}
	case "exam_generate", "exam_grade":
		return dshAssessmentResultView(object)
	}
	if inner := dshMap(object["result"]); inner != nil {
		return inner
	}
	return object
}

var _ = course.Course{}
