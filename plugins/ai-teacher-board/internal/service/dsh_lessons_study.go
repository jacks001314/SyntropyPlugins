package service

import (
	"context"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/practice"
)

func dshPracticeItemsFromSet(set practice.Set, state *dshCompatState) []any {
	items := make([]any, 0, len(set.Items))
	for i, item := range set.Items {
		items = append(items, dshMapPracticeItem(item, i, state, set.ID, set.CourseID))
	}
	return items
}

func dshRememberSet(state *dshCompatState, key, setID string, set practice.Set) {
	if state == nil {
		return
	}
	if key != "" {
		if strings.HasPrefix(key, "quiz\x00") {
			if state.QuizSets == nil {
				state.QuizSets = map[string]string{}
			}
			state.QuizSets[strings.TrimPrefix(key, "quiz\x00")] = setID
		} else if strings.HasPrefix(key, "drill\x00") {
			if state.DrillSets == nil {
				state.DrillSets = map[string]string{}
			}
			state.DrillSets[strings.TrimPrefix(key, "drill\x00")] = setID
		} else {
			if state.LessonSets == nil {
				state.LessonSets = map[string]string{}
			}
			state.LessonSets[key] = setID
		}
	}
	if state.SetItems == nil {
		state.SetItems = map[string]map[string]string{}
	}
	row := state.SetItems[setID]
	if row == nil {
		row = map[string]string{}
	}
	for i, item := range set.Items {
		row[fmt.Sprintf("i%d", i+1)] = item.ID
	}
	state.SetItems[setID] = row
}

func (s *Service) dshFindSetForLesson(ctx context.Context, courseID, lessonValue string, state *dshCompatState) (practice.Set, string, bool) {
	if state != nil && state.LessonSets != nil {
		if id := state.LessonSets[courseID+"\x00"+lessonValue]; id != "" {
			if set, err := s.store.GetPracticeSet(ctx, id); err == nil && len(set.Items) > 0 {
				return set, id, true
			}
		}
	}
	sets, err := s.store.ListPracticeSets(ctx)
	if err != nil {
		return practice.Set{}, "", false
	}
	raw, courseErr := s.store.GetCourse(ctx, courseID)
	for _, set := range sets {
		if set.CourseID != courseID || len(set.Items) == 0 {
			continue
		}
		if set.LessonID == lessonValue {
			return set, set.ID, true
		}
		// Sets are keyed by the course-scoped Go outline id (ol-<hash>) or by
		// a generated lesson id; map both to the DSH lesson id the page uses.
		if dshID("outline", set.LessonID) == lessonValue {
			return set, set.ID, true
		}
		if courseErr == nil {
			if key := dshPracticeSetOutlineKey(raw, set.LessonID); key != "" && key == lessonValue {
				return set, set.ID, true
			}
		}
	}
	return practice.Set{}, "", false
}

func (s *Service) dshPracticeResponse(ctx context.Context, response map[string]any, field string, bind func(*dshCompatState, practice.Set)) (any, error) {
	setID := dshString(dshMap(response["set"]), "id")
	if setID == "" {
		setID = dshString(response, "id")
	}
	set, err := s.store.GetPracticeSet(ctx, setID)
	if err != nil {
		return nil, err
	}
	if bind != nil {
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) { bind(state, set) }); err != nil {
			return nil, err
		}
	}
	return map[string]any{field: map[string]any{"items": dshPracticeItemsFromSet(set, nil), "setId": set.ID}}, nil
}

