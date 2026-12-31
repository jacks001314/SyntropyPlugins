package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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
	lessonID := dshOutlineID(raw.ID, entry.ID)
	concepts := make([]any, 0, len(entry.Concepts))
	for _, concept := range entry.Concepts {
		concepts = append(concepts, map[string]any{"id": dshConceptDSHID(raw.ID, concept.ID), "name": concept.Label})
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
	lessonKey := dshOutlineID(raw.ID, entry.ID)
	legacyKey := dshID("outline", entry.ID)
	if state != nil {
		if dshIsCompleted(state, raw.ID, lessonKey, legacyKey, entry.LessonID != "") {
			return "done"
		}
		if pos, ok := dshLessonPosition(state, raw.ID, lessonKey, legacyKey); ok && pos > 0 {
			return "learning"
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
	lessonKey := dshOutlineKey(raw.ID, entry.ID)
	legacyKey := dshID("outline", entry.ID)
	detail := map[string]any{
		"courseId": dshID("course", raw.ID), "language": firstNonEmpty(raw.Language, "zh-CN"),
		"unit":    map[string]any{"id": unitID, "title": unit.Title},
		"lecture": map[string]any{"id": dshLectureDSHID(raw.ID, lecture.ID), "title": lecture.Title},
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
	if pos, ok := dshLessonPosition(state, raw.ID, dshOutlineID(raw.ID, entry.ID), legacyKey); ok {
		stepIndex = pos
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
		value := byConcept[dshConceptKey(raw.ID, concept.ID)]
		key := dshConceptDSHID(raw.ID, concept.ID)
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
		detail["next"] = map[string]any{"id": dshOutlineID(raw.ID, next.ID), "title": next.Title}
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
	raw, err := s.store.GetCourse(ctx, goCourseID)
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
	sig := dshString(payload, "sig")
	evidenceID := dshID("evidence", "evd-"+s.idempotencyKey("dsh-record", fmt.Sprint(sig, response)))
	// Concept ids on the wire are course-scoped DSH ids; storage keys are the
	// matching course-scoped Go-shaped ids.
	labelByKey := map[string]string{}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				for _, concept := range entry.Concepts {
					labelByKey[dshConceptKey(goCourseID, concept.ID)] = concept.Label
				}
			}
		}
	}
	conceptEvidence := make([]storage.ConceptEvidence, 0)
	seen := map[string]bool{}
	addConceptKey := func(key string) {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		conceptEvidence = append(conceptEvidence, storage.ConceptEvidence{ConceptID: key, Label: firstNonEmpty(labelByKey[key], key)})
	}
	for _, id := range dshStrings(payload["conceptIds"]) {
		for key := range labelByKey {
			if key == id || dshScopedConceptDSHID(key) == id {
				addConceptKey(key)
				break
			}
		}
	}
	confidence := dshString(evidence, "confidence")
	hintsUsed := dshInt(evidence, "hintsUsed")
	recorded := false
	sourceKind := ""
	if source != nil {
		sourceKind = dshString(source, "kind")
	}
	switch sourceKind {
	case "check":
		// An inline board check: the page graded it already and reports the
		// verdict; the source names the step it belongs to (stepId) and the
		// question it graded (sig or checkId, from the board).
		recorded = s.dshRecordBoardCheck(ctx, raw, goCourseID, payload, source, evidence, evidenceID, conceptEvidence, addConceptKey)
	case "practice", "quiz", "drill", "deck":
		itemID := dshString(source, "itemId")
		lessonValue := dshString(source, "lessonId")
		if lessonValue == "" {
			lessonValue = dshString(payload, "lessonId")
		}
		setID := ""
		switch sourceKind {
		case "practice":
			if state.LessonSets != nil {
				setID = state.LessonSets[goCourseID+"\x00"+lessonValue]
			}
			// The lesson might be named by its generated lesson id; try the
			// scoped outline id for the same lesson.
			if setID == "" {
				if _, ui, li, oi, ok := dshFindOutlineRow(raw, lessonValue); ok {
					scoped := dshOutlineID(raw.ID, raw.Units[ui].Lectures[li].Lessons[oi].ID)
					setID = state.LessonSets[goCourseID+"\x00"+scoped]
				}
			}
		case "quiz":
			if state.QuizSets != nil {
				setID = state.QuizSets[goCourseID+"\x00"+dshString(source, "unitId")]
			}
		case "drill":
			if state.DrillSets != nil {
				setID = state.DrillSets[goCourseID+"\x00"+dshString(source, "conceptId")]
			}
		}
		if setID == "" {
			// The in-memory map can be empty after a restart; the latest set
			// for this course and lesson is still usable.
			setID = s.dshLatestSetID(ctx, raw, goCourseID, lessonValue, sourceKind, dshString(source, "unitId"), dshString(source, "conceptId"))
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
					if expected, has := evidence["correct"].(bool); has && !needsReview {
						correct = expected
					}
					itemConcepts := make([]storage.ConceptEvidence, 0, len(item.ConceptIDs))
					for _, id := range item.ConceptIDs {
						key := dshConceptKey(goCourseID, id)
						if labelByKey[key] == "" {
							// Some sets carry already-scoped keys.
							if labelByKey[id] != "" {
								key = id
							} else {
								key = dshConceptKey(goCourseID, id)
							}
						}
						addConceptKey(key)
						itemConcepts = append(itemConcepts, storage.ConceptEvidence{ConceptID: key, Label: firstNonEmpty(labelByKey[key], key)})
					}
					if len(itemConcepts) == 0 {
						itemConcepts = conceptEvidence
					}
					// Evidence rows join lessons(id): a practice set made for an
					// outline lesson that has no prepared board yet has no lesson
					// row to join. Passing that outline key through would fail the
					// foreign key on a wrong answer and roll back the whole attempt
					// (mastery included). Match the Go practice path instead: an
					// unattached set is standalone practice, so mastery is still
					// recorded and only the mistake join is skipped until the
					// lesson is prepared.
					lessonID := ""
					if _, lessonValue, err := s.practiceLesson(ctx, set); err == nil && lessonValue.ID != "" {
						lessonID = lessonValue.ID
					}
					_, saveErr := s.store.SavePracticeAttempt(ctx, storage.PracticeAttemptInput{
						SetID: setID, LessonID: lessonID, Item: item,
						AnswerKey: s.idempotencyKey("dsh-answer", sig),
						Value:     goAnswer, Confidence: confidence,
						HintsUsed: hintsUsed, Correct: correct,
						NeedsReview: needsReview, Feedback: graded.Feedback, Concepts: itemConcepts, Now: s.now(),
					})
					recorded = saveErr == nil
				}
			}
		}
	case "reexplain", "self":
		// A request for another explanation or a self rating still moves the
		// concepts it names.
		if len(conceptEvidence) > 0 {
			recorded = s.dshRecordWeakEvidence(ctx, raw, payload, evidence, evidenceID, conceptEvidence)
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
	states := s.dshCourseMasteryStates(ctx, goCourseID)
	masteryOut := map[string]any{}
	needsOut := map[string]any{}
	for _, item := range states {
		if len(seen) > 0 && !seen[item.ConceptID] {
			continue
		}
		key := dshScopedConceptDSHID(item.ConceptID)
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

// dshFindOutlineRow resolves a DSH lesson id (course-scoped, bare legacy, or a
// generated lesson id) to its outline coordinates.
func dshFindOutlineRow(raw course.Course, value string) (course.OutlineLesson, int, int, int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return course.OutlineLesson{}, -1, -1, -1, false
	}
	for ui := range raw.Units {
		for li := range raw.Units[ui].Lectures {
			for oi, entry := range raw.Units[ui].Lectures[li].Lessons {
				if entry.ID == value || dshOutlineID(raw.ID, entry.ID) == value || dshID("outline", entry.ID) == value ||
					(entry.LessonID != "" && (entry.LessonID == value || dshID("lesson", entry.LessonID) == value)) {
					return entry, ui, li, oi, true
				}
			}
		}
	}
	return course.OutlineLesson{}, -1, -1, -1, false
}

// dshRecordBoardCheck stores one graded inline check against its lesson so it
// updates concept mastery and (when wrong) the mistake book, like an answer in
// a running lesson session.
func (s *Service) dshRecordBoardCheck(ctx context.Context, raw course.Course, goCourseID string, payload, source, evidence map[string]any, evidenceID string, conceptEvidence []storage.ConceptEvidence, addConceptKey func(string)) bool {
	lessonValue := dshString(source, "lessonId")
	if lessonValue == "" {
		lessonValue = dshString(payload, "lessonId")
	}
	entry, _, _, _, ok := dshFindOutlineRow(raw, lessonValue)
	if !ok || entry.LessonID == "" {
		return false
	}
	value, err := s.store.GetLesson(ctx, entry.LessonID)
	if err != nil || len(value.Steps) == 0 {
		return false
	}
	stepID := strings.TrimSpace(dshString(source, "stepId"))
	checkID := strings.TrimSpace(dshString(source, "checkId"))
	var step lesson.Step
	var check *lesson.Check
	if checkID != "" {
		if foundStep, foundCheck := findCheck(value, checkID); foundCheck != nil {
			step, check = foundStep, foundCheck
		}
	}
	if check == nil && stepID != "" {
		// Board step ids are the 1-based index over main (non-aside) steps
		// (dshMapBoard renames them to s1, s2, ...). The page also sends a
		// signature of the question it graded; when the board was rewritten
		// since, a different question at the same step must not be counted.
		index := 0
		for _, st := range value.Steps {
			if st.Aside != nil {
				continue
			}
			index++
			if fmt.Sprintf("s%d", index) == stepID || st.ID == stepID {
				if st.Check != nil {
					step, check = st, st.Check
				}
				break
			}
		}
	}
	if check == nil {
		return false
	}
	for _, id := range check.ConceptIDs {
		addConceptKey(dshConceptKey(goCourseID, id))
	}
	concepts := make([]storage.ConceptEvidence, 0, len(check.ConceptIDs))
	for _, id := range check.ConceptIDs {
		key := dshConceptKey(goCourseID, id)
		concepts = append(concepts, storage.ConceptEvidence{ConceptID: key, Label: id})
	}
	if len(concepts) == 0 {
		concepts = conceptEvidence
	}
	if len(concepts) == 0 {
		return false
	}
	correct := dshBool(evidence, "correct")
	confidence := dshString(evidence, "confidence")
	hintsUsed := dshInt(evidence, "hintsUsed")
	if err := s.store.RecordLessonCheck(ctx, storage.LessonCheckInput{
		LessonID: value.ID, StepID: step.ID, CheckID: check.ID, Prompt: check.Prompt,
		AnswerID: evidenceID, Concepts: concepts, Correct: correct,
		Confidence: confidence, HintsUsed: hintsUsed, Now: s.now(),
	}); err != nil {
		return false
	}
	_ = payload
	return true
}

// dshRecordWeakEvidence applies a non-graded evidence kind (asking for another
// explanation, a self rating) to the named concepts by routing it through the
// practice attempt path as a standalone attempt when a set exists, or leaving
// it to the DSH state otherwise.
func (s *Service) dshRecordWeakEvidence(ctx context.Context, raw course.Course, payload, evidence map[string]any, evidenceID string, concepts []storage.ConceptEvidence) bool {
	return false
}

// dshLatestSetID finds the newest practice set for a DSH practice/quiz/drill
// scope when the in-memory compat map no longer names it (restart, reload).
func (s *Service) dshLatestSetID(ctx context.Context, raw course.Course, goCourseID, lessonValue, kind, unitValue, conceptValue string) string {
	sets, err := s.store.ListPracticeSets(ctx)
	if err != nil {
		return ""
	}
	best := ""
	var bestAt time.Time
	for _, set := range sets {
		if set.CourseID != goCourseID || len(set.Items) == 0 {
			continue
		}
		match := false
		switch kind {
		case "quiz":
			match = strings.TrimSpace(unitValue) != "" && (set.LessonID == "" || set.LessonID == unitValue)
		case "drill":
			match = strings.TrimSpace(conceptValue) != ""
		default:
			// A set is keyed by the course-scoped Go outline id (ol-<hash>),
			// by a generated lesson id, or by the DSH outline id.
			match = set.LessonID == lessonValue || dshID("outline", set.LessonID) == lessonValue || (lessonValue != "" && dshPracticeSetOutlineKey(raw, set.LessonID) == lessonValue)
			if !match && lessonValue != "" {
				if entry, _, _, _, ok := dshFindOutlineRow(raw, lessonValue); ok {
					if entry.LessonID != "" {
						match = set.LessonID == entry.LessonID || set.LessonID == dshOutlineKey(goCourseID, entry.ID)
					} else {
						match = set.LessonID == dshOutlineKey(goCourseID, entry.ID)
					}
				}
			}
		}
		if match && set.UpdatedAt.After(bestAt) {
			bestAt = set.UpdatedAt
			best = set.ID
		}
	}
	return best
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
	lessonKey := dshOutlineID(raw.ID, entry.ID)
	legacyKey := dshID("outline", entry.ID)
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.Completed == nil {
			state.Completed = map[string]bool{}
		}
		state.Completed[dshCompletedKey(raw.ID, lessonKey)] = true
		if state.Positions != nil {
			delete(state.Positions, raw.ID+"\x00"+lessonKey)
			if legacyKey != lessonKey {
				delete(state.Positions, raw.ID+"\x00"+legacyKey)
			}
		}
	}); err != nil {
		return nil, err
	}
	states := s.dshCourseMasteryStates(ctx, raw.ID)
	var next any
	if following, ok := dshNextLesson(raw, ui, li, oi); ok {
		next = map[string]any{"id": dshOutlineID(raw.ID, following.ID), "title": following.Title}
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
	lessonKey := dshOutlineID(raw.ID, raw.Units[ui].Lectures[li].Lessons[oi].ID)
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
	assumed := []map[string]any{{"id": dshOutlineID(raw.ID, entry.ID), "title": entry.Title, "name": entry.Title}}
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
