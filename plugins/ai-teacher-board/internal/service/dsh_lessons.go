package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/mastery"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func (s *Service) dshLessonEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "lesson/get":
		return s.dshLessonGet(ctx, payload)
	case "lesson/prepare":
		return s.dshLessonPrepare(ctx, payload)
	case "lesson/ask", "lesson/reexplain", "lesson/challenge", "lesson/correct":
		return s.dshLessonAside(ctx, endpoint, payload)
	case "lesson/grade":
		return s.dshLessonGrade(ctx, payload)
	case "lesson/record":
		return s.dshLessonRecord(ctx, payload)
	case "lesson/complete":
		return s.dshLessonComplete(ctx, payload)
	case "lesson/position":
		return s.dshLessonPosition(ctx, payload)
	case "lesson/start-anyway":
		return s.dshLessonStartAnyway(ctx, payload)
	case "lesson/handout":
		return s.dshLessonHandout(ctx, payload)
	case "lesson/practice":
		return s.dshLessonPractice(ctx, payload)
	case "unit/quiz":
		return s.dshUnitQuiz(ctx, payload)
	case "concept/drill":
		return s.dshConceptDrill(ctx, payload)
	case "unit/sheet":
		return s.dshUnitSheet(ctx, payload)
	case "unit/sheet-layout":
		return s.dshUnitSheetLayout(ctx, payload)
	case "unit/cards":
		return s.dshUnitCards(ctx, payload)
	}
	return nil, dshUnsupported(endpoint)
}

func (s *Service) dshLessonScope(ctx context.Context, payload map[string]any) (course.Course, int, int, int, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return course.Course{}, -1, -1, -1, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return course.Course{}, -1, -1, -1, err
	}
	lessonID, err := dshRequireID(payload, "lessonId", "讲次")
	if err != nil {
		return course.Course{}, -1, -1, -1, err
	}
	raw, ui, li, oi, err := s.resolveLessonRow(ctx, goID, lessonID)
	if err != nil {
		return raw, -1, -1, -1, err
	}
	return raw, ui, li, oi, nil
}

func dshMapOutlineLesson(entry course.OutlineLesson, raw course.Course, state *dshCompatState) map[string]any {
	lessonID := dshID("outline", entry.ID)
	concepts := make([]any, 0, len(entry.Concepts))
	for _, concept := range entry.Concepts {
		concepts = append(concepts, map[string]any{"id": dshID("concept", concept.ID), "name": concept.Label})
	}
	sources := []any{}
	requires := []string{}
	terms := []string{}
	if state != nil && state.OutlineMeta != nil {
		if metaRow, ok := state.OutlineMeta[raw.ID][lessonID]; ok {
			sources = dshSlice(metaRow["sources"])
			requires = dshStrings(metaRow["requires"])
			terms = dshStrings(metaRow["terms"])
		}
	}
	est := entry.EstimatedMinutes
	if est <= 0 {
		est = 15
	}
	kind := entry.Kind
	if kind == "" {
		kind = "lesson"
	}
	return map[string]any{
		"id": lessonID, "title": entry.Title, "summary": entry.Summary,
		"objectives": append([]string{}, entry.Objectives...), "concepts": concepts,
		"estMinutes": est, "kind": kind, "depth": entry.Depth,
		"sources": sources, "requires": requires, "terms": terms,
	}
}

func dshLessonStatus(ctx context.Context, s *Service, raw course.Course, entry course.OutlineLesson, state *dshCompatState) string {
	lessonKey := dshID("outline", entry.ID)
	if state != nil {
		if state.Completed[lessonKey] {
			return "done"
		}
		if state.Positions != nil {
			if pos, ok := state.Positions[raw.ID+"\x00"+lessonKey]; ok && pos > 0 {
				return "learning"
			}
		}
	}
	if entry.LessonID != "" {
		value, err := s.store.GetLesson(ctx, entry.LessonID)
		if err == nil {
			if active, err := s.store.ActiveSessionForLesson(ctx, value.ID); err == nil && active.ID != "" {
				return "learning"
			}
			lessons, err := s.store.ListLessons(ctx, "")
			if err == nil {
				for _, item := range lessons {
					if item.ID == value.ID {
						if item.ActiveSessionID != "" {
							return "learning"
						}
						if item.CompletedSessions > 0 {
							return "done"
						}
					}
				}
			}
		}
	}
	return "new"
}