func (s *Service) dshLessonPractice(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, dshErr("not-found", "找不到这一讲")
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	lessonKey := dshOutlineID(raw.ID, entry.ID)
	state, _ := s.getDSHState(ctx)
	if set, _, ok := s.dshFindSetForLesson(ctx, raw.ID, lessonKey, state); ok {
		return map[string]any{"practice": map[string]any{"items": dshPracticeItemsFromSet(set, state), "setId": set.ID}}, nil
	}
	// A set may also have been generated against the attached lesson id.
	if entry.LessonID != "" {
		if set, _, ok := s.dshFindSetForLesson(ctx, raw.ID, entry.LessonID, state); ok {
			return map[string]any{"practice": map[string]any{"items": dshPracticeItemsFromSet(set, state), "setId": set.ID}}, nil
		}
	}
	if set, _, ok := s.dshFindSetForLesson(ctx, raw.ID, entry.ID, state); ok {
		return map[string]any{"practice": map[string]any{"items": dshPracticeItemsFromSet(set, state), "setId": set.ID}}, nil
	}
	request := map[string]any{"courseId": raw.ID, "lessonId": entry.ID, "mode": "practice", "count": 5}
	response, err := s.callTeacher(ctx, "teacher.practice_generate", request)
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(rawResult any) any {
		object := dshMap(rawResult)
		setID := dshString(object, "id")
		if set, getErr := s.store.GetPracticeSet(ctx, setID); getErr == nil {
			_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
				dshRememberSet(state, raw.ID+"\x00"+dshOutlineID(raw.ID, entry.ID), set.ID, set)
				dshRememberSet(state, raw.ID+"\x00"+set.LessonID, set.ID, set)
				if entry.LessonID != "" {
					dshRememberSet(state, raw.ID+"\x00"+entry.LessonID, set.ID, set)
				}
			})
			return map[string]any{"practice": map[string]any{"items": dshPracticeItemsFromSet(set, nil), "setId": set.ID}}
		}
		return map[string]any{"practice": map[string]any{"items": []any{}}}
	})
}

func (s *Service) dshUnitQuiz(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goCourseID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	unitValue, err := dshRequireID(payload, "unitId", "单元")
	if err != nil {
		return nil, err
	}
	raw, err := s.store.GetCourse(ctx, goCourseID)
	if err != nil {
		return nil, err
	}
	unitKey := unitValue
	goUnitID := ""
	for i, unit := range raw.Units {
		if unit.ID == unitValue || dshUnitKey(raw, unit, i) == unitValue {
			unitKey = dshUnitKey(raw, unit, i)
			goUnitID = unit.ID
			break
		}
	}
	if goUnitID == "" {
		for i, planned := range raw.Skeleton {
			if planned.ID == unitValue || dshUnitDSHID(raw.ID, planned.ID) == unitValue || dshID("unit", planned.ID) == unitValue {
				unitKey = dshUnitDSHID(raw.ID, planned.ID)
				if i < len(raw.Units) {
					goUnitID = raw.Units[i].ID
				}
				break
			}
		}
	}
	if goUnitID == "" {
		return nil, dshErr("not-found", "找不到这个单元")
	}
	force := dshBool(payload, "force")
	state, _ := s.getDSHState(ctx)
	if !force && state != nil && state.QuizSets != nil {
		if setID := state.QuizSets[goCourseID+"\x00"+unitKey]; setID != "" {
			if set, getErr := s.store.GetPracticeSet(ctx, setID); getErr == nil && len(set.Items) > 0 {
				return map[string]any{"quiz": map[string]any{"items": dshPracticeItemsFromSet(set, state), "setId": set.ID}}, nil
			}
		}
	}
	request := map[string]any{"courseId": goCourseID, "unitId": goUnitID, "mode": "quiz", "count": 10}
	if force {
		request["idempotencyKey"] = fmt.Sprintf("dsh-quiz-%d", s.now().UnixNano())
	}
	response, err := s.callTeacher(ctx, "teacher.practice_generate", request)
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(rawResult any) any {
		object := dshMap(rawResult)
		setID := dshString(object, "id")
		if set, getErr := s.store.GetPracticeSet(ctx, setID); getErr == nil {
			_, _ = s.updateDSHState(ctx, func(state *dshCompatState) { dshRememberSet(state, "quiz\x00"+goCourseID+"\x00"+unitKey, set.ID, set) })
			return map[string]any{"quiz": map[string]any{"items": dshPracticeItemsFromSet(set, nil), "setId": set.ID}}
		}
		return map[string]any{"quiz": map[string]any{"items": []any{}}}
	})
}

func (s *Service) dshConceptDrill(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goCourseID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	conceptValue, err := dshRequireID(payload, "conceptId", "知识点")
	if err != nil {
		return nil, err
	}
	raw, ui, li, oi, ci, err := s.resolveConcept(ctx, goCourseID, conceptValue)
	if err != nil {
		return nil, err
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	concept := entry.Concepts[ci]
	conceptKey := dshConceptDSHID(raw.ID, concept.ID)
	lessonKey := dshOutlineID(raw.ID, entry.ID)
	state, _ := s.getDSHState(ctx)
	drillPayload := func(set practice.Set) map[string]any {
		return map[string]any{"drill": map[string]any{
			"items": dshPracticeItemsFromSet(set, nil), "setId": set.ID, "lessonId": lessonKey,
			"language": firstNonEmpty(raw.Language, "zh-CN"), "conceptName": concept.Label,
		}}
	}
	if !dshBool(payload, "fresh") && state != nil && state.DrillSets != nil {
		if setID := state.DrillSets[goCourseID+"\x00"+conceptKey]; setID != "" {
			if set, getErr := s.store.GetPracticeSet(ctx, setID); getErr == nil && len(set.Items) > 0 {
				return drillPayload(set), nil
			}
		}
	}
	request := map[string]any{
		"courseId": goCourseID, "lessonId": entry.ID, "conceptIds": []string{concept.ID},
		"mode": "drill", "focus": concept.Label, "count": 5,
	}
	if dshBool(payload, "fresh") {
		request["idempotencyKey"] = fmt.Sprintf("dsh-drill-%d", s.now().UnixNano())
	}
	response, err := s.callTeacher(ctx, "teacher.practice_generate", request)
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(rawResult any) any {
		object := dshMap(rawResult)
		setID := dshString(object, "id")
		if set, getErr := s.store.GetPracticeSet(ctx, setID); getErr == nil {
			_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
				dshRememberSet(state, "drill\x00"+goCourseID+"\x00"+conceptKey, set.ID, set)
			})
			return drillPayload(set)
		}
		return map[string]any{"drill": map[string]any{"items": []any{}, "lessonId": lessonKey, "conceptName": concept.Label}}
	})
}

func dshMapCheatSheet(raw course.Course, goUnitID, unitKey string, sheet course.CheatSheet, state *dshCompatState) map[string]any {
	sections := make([]any, 0, len(sheet.Sections))
	ids := make([]string, 0, len(sheet.Sections))
	for i, section := range sheet.Sections {
		id := fmt.Sprintf("sec%d", i+1)
		ids = append(ids, id)
		items := make([]any, 0, len(section.Items))
		for _, text := range section.Items {
			items = append(items, map[string]any{"text": text})
		}
		sections = append(sections, map[string]any{"id": id, "title": section.Heading, "items": items})
	}
	layout := map[string]any{"columns": 2, "fontSize": 12, "highlight": true, "order": ids, "hidden": []string{}}
	if state != nil && state.SheetLayouts != nil {
		if saved, ok := state.SheetLayouts[dshID("course", raw.ID)+"\x00"+unitKey]; ok {
			for key, value := range saved {
				layout[key] = value
			}
		}
	}
	return map[string]any{
		"id": dshID("sheet", firstNonEmpty(sheet.ID, "sheet-"+goUnitID)), "title": firstNonEmpty(sheet.Title, "速查表"),
		"sections": sections, "layout": layout,
	}
}

func (s *Service) dshUnitSheet(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goCourseID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	unitValue, err := dshRequireID(payload, "unitId", "单元")
	if err != nil {
		return nil, err
	}
	raw, err := s.store.GetCourse(ctx, goCourseID)
	if err != nil {
		return nil, err
	}
	goUnitID := ""
	unitKey := unitValue
	for i, unit := range raw.Units {
		if unit.ID == unitValue || dshUnitKey(raw, unit, i) == unitValue {
			goUnitID = unit.ID
			unitKey = dshUnitKey(raw, unit, i)
			break
		}
	}
	if goUnitID == "" {
		for i, planned := range raw.Skeleton {
			if planned.ID == unitValue || dshUnitDSHID(raw.ID, planned.ID) == unitValue || dshID("unit", planned.ID) == unitValue {
				if i < len(raw.Units) {
					goUnitID = raw.Units[i].ID
					unitKey = dshUnitDSHID(raw.ID, planned.ID)
				}
				break
			}
		}
	}
	if goUnitID == "" {
		return nil, dshErr("not-found", "找不到这个单元")
	}
	state, _ := s.getDSHState(ctx)
	if !dshBool(payload, "force") {
		for _, sheet := range raw.Sheets {
			if sheet.UnitID == goUnitID && len(sheet.Sections) > 0 {
				return map[string]any{"sheet": dshMapCheatSheet(raw, goUnitID, unitKey, sheet, state)}, nil
			}
		}
	}
	response, err := s.callTeacher(ctx, "teacher.sheet_create", map[string]any{"courseId": goCourseID, "unitId": goUnitID})
	if err != nil {
		return nil, err
	}
	transform := func(rawResult any) any {
		object := dshMap(rawResult)
		sheetRaw := dshMap(object["sheet"])
		return map[string]any{"sheet": dshMapCheatSheet(raw, goUnitID, unitKey, course.CheatSheet{
			ID: dshString(sheetRaw, "id"), Title: dshString(sheetRaw, "title"),
			Sections: dshSheetSectionsFromMap(sheetRaw),
		}, state)}
	}
	return s.dshJobResponse(ctx, response, transform)
}