func (s *Service) dshLessonGet(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	state, _ := s.getDSHState(ctx)
	unit := raw.Units[ui]
	lecture := unit.Lectures[li]
	entry := lecture.Lessons[oi]
	unitID := dshUnitKey(raw, unit, ui)
	lessonKey := dshID("outline", entry.ID)
	detail := map[string]any{
		"courseId": dshID("course", raw.ID), "language": firstNonEmpty(raw.Language, "zh-CN"),
		"unit":    map[string]any{"id": unitID, "title": unit.Title},
		"lecture": map[string]any{"id": dshID("lecture", lecture.ID), "title": lecture.Title},
		"lesson":  dshMapOutlineLesson(entry, raw, state),
		"sources": []any{}, "asides": []any{}, "practice": nil, "board": nil,
		"prerequisites": nil, "next": nil, "job": nil,
	}
	if state != nil && state.OutlineMeta != nil {
		if metaRow, ok := state.OutlineMeta[raw.ID][lessonKey]; ok {
			detail["sources"] = dshSlice(metaRow["sources"])
		}
	}
	status := dshLessonStatus(ctx, s, raw, entry, state)
	stepIndex := 0
	if state != nil && state.Positions != nil {
		if pos, ok := state.Positions[raw.ID+"\x00"+lessonKey]; ok {
			stepIndex = pos
		}
	}
	detail["state"] = map[string]any{"status": status, "stepIndex": stepIndex}
	// Mastery for the concepts this lesson teaches.
	states, _ := s.store.ListMastery(ctx)
	masteryMap := map[string]any{}
	byConcept := map[string]mastery.State{}
	for _, item := range states {
		byConcept[item.ConceptID] = item
	}
	for _, concept := range entry.Concepts {
		value := byConcept[concept.ID]
		key := dshID("concept", concept.ID)
		masteryMap[key] = mastery.Percent(value)
	}
	detail["mastery"] = masteryMap
	if entry.LessonID != "" {
		value, getErr := s.store.GetLesson(ctx, entry.LessonID)
		if getErr == nil {
			board, idMap := dshMapBoard(value)
			detail["board"] = board
			asides, _ := s.store.ListLessonAsides(ctx, value.ID)
			detail["asides"] = dshMapAsides(asides, idMap)
		}
	}
	// Next outline lesson in course order.
	if next, ok := dshNextLesson(raw, ui, li, oi); ok {
		detail["next"] = map[string]any{"id": dshID("outline", next.ID), "title": next.Title}
	}
	return detail, nil
}

func dshNextLesson(raw course.Course, ui, li, oi int) (course.OutlineLesson, bool) {
	for u := ui; u < len(raw.Units); u++ {
		for l := 0; l < len(raw.Units[u].Lectures); l++ {
			if u == ui && l < li {
				continue
			}
			lessons := raw.Units[u].Lectures[l].Lessons
			start := 0
			if u == ui && l == li {
				start = oi + 1
			}
			for i := start; i < len(lessons); i++ {
				return lessons[i], true
			}
		}
	}
	return course.OutlineLesson{}, false
}

func (s *Service) dshLessonPrepare(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	if entry.LessonID != "" {
		value, err := s.store.GetLesson(ctx, entry.LessonID)
		if err == nil {
			board, _ := dshMapBoard(value)
			return map[string]any{"board": board}, nil
		}
	}
	response, err := s.callTeacher(ctx, "teacher.lesson_generate", map[string]any{
		"courseId": raw.ID, "outlineLessonId": entry.ID,
	})
	if err != nil {
		return nil, err
	}
	transform := func(rawResult any) any {
		object := dshMap(rawResult)
		var value lesson.Lesson
		if encoded, marshalErr := json.Marshal(object); marshalErr == nil {
			_ = json.Unmarshal(encoded, &value)
		}
		board, _ := dshMapBoard(value)
		return map[string]any{"board": board}
	}
	return s.dshJobResponse(ctx, response, transform)
}

func dshGoLessonStepID(value lesson.Lesson, stepIndex int, anchor string) string {
	stepSet := map[string]string{}
	index := 0
	for _, st := range value.Steps {
		if st.Aside != nil {
			continue
		}
		index++
		short := fmt.Sprintf("s%d", index)
		stepSet[short] = st.ID
		if short == anchor {
			return st.ID
		}
	}
	if stepIndex >= 0 && stepIndex < index {
		return stepSet[fmt.Sprintf("s%d", stepIndex+1)]
	}
	if anchor != "" {
		for _, st := range value.Steps {
			if st.ID == anchor {
				return st.ID
			}
		}
	}
	if len(value.Steps) > 0 {
		return value.Steps[0].ID
	}
	return ""
}

func (s *Service) dshLessonAside(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	if entry.LessonID == "" {
		return nil, dshErr("not-ready", "这一讲还没有板书，请先准备讲次")
	}
	value, err := s.store.GetLesson(ctx, entry.LessonID)
	if err != nil {
		return nil, err
	}
	stepIndex := dshInt(payload, "stepIndex")
	anchor := strings.TrimSpace(dshString(payload, "anchorStepId"))
	if board := dshMap(payload["target"]); board != nil {
		if candidate := dshString(board, "stepId"); candidate != "" {
			anchor = candidate
		}
	}
	anchorID := dshGoLessonStepID(value, stepIndex, anchor)
	if anchorID == "" {
		return nil, dshErr("invalid", "找不到当前步骤")
	}
	kind := "question"
	prompt := ""
	style := ""
	switch endpoint {
	case "lesson/ask":
		kind = "question"
		prompt = strings.TrimSpace(dshString(payload, "question"))
		if prompt == "" {
			prompt = "请解释这里"
		}
		if quote := dshMap(payload["quote"]); quote != nil {
			if text := dshString(quote, "text"); text != "" {
				prompt = "关于「" + text + "」：" + prompt
			}
		}
	case "lesson/reexplain":
		kind = "reexplain"
		style = dshString(payload, "style")
	case "lesson/challenge":
		kind = "challenge"
		prompt = strings.TrimSpace(dshString(payload, "note"))
		if prompt == "" {
			prompt = "请核验这一步"
		}
	case "lesson/correct":
		kind = "correction"
		item := dshMap(payload["item"])
		grade := dshMap(payload["grade"])
		prompt = strings.TrimSpace("题目：" + dshString(item, "prompt") + "；参考：" + dshString(item, "answer") +
			"；反馈：" + dshString(grade, "feedback") + "；错因：" + dshString(grade, "errorTag"))
	}
	request := map[string]any{"lessonId": value.ID, "anchorStepId": anchorID, "kind": kind, "prompt": prompt}
	if style != "" {
		request["style"] = style
	}
	response, err := s.callTeacher(ctx, "teacher.lesson_aside", request)
	if err != nil {
		return nil, err
	}
	transform := func(rawResult any) any {
		object := dshMap(rawResult)
		aside := dshMap(object["aside"])
		steps := dshMapRawBoard(object["steps"])
		out := map[string]any{
			"aside": map[string]any{
				"id": dshID("aside", dshString(aside, "id")), "kind": firstNonEmpty(dshString(aside, "kind"), kind),
				"label": dshString(aside, "label"), "anchorStepId": anchor,
			},
			"steps": steps,
		}
		if kind == "question" {
			out["aside"].(map[string]any)["question"] = dshString(aside, "label")
		}
		if kind == "challenge" {
			out["verdict"] = "unclear"
		}
		return out
	}
	return s.dshJobResponse(ctx, response, transform)
}

func (s *Service) dshLessonGrade(ctx context.Context, payload map[string]any) (any, error) {
	item := dshMap(payload["item"])
	if item == nil {
		return nil, dshErr("invalid", "缺少题目")
	}
	kind := strings.ToLower(dshString(item, "kind"))
	response := payload["response"]
	answer := item["answer"]
	var goAnswer any = response
	options := []string{}
	for _, optionValue := range dshSlice(item["options"]) {
		option := dshMap(optionValue)
		if option != nil {
			options = append(options, dshString(option, "text"))
		}
	}
	goAnswer = dshDSHAnswerToGo(response, kind, len(options))
	check := lesson.Check{
		Kind: kind, Prompt: dshString(item, "prompt"), Options: options,
		Answer: dshAnswerGoValue(answer, kind, len(options)),
		Rubric: dshStrings(item["rubric"]),
	}
	if kind == "short" || kind == "work" {
		text := strings.TrimSpace(fmt.Sprint(goAnswer))
		if text == "" || text == "<nil>" {
			return map[string]any{"verdict": "incorrect", "score": 0.0, "correct": false, "partial": false, "feedback": "没有作答。"}, nil
		}
		score := 0.6
		if len([]rune(text)) >= 12 {
			score = 0.8
		}
		if strings.EqualFold(strings.TrimSpace(text), strings.TrimSpace(fmt.Sprint(answer))) && answer != nil {
			score = 1
		}
		verdict := "partial"
		if score >= 1 {
			verdict = "correct"
		}
		return map[string]any{
			"verdict": verdict, "score": score, "correct": verdict == "correct", "partial": verdict == "partial",
			"feedback": "答案已记录。请对照要点自检，老师会在后续复核中给出反馈。",
		}, nil
	}
	graded := lesson.Grade(check, goAnswer)
	verdict := "incorrect"
	score := 0.0
	if graded.Correct {
		verdict = "correct"
		score = 1.0
	}
	return map[string]any{
		"verdict": verdict, "score": score, "correct": graded.Correct, "partial": false,
		"feedback": graded.Feedback,
	}, nil
}