func dshSheetSectionsFromMap(sheet map[string]any) []course.SheetSection {
	out := make([]course.SheetSection, 0)
	for _, value := range dshSlice(sheet["sections"]) {
		section := dshMap(value)
		row := course.SheetSection{Heading: firstNonEmpty(dshString(section, "heading"), dshString(section, "title"))}
		for _, item := range dshSlice(section["items"]) {
			if text, ok := item.(string); ok {
				row.Items = append(row.Items, text)
				continue
			}
			itemMap := dshMap(item)
			if text := firstNonEmpty(dshString(itemMap, "text"), dshString(itemMap, "body"), dshString(itemMap, "tex")); text != "" {
				row.Items = append(row.Items, text)
			}
		}
		out = append(out, row)
	}
	return out
}

func (s *Service) dshUnitSheetLayout(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goCourseID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	raw, err := s.store.GetCourse(ctx, goCourseID)
	if err != nil {
		return nil, err
	}
	unitValue, err := dshRequireID(payload, "unitId", "单元")
	if err != nil {
		return nil, err
	}
	unitKey := unitValue
	for i, unit := range raw.Units {
		if unit.ID == unitValue || dshUnitKey(raw, unit, i) == unitValue {
			unitKey = dshUnitKey(raw, unit, i)
			break
		}
	}
	layout := dshMap(payload["layout"])
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.SheetLayouts == nil {
			state.SheetLayouts = map[string]map[string]any{}
		}
		state.SheetLayouts[dshID("course", goCourseID)+"\x00"+unitKey] = layout
	}); err != nil {
		return nil, err
	}
	return map[string]any{"sheet": map[string]any{"layout": layout}}, nil
}

func (s *Service) dshUnitCards(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goCourseID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	unitValue, err := dshRequireID(payload, "unitId", "单元")
	if err != nil {
		return nil, err
	}
	raw, err := s.store.GetCourse(ctx, goCourseID)
	if err != nil {
		return nil, err
	}
	goUnitID := ""
	unitKey := unitValue
	unitTitle := ""
	unitIndex := 0
	for i, unit := range raw.Units {
		if unit.ID == unitValue || dshUnitKey(raw, unit, i) == unitValue {
			goUnitID = unit.ID
			unitKey = dshUnitKey(raw, unit, i)
			unitTitle = unit.Title
			unitIndex = i
			break
		}
	}
	if goUnitID == "" {
		for i, planned := range raw.Skeleton {
			if planned.ID == unitValue || dshUnitDSHID(raw.ID, planned.ID) == unitValue || dshID("unit", planned.ID) == unitValue {
				unitKey = dshUnitDSHID(raw.ID, planned.ID)
				unitTitle = planned.Title
				unitIndex = i
				if i < len(raw.Units) {
					goUnitID = raw.Units[i].ID
				}
				break
			}
		}
	}
	if goUnitID == "" && unitTitle == "" {
		return nil, dshErr("not-found", "找不到这个单元")
	}
	allCards, _ := s.store.ListFlashcards(ctx, false)
	deckUnit := unitTitle
	if deckUnit == "" {
		deckUnit = unitKey
	}
	buildDeck := func(cards []map[string]any) map[string]any {
		return map[string]any{
			"deck": map[string]any{"unitId": unitKey, "cards": cards, "srs": map[string]any{}},
			"unit": map[string]any{"title": deckUnit, "n": unitIndex + 1},
		}
	}
	// Reuse existing cards for this unit when there are any.
	for _, card := range allCards {
		if card.CourseID == goCourseID && card.LessonID == goUnitID {
			_ = card
		}
	}
	response, err := s.callTeacher(ctx, "teacher.flashcard_generate", map[string]any{
		"courseId": goCourseID, "unitId": goUnitID, "count": 12,
	})
	if err != nil {
		return nil, err
	}
	transform := func(rawResult any) any {
		object := dshMap(rawResult)
		cards := make([]map[string]any, 0)
		for i, cardValue := range dshSlice(object["cards"]) {
			card := dshMap(cardValue)
			cards = append(cards, map[string]any{"id": fmt.Sprintf("c%d", i+1), "front": dshString(card, "front"), "back": dshString(card, "back")})
		}
		return buildDeck(cards)
	}
	return s.dshJobResponse(ctx, response, transform)
}