func dshAnswerGoValue(value any, kind string, optionCount int) any {
	if kind == "choice" || kind == "multi" {
		return dshDSHAnswerToGo(value, kind, optionCount)
	}
	return value
}

func (s *Service) dshLessonRecord(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goCourseID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	evidence := dshMap(payload["evidence"])
	source := dshMap(payload["source"])
	response := payload["response"]
	evidenceID := dshID("evidence", "evd-"+s.idempotencyKey("dsh-record", fmt.Sprint(payload["sig"], response)))
	recordedConcepts := map[string]bool{}
	for _, id := range dshStrings(payload["conceptIds"]) {
		for _, unit := range []string{""} {
			_ = unit
			if goID := dshConceptGoID(ctx, s, goCourseID, id); goID != "" {
				recordedConcepts[goID] = true
			}
		}
	}
	recorded := false
	if source != nil {
		sourceKind := dshString(source, "kind")
		itemID := dshString(source, "itemId")
		if sourceKind == "practice" || sourceKind == "quiz" || sourceKind == "drill" || sourceKind == "deck" {
			lessonValue := dshString(source, "lessonId")
			if lessonValue == "" {
				lessonValue = dshString(payload, "lessonId")
			}
			setID := ""
			key := ""
			switch sourceKind {
			case "practice":
				courseKey := dshString(source, "courseId")
				if courseKey == "" {
					courseKey = courseID
				}
				key = courseKey + "\x00" + lessonValue
				if state.LessonSets != nil {
					setID = state.LessonSets[key]
				}
			case "quiz":
				key = courseID + "\x00" + dshString(source, "unitId")
				if state.QuizSets != nil {
					setID = state.QuizSets[key]
				}
			case "drill":
				key = courseID + "\x00" + dshString(source, "conceptId")
				if state.DrillSets != nil {
					setID = state.DrillSets[key]
				}
			}
			if setID != "" {
				if set, getErr := s.store.GetPracticeSet(ctx, setID); getErr == nil {
					goItemID := dshString(source, "goItemId")
					if goItemID == "" {
						goItemID = dshLookupSetItem(state, setID, itemID)
					}
					item, found := findPracticeItem(set, goItemID)
					if !found {
						// Resolve DSH short ids such as i1 by position.
						if index := dshItemIndex(itemID); index >= 0 && index < len(set.Items) {
							item = set.Items[index]
							found = true
						}
					}
					if found {
						goAnswer := dshDSHAnswerToGo(response, item.Kind, len(item.Options))
						if item.Kind == "order" || item.Kind == "short" || item.Kind == "work" {
							goAnswer = response
						}
						check := item.Check()
						graded := lesson.Grade(check, goAnswer)
						correct := graded.Correct
						needsReview := graded.NeedsReview
						if dshBool(evidence, "correct") && needsReview {
							correct, needsReview = true, false
						}
						if expected, has := evidence["correct"].(bool); has && !needsReview {
							correct = expected
						}
						concepts := make([]storage.ConceptEvidence, 0, len(item.ConceptIDs))
						for _, id := range item.ConceptIDs {
							recordedConcepts[id] = true
							concepts = append(concepts, storage.ConceptEvidence{ConceptID: id, Label: id})
						}
						lessonID := set.LessonID
						if _, lessonValue, err := s.practiceLesson(ctx, set); err == nil {
							lessonID = firstNonEmpty(lessonValue.ID, lessonID)
						}
						_, saveErr := s.store.SavePracticeAttempt(ctx, storage.PracticeAttemptInput{
							SetID: setID, LessonID: lessonID, Item: item,
							AnswerKey: s.idempotencyKey("dsh-answer", dshString(payload, "sig")),
							Value:     goAnswer, Confidence: dshString(evidence, "confidence"),
							HintsUsed: dshInt(evidence, "hintsUsed"), Correct: correct,
							NeedsReview: needsReview, Feedback: graded.Feedback, Concepts: concepts, Now: s.now(),
						})
						recorded = saveErr == nil
					}
				}
			}
		}
	}
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.Evidence == nil {
			state.Evidence = map[string]map[string]any{}
		}
		row := map[string]any{}
		for key, value := range payload {
			row[key] = value
		}
		row["at"] = s.now()
		state.Evidence[evidenceID] = row
	}); err != nil {
		return nil, err
	}
	_ = recorded
	states, _ := s.store.ListMastery(ctx)
	masteryOut := map[string]any{}
	needsOut := map[string]any{}
	for _, item := range states {
		if len(recordedConcepts) > 0 && !recordedConcepts[item.ConceptID] {
			continue
		}
		key := dshID("concept", item.ConceptID)
		masteryOut[key] = mastery.Percent(item)
		if needs := dshMapMasteryNeeds(item); needs != nil {
			needsOut[key] = needs
		}
	}
	recommendation := dshRecommendation(states)
	return map[string]any{
		"evidenceId": evidenceID, "mastery": masteryOut, "needs": needsOut,
		"recommendation": recommendation, "takenBack": false,
	}, nil
}

func dshConceptGoID(ctx context.Context, s *Service, courseID, value string) string {
	raw, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return ""
	}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				for _, concept := range entry.Concepts {
					if concept.ID == value || dshID("concept", concept.ID) == value {
						return concept.ID
					}
				}
			}
		}
	}
	return ""
}

func dshLookupSetItem(state *dshCompatState, setID, dshItemID string) string {
	if state == nil || state.SetItems == nil {
		return ""
	}
	if row, ok := state.SetItems[setID]; ok {
		if goID := row[dshItemID]; goID != "" {
			return goID
		}
	}
	return ""
}

func dshItemIndex(value string) int {
	if len(value) < 2 || value[0] != 'i' {
		return -1
	}
	number := 0
	for _, r := range value[1:] {
		if r < '0' || r > '9' {
			return -1
		}
		number = number*10 + int(r-'0')
	}
	if number <= 0 {
		return -1
	}
	return number - 1
}

func (s *Service) dshLessonComplete(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	lessonKey := dshID("outline", entry.ID)
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.Completed == nil {
			state.Completed = map[string]bool{}
		}
		state.Completed[lessonKey] = true
		if state.Positions != nil {
			delete(state.Positions, raw.ID+"\x00"+lessonKey)
		}
	}); err != nil {
		return nil, err
	}
	states, _ := s.store.ListMastery(ctx)
	var next any
	if following, ok := dshNextLesson(raw, ui, li, oi); ok {
		next = map[string]any{"id": dshID("outline", following.ID), "title": following.Title}
	}
	return map[string]any{
		"recommendation": dshRecommendation(states), "inserted": nil, "deeper": false, "next": next,
	}, nil
}

func (s *Service) dshLessonPosition(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	lessonKey := dshID("outline", raw.Units[ui].Lectures[li].Lessons[oi].ID)
	stepIndex := dshInt(payload, "stepIndex")
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.Positions == nil {
			state.Positions = map[string]int{}
		}
		state.Positions[raw.ID+"\x00"+lessonKey] = stepIndex
	}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) dshLessonStartAnyway(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	assumed := []map[string]any{{"id": dshID("outline", entry.ID), "title": entry.Title, "name": entry.Title}}
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.Assumed == nil {
			state.Assumed = map[string][]map[string]any{}
		}
		existing := state.Assumed[raw.ID]
		found := false
		for _, item := range existing {
			if dshString(item, "id") == dshString(assumed[0], "id") {
				found = true
				break
			}
		}
		if !found {
			state.Assumed[raw.ID] = append(existing, assumed...)
		}
	}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) dshLessonHandout(ctx context.Context, payload map[string]any) (any, error) {
	raw, ui, li, oi, err := s.dshLessonScope(ctx, payload)
	if err != nil {
		return nil, err
	}
	if ui < 0 {
		return nil, storage.ErrNotFound
	}
	entry := raw.Units[ui].Lectures[li].Lessons[oi]
	points := make([]any, 0)
	questions := make([]any, 0)
	if entry.LessonID != "" {
		if value, getErr := s.store.GetLesson(ctx, entry.LessonID); getErr == nil {
			for _, step := range value.Steps {
				if step.Aside != nil {
					continue
				}
				points = append(points, map[string]any{"title": step.Title, "oneLine": step.Say, "detail": step.Goal})
				if step.Check != nil {
					questions = append(questions, map[string]any{"question": step.Check.Prompt, "answer": fmt.Sprint(step.Check.Answer)})
				}
			}
		}
	}
	if len(points) == 0 {
		for _, objective := range entry.Objectives {
			points = append(points, map[string]any{"title": objective, "oneLine": entry.Summary, "detail": ""})
		}
	}
	return map[string]any{"handout": map[string]any{
		"title": entry.Title, "summary": entry.Summary, "points": points,
		"example": nil, "mistakes": []any{}, "glossary": []any{}, "questions": questions,
	}}, nil
}
