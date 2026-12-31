package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/flashcard"
	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/mastery"
	"ai_teacher_board/internal/practice"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func dshEmptyMap() map[string]any { return map[string]any{} }

func dshOptionID(index int) string {
	if index < 0 || index > 25 {
		return ""
	}
	return string(rune('a' + index))
}

func dshToAny(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return out
}

func dshMapHas(object map[string]any, key string) bool {
	if object == nil {
		return false
	}
	_, ok := object[key]
	return ok
}

func dshHeader(object map[string]any) map[string]any {
	return map[string]any{"version": Version, "name": "AI 教师黑板"}
}

func dshCourseScope(raw course.Course) string {
	if strings.EqualFold(raw.Scope, "system") || strings.EqualFold(raw.Settings.Size, "system") || len(raw.Skeleton) > 0 {
		return "system"
	}
	return ""
}

func dshMapSettings(s course.Settings) map[string]any {
	return map[string]any{
		"timeline": s.Timeline, "size": s.Size, "weeklyMinutes": s.WeeklyMinutes,
		"deadline": s.Deadline, "studyDays": append([]int{}, s.StudyDays...),
	}
}

func dshMapProject(p course.Project, raw course.Course, unitID string) map[string]any {
	milestones := make([]any, 0, len(p.Milestones))
	for i, item := range p.Milestones {
		id := item.ID
		if strings.TrimSpace(id) == "" {
			id = fmt.Sprintf("m%d", i+1)
		}
		milestones = append(milestones, map[string]any{"id": id, "title": item.Title, "detail": item.Detail})
	}
	rubric := make([]any, 0, len(p.Rubric))
	for i, item := range p.Rubric {
		id := item.ID
		if strings.TrimSpace(id) == "" {
			id = fmt.Sprintf("r%d", i+1)
		}
		rubric = append(rubric, map[string]any{"id": id, "criterion": item.Criterion, "points": item.Points, "detail": item.Detail})
	}
	files := make([]any, 0, len(p.StarterFiles))
	seen := map[string]bool{}
	for _, path := range p.StarterFiles {
		path = strings.TrimSpace(path)
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		content := ""
		if p.StarterFileContents != nil {
			content = p.StarterFileContents[path]
		}
		files = append(files, map[string]any{"path": path, "content": content})
	}
	for path, content := range p.StarterFileContents {
		if seen[path] {
			continue
		}
		files = append(files, map[string]any{"path": path, "content": content})
	}
	unitKey := ""
	if p.UnitID != "" {
		for i, unit := range raw.Units {
			if unit.ID == p.UnitID {
				unitKey = dshUnitKey(raw, unit, i)
				break
			}
		}
		if unitKey == "" {
			for _, planned := range raw.Skeleton {
				if planned.ID == p.UnitID || rawProjectSkeletonUnitID(raw, p.UnitID) == planned.ID {
					unitKey = dshUnitDSHID(raw.ID, planned.ID)
					break
				}
			}
		}
	}
	if unitKey == "" && unitID != "" {
		unitKey = unitID
	}
	return map[string]any{
		"id": dshID("project", p.ID), "title": p.Title, "kind": p.Kind, "brief": p.Brief,
		"skills": append([]string{}, p.Skills...), "milestones": milestones, "rubric": rubric,
		"starterFiles": files, "unitId": unitKey,
	}
}

func rawProjectSkeletonUnitID(raw course.Course, projectUnitID string) string {
	for i, planned := range raw.Skeleton {
		if fmt.Sprintf("unt-%d", i+1) == projectUnitID {
			return planned.ID
		}
	}
	return projectUnitID
}

func (s *Service) dshMapCourse(ctx context.Context, raw course.Course) (map[string]any, error) {
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	meta := state.CourseMeta[raw.ID]
	status := raw.Status
	archived := dshBool(meta, "archived")
	if status == "archived" {
		archived = true
		status = "ready"
		if value, ok := meta["status"].(string); ok && value != "" && value != "archived" {
			status = value
		}
	} else if value, ok := meta["status"].(string); ok && status == "ready" {
		// A ready course with archived metadata is unarchived only after an
		// explicit update; the course status itself is the source of truth.
		_ = value
	}
	materialIds := make([]string, 0, len(raw.Materials))
	for _, material := range raw.Materials {
		if material.ID != "" {
			materialIds = append(materialIds, dshID("material", material.ID))
		}
	}
	units := make([]any, 0, len(raw.Units))
	boards := make([]any, 0)
	for ui, unit := range raw.Units {
		lectures := make([]any, 0, len(unit.Lectures))
		for _, lecture := range unit.Lectures {
			lessons := make([]any, 0, len(lecture.Lessons))
			for _, entry := range lecture.Lessons {
				lessonID := dshOutlineID(raw.ID, entry.ID)
				if entry.LessonID != "" {
					// Keep the outline id: an attached generated lesson stays
					// addressable from the course outline and DSH routes.
					boards = append(boards, lessonID)
				}
				concepts := make([]any, 0, len(entry.Concepts))
				for _, concept := range entry.Concepts {
					concepts = append(concepts, map[string]any{"id": dshConceptDSHID(raw.ID, concept.ID), "name": concept.Label})
				}
				sources := []any{}
				requires := []string{}
				terms := []string{}
				if state.OutlineMeta != nil {
					if metaRow, ok := state.OutlineMeta[raw.ID][lessonID]; ok {
						if value := metaRow["sources"]; value != nil {
							sources = dshSlice(value)
						}
						if value := metaRow["requires"]; value != nil {
							requires = dshStrings(value)
						}
						if value := metaRow["terms"]; value != nil {
							terms = dshStrings(value)
						}
					}
				}
				lessonMap := map[string]any{
					"id": lessonID, "title": entry.Title, "summary": entry.Summary,
					"objectives": append([]string{}, entry.Objectives...), "concepts": concepts,
					"estMinutes": entry.EstimatedMinutes, "kind": entry.Kind, "depth": entry.Depth,
					"sources": sources, "requires": requires, "terms": terms,
				}
				if lessonMap["estMinutes"] == 0 {
					lessonMap["estMinutes"] = 15
				}
				if lessonMap["kind"] == "" {
					lessonMap["kind"] = "lesson"
				}
				lessons = append(lessons, lessonMap)
			}
			lectures = append(lectures, map[string]any{
				"id": dshLectureDSHID(raw.ID, lecture.ID), "title": lecture.Title, "summary": lecture.Summary, "lessons": lessons,
			})
		}
		unitID := dshUnitKey(raw, unit, ui)
		unitMap := map[string]any{
			"id": unitID, "title": unit.Title, "summary": unit.Summary,
			"objectives": append([]string{}, unit.Objectives...), "lectures": lectures,
		}
		if unit.Title != "" && strings.Contains(strings.ToLower(unit.Title), "先修") {
			unitMap["prerequisite"] = true
		}
		units = append(units, unitMap)
	}
	skeletonUnits := make([]any, 0, len(raw.Skeleton))
	for _, planned := range raw.Skeleton {
		skeletonUnits = append(skeletonUnits, map[string]any{
			"id": dshUnitDSHID(raw.ID, planned.ID), "title": planned.Title, "summary": planned.Summary,
			"objectives": append([]string{}, planned.Objectives...), "points": append([]string{}, planned.Points...),
			"lessons": planned.Lessons,
		})
	}
	projects := make([]any, 0, len(raw.Projects))
	for _, project := range raw.Projects {
		projects = append(projects, dshMapProject(project, raw, ""))
	}
	intakeQuestions := make([]any, 0)
	answers := map[string]any{}
	if raw.Intake != nil {
		for _, question := range raw.Intake.Questions {
			options := make([]any, 0, len(question.Options))
			for _, option := range question.Options {
				options = append(options, map[string]any{"id": option.ID, "label": option.Label, "detail": option.Detail})
			}
			intakeQuestions = append(intakeQuestions, map[string]any{
				"id": question.ID, "prompt": question.Prompt, "topic": question.Topic, "multi": question.Multi, "options": options,
			})
		}
		for id, answer := range raw.Intake.Answers {
			answers[id] = map[string]any{"choice": append([]string{}, answer.Choice...), "other": answer.Other}
		}
	}
	assumed := state.Assumed[raw.ID]
	if assumed == nil {
		assumed = []map[string]any{}
	}
	tocSkips := state.TOCSkips[raw.ID]
	if tocSkips == nil {
		tocSkips = []any{}
	}
	courseMap := map[string]any{
		"id": dshID("course", raw.ID), "title": raw.Title, "subtitle": raw.Subtitle, "emoji": raw.Emoji,
		"summary": raw.Summary, "goal": raw.Goal, "language": raw.Language, "level": raw.Level,
		"status": status, "archived": archived, "scope": dshCourseScope(raw), "settings": dshMapSettings(raw.Settings),
		"materialIds": materialIds, "units": units, "skeleton": map[string]any{"units": skeletonUnits},
		"assumed": assumed, "projects": projects, "sheets": dshMapSheets(raw.Sheets, raw),
		"intake":    map[string]any{"questionnaire": map[string]any{"questions": intakeQuestions}, "answers": answers},
		"createdAt": raw.CreatedAt, "updatedAt": raw.UpdatedAt, "tocSkips": tocSkips,
	}
	return map[string]any{
		"course": courseMap,
		"intake": map[string]any{
			"questionnaire": map[string]any{"questions": intakeQuestions},
			"answers":       answers,
		},
		"ready": map[string]any{"boards": boards},
	}, nil
}

func dshMapSheets(sheets []course.CheatSheet, raw course.Course) map[string]any {
	return map[string]any{"count": len(sheets)}
}

func dshMapProgress(ctx context.Context, raw course.Course, lessons []storage.LessonSummary, states []mastery.State, state *dshCompatState) map[string]any {
	byOutline := map[string]storage.LessonSummary{}
	for _, item := range lessons {
		if item.CourseID == raw.ID {
			byOutline[item.ID] = item
		}
	}
	progressLessons := map[string]any{}
	var boards []any
	var practice []any
	completed := 0
	total := 0
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				total++
				lessonID := dshOutlineID(raw.ID, entry.ID)
				legacyID := dshID("outline", entry.ID)
				status := "new"
				stepIndex := 0
				if summary, ok := byOutline[entry.LessonID]; ok && entry.LessonID != "" {
					if summary.ActiveSessionID != "" {
						status = "learning"
					} else if summary.CompletedSessions > 0 {
						status = "done"
					}
				}
				if state != nil {
					if pos, ok := dshLessonPosition(state, raw.ID, lessonID, legacyID); ok && pos > 0 {
						stepIndex = pos
					}
					if status != "learning" && dshIsCompleted(state, raw.ID, lessonID, legacyID, entry.LessonID != "") {
						status = "done"
					}
				}
				if status == "done" {
					completed++
				}
				progressLessons[lessonID] = map[string]any{"status": status, "stepIndex": stepIndex}
				if entry.LessonID != "" {
					boards = append(boards, lessonID)
				}
			}
		}
	}
	concepts := map[string]any{}
	knownKeys := map[string]bool{}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				for _, concept := range entry.Concepts {
					knownKeys[dshConceptKey(raw.ID, concept.ID)] = true
				}
			}
		}
	}
	for _, m := range states {
		if len(knownKeys) > 0 && !knownKeys[m.ConceptID] {
			continue
		}
		concepts[dshScopedConceptDSHID(m.ConceptID)] = dshMapMastery(m)
	}
	type projStatus struct {
		Count int
		Pass  bool
	}
	projects := map[string]any{}
	for _, item := range raw.Projects {
		projects[dshID("project", item.ID)] = map[string]any{"status": "open", "submissions": 0}
	}
	return map[string]any{
		"courseId":      dshID("course", raw.ID),
		"lessons":       progressLessons,
		"concepts":      concepts,
		"projects":      projects,
		"reviews":       map[string]any{},
		"practice":      map[string]any{},
		"total":         total,
		"done":          completed,
		"boards":        boards,
		"practiceReady": practice,
	}
}

func dshMapMastery(state mastery.State) map[string]any {
	proofCount := state.Correct
	history := make([]any, 0)
	if state.Attempts > 0 {
		history = append(history, map[string]any{
			"kind": "practice", "score": map[bool]float64{true: 1, false: 0}[state.Correct > 0],
			"at": state.UpdatedAt, "pKnown": state.PKnown,
		})
	}
	return map[string]any{
		"id": dshScopedConceptDSHID(state.ConceptID), "name": state.Label, "pKnown": state.PKnown,
		"attempts": state.Attempts, "correct": state.Correct, "streak": state.Streak,
		"fragile": state.Fragile, "reexplains": 0,
		"proof":      map[string]any{"count": proofCount, "first": state.LastSeen, "last": state.LastSeen, "questions": []any{}, "written": false},
		"lastSeenAt": state.LastSeen, "misconceptions": append([]string{}, state.Misconceptions...), "history": history,
	}
}

func dshMapMasteryNeeds(state mastery.State) map[string]any {
	if state.PKnown < 0.9 {
		return nil
	}
	return map[string]any{"answers": 1, "laterDay": true, "written": true, "other": false}
}

func dshRecommendation(states []mastery.State) map[string]any {
	if len(states) == 0 {
		return map[string]any{"action": "advance", "conceptIds": []string{}, "reason": "no-evidence"}
	}
	action := "advance"
	reason := "on-track"
	ids := make([]string, 0)
	for _, st := range states {
		if len(st.Misconceptions) > 0 && st.PKnown < 0.9 {
			action, reason = "remediate", "misconception"
			ids = append(ids, dshScopedConceptDSHID(st.ConceptID))
		}
	}
	if action == "advance" {
		for _, st := range states {
			if st.Attempts > 0 && st.PKnown < 0.4 {
				action, reason = "remediate", "low-mastery"
				ids = append(ids, dshScopedConceptDSHID(st.ConceptID))
			}
		}
	}
	if action == "advance" {
		for _, st := range states {
			if st.PKnown < 0.7 || st.Fragile > st.Correct/2 {
				action, reason = "review", "fragile"
				ids = append(ids, dshScopedConceptDSHID(st.ConceptID))
			}
		}
	}
	if action == "advance" {
		allSolid := true
		for _, st := range states {
			if st.PKnown < 0.9 || st.Attempts == 0 {
				allSolid = false
				break
			}
		}
		if allSolid {
			action, reason = "challenge", "solid"
			for _, st := range states {
				ids = append(ids, dshScopedConceptDSHID(st.ConceptID))
			}
		}
	}
	if action == "advance" && ids == nil {
		ids = []string{}
	}
	return map[string]any{"action": action, "conceptIds": ids, "reason": reason}
}

func dshMapCourseSummary(ctx context.Context, raw course.Course, s *Service) map[string]any {
	state, _ := s.getDSHState(ctx)
	lessons, _ := s.store.ListLessons(ctx, "")
	states, _ := s.store.ListMastery(ctx)
	progressMap := dshMapProgress(ctx, raw, lessons, states, state)
	total, _ := progressMap["total"].(int)
	done, _ := progressMap["done"].(int)
	percent := 0
	if total > 0 {
		percent = (done*100 + total/2) / total
	}
	minutesLeft := 0
	var next map[string]any
	status := raw.Status
	archived := false
	if state != nil {
		archived = dshBool(state.CourseMeta[raw.ID], "archived")
	}
	if status == "archived" {
		archived = true
		status = "ready"
	}
	if status == "ready" {
		for _, unit := range raw.Units {
			for _, lecture := range unit.Lectures {
				for _, entry := range lecture.Lessons {
					lid := dshOutlineID(raw.ID, entry.ID)
					p, _ := progressMap["lessons"].(map[string]any)[lid].(map[string]any)
					if p == nil || p["status"] != "done" {
						if next == nil {
							next = map[string]any{"lessonId": lid, "title": entry.Title, "unit": unit.Title, "lecture": lecture.Title}
						}
						m := entry.EstimatedMinutes
						if m <= 0 {
							m = 15
						}
						minutesLeft += m
					}
				}
			}
		}
	}
	return map[string]any{
		"id": dshID("course", raw.ID), "title": raw.Title, "subtitle": raw.Subtitle, "emoji": raw.Emoji,
		"status": status, "archived": archived, "language": raw.Language, "createdAt": raw.CreatedAt, "updatedAt": raw.UpdatedAt,
		"progress": map[string]any{"total": total, "done": done, "percent": percent, "minutesLeft": minutesLeft},
		"next":     next,
	}
}

func dshMapCheck(check *lesson.Check, state *dshCompatState, courseID string) map[string]any {
	if check == nil {
		return nil
	}
	options := make([]any, 0, len(check.Options))
	for i, text := range check.Options {
		options = append(options, map[string]any{"id": dshOptionID(i), "text": text})
	}
	answer := dshAnswerToDSH(check.Answer, check.Kind, len(check.Options))
	concepts := make([]string, 0, len(check.ConceptIDs))
	for _, id := range check.ConceptIDs {
		concepts = append(concepts, dshConceptDSHID(courseID, id))
	}
	result := map[string]any{
		"id": check.ID, "kind": check.Kind, "prompt": check.Prompt, "options": options, "answer": answer,
		"tolerance": check.Tolerance, "unit": check.Unit, "rubric": append([]string{}, check.Rubric...),
		"difficulty": check.Difficulty, "hints": append([]string{}, check.Hints...), "explanation": check.Explanation,
		"conceptIds": concepts,
	}
	return result
}

func dshAnswerToDSH(answer any, kind string, optionCount int) any {
	if kind == "choice" {
		switch v := answer.(type) {
		case float64:
			return dshOptionID(int(v))
		case int:
			return dshOptionID(v)
		case string:
			if len([]rune(v)) == 1 {
				return strings.ToLower(v)
			}
		}
	}
	if kind == "multi" {
		items := dshSlice(answer)
		out := make([]string, 0, len(items))
		for _, item := range items {
			switch v := item.(type) {
			case float64:
				out = append(out, dshOptionID(int(v)))
			case int:
				out = append(out, dshOptionID(v))
			case string:
				out = append(out, strings.ToLower(v))
			}
		}
		return out
	}
	return answer
}

func dshDSHAnswerToGo(answer any, kind string, optionCount int) any {
	if kind == "choice" {
		if text, ok := answer.(string); ok {
			text = strings.TrimSpace(strings.ToLower(text))
			if len([]rune(text)) == 1 {
				r := []rune(text)[0]
				if r >= 'a' && r <= 'z' {
					return int(r - 'a')
				}
			}
		}
	}
	if kind == "multi" {
		items := dshSlice(answer)
		out := make([]any, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok && len([]rune(strings.ToLower(text))) == 1 {
				r := []rune(strings.ToLower(text))[0]
				if r >= 'a' && r <= 'z' {
					out = append(out, int(r-'a'))
					continue
				}
			}
			if number, ok := item.(float64); ok {
				out = append(out, int(number))
				continue
			}
			out = append(out, item)
		}
		return out
	}
	return answer
}

func dshMapOp(op lesson.Op, idMap map[string]string) map[string]any {
	result := map[string]any{"t": op.Type}
	if op.ID != "" {
		result["id"] = op.ID
	}
	switch op.Type {
	case "p", "h", "title", "note", "missing":
		if op.Text != "" {
			result["text"] = op.Text
		}
	case "math":
		result["tex"] = op.TeX
	case "list":
		result["items"] = append([]string{}, op.Items...)
		if op.Ordered {
			result["ordered"] = true
		}
	case "table":
		rows := make([][]string, 0, len(op.Rows))
		var head []string
		if len(op.Rows) > 0 {
			head = append([]string{}, op.Rows[0]...)
			for _, row := range op.Rows[1:] {
				rows = append(rows, append([]string{}, row...))
			}
		} else {
			head = append([]string{}, op.Head...)
		}
		result["head"] = head
		result["rows"] = rows
	case "code":
		result["code"] = op.Code
		if op.Lang != "" {
			result["lang"] = op.Lang
		}
	case "mark":
		result["ref"] = op.Ref
		result["style"] = op.Style
	case "svg":
		result["svg"] = op.SVG
	case "chart", "plot", "anim":
		var raw json.RawMessage
		switch op.Type {
		case "chart":
			raw = op.Chart
		case "plot":
			raw = op.Plot
		case "anim":
			raw = op.Anim
		}
		if len(raw) > 0 {
			var value map[string]any
			if json.Unmarshal(raw, &value) == nil {
				for k, v := range value {
					if k != "t" && k != "type" {
						result[k] = v
					}
				}
			}
		}
		result["type"] = op.Type
	}
	for _, k := range []string{"caption", "tone", "at", "of", "formula"} {
		_ = k
	}
	if op.Caption != "" {
		result["caption"] = op.Caption
	}
	if op.Tone != "" {
		result["tone"] = op.Tone
	}
	if op.At != 0 {
		result["at"] = op.At
	}
	if op.Of != "" {
		result["of"] = op.Of
	}
	if op.Formula != "" {
		result["formula"] = op.Formula
	}
	return result
}

func dshMapStep(step lesson.Step, state *dshCompatState, courseID string) map[string]any {
	ops := make([]any, 0, len(step.Ops))
	for _, op := range step.Ops {
		if op.Type == "mark" {
			// Marks decorate existing ops; the DSH renderer understands them
			// directly and ref ids are left as-is.
		}
		ops = append(ops, dshMapOp(op, nil))
	}
	result := map[string]any{
		"id": step.ID, "title": step.Title, "say": step.Say, "ops": ops,
		"goal": step.Goal, "conceptIds": func() []string {
			out := make([]string, 0, len(step.ConceptIDs))
			for _, id := range step.ConceptIDs {
				out = append(out, dshConceptDSHID(courseID, id))
			}
			return out
		}(),
	}
	if step.Source != "" {
		result["source"] = step.Source
	}
	if step.Check != nil {
		result["check"] = dshMapCheck(step.Check, state, courseID)
	}
	if step.Aside != nil {
		result["aside"] = map[string]any{"anchorStepId": step.Aside.AnchorStepID, "kind": step.Aside.Kind}
	}
	return result
}

func dshMapAsides(asides []storage.LessonAside, mainIDByGo map[string]string) []any {
	out := make([]any, 0, len(asides))
	for _, aside := range asides {
		steps := make([]any, 0, len(aside.Steps))
		for _, step := range aside.Steps {
			steps = append(steps, dshMapStep(step, nil, ""))
		}
		anchor := mainIDByGo[aside.AnchorStepID]
		if anchor == "" {
			anchor = aside.AnchorStepID
		}
		item := map[string]any{
			"id": dshID("aside", aside.ID), "kind": aside.Kind, "label": aside.Label,
			"anchorStepId": anchor, "steps": steps,
		}
		if aside.Kind == "question" {
			item["question"] = aside.Label
		}
		if aside.Kind == "reexplain" {
			item["style"] = "example"
		}
		out = append(out, item)
	}
	return out
}

func dshMapBoard(value lesson.Lesson) (map[string]any, map[string]string) {
	steps := make([]any, 0)
	idMap := map[string]string{}
	index := 0
	for _, st := range value.Steps {
		if st.Aside != nil {
			continue
		}
		index++
		shortID := fmt.Sprintf("s%d", index)
		idMap[st.ID] = shortID
		copyStep := st
		copyStep.ID = shortID
		steps = append(steps, dshMapStep(copyStep, nil, value.CourseID))
	}
	return map[string]any{"steps": steps, "title": value.Title, "lessonId": dshOutlineID(value.CourseID, value.OutlineLessonID)}, idMap
}

func dshMapPracticeItem(item practice.Item, index int, state *dshCompatState, setID, courseID string) map[string]any {
	options := make([]any, 0, len(item.Options))
	for i, textValue := range item.Options {
		options = append(options, map[string]any{"id": dshOptionID(i), "text": textValue})
	}
	answer := dshAnswerToDSH(item.Answer, item.Kind, len(item.Options))
	conceptIDs := make([]string, 0, len(item.ConceptIDs))
	for _, id := range item.ConceptIDs {
		conceptIDs = append(conceptIDs, dshPracticeConceptDSHID(id))
	}
	return map[string]any{
		"id": fmt.Sprintf("i%d", index+1), "kind": item.Kind, "prompt": item.Prompt, "options": options,
		"answer": answer, "tolerance": item.Tolerance, "unit": item.Unit, "rubric": append([]string{}, item.Rubric...),
		"hints": append([]string{}, item.Hints...), "explanation": item.Explanation, "difficulty": max(1, item.Difficulty),
		"conceptIds": conceptIDs, "setId": setID, "goItemId": item.ID, "courseId": courseID,
	}
}

func dshMapPracticeSet(set practice.Set) map[string]any {
	items := make([]any, 0, len(set.Items))
	for i, item := range set.Items {
		items = append(items, dshMapPracticeItem(item, i, nil, set.ID, set.CourseID))
	}
	return map[string]any{
		"id": set.ID, "courseId": dshID("course", set.CourseID),
		"lessonId": dshID("lesson", set.LessonID), "title": set.Title, "items": items,
		"createdAt": set.CreatedAt, "updatedAt": set.UpdatedAt,
	}
}

func dshMapMaterial(record storage.MaterialRecord, state *dshCompatState) map[string]any {
	title := record.Title
	if state != nil && state.MaterialTitles != nil {
		if value := state.MaterialTitles[record.ID]; value != "" {
			title = value
		}
	}
	var folderID any
	if state != nil && state.MaterialFolders != nil {
		if value := state.MaterialFolders[record.ID]; value != "" {
			folderID = value
		}
	}
	kind := record.Kind
	if kind == "source" || kind == "" {
		kind = "text"
	}
	result := map[string]any{
		"id": dshID("material", record.ID), "title": title, "kind": kind,
		"chars": utf8.RuneCountInString(record.Content), "pages": record.Pages,
		"fileName": record.Source, "createdAt": record.CreatedAt, "folderId": folderID,
		"brief": map[string]any{"summary": record.Summary, "topics": []string{}, "suggestedGoal": record.Title},
	}
	// How many pages actually yielded text (a scan has pages but no text) and
	// whether the original PDF is kept so the page reader can render it.
	if record.Pages > 0 && state != nil {
		if ocr := state.MaterialOCR[record.ID]; ocr != nil {
			result["ocr"] = ocr
		}
	}
	if state != nil && state.MaterialOriginals != nil && state.MaterialOriginals[record.ID] > 0 {
		result["original"] = map[string]any{"bytes": state.MaterialOriginals[record.ID]}
	}
	return result
}

func dshMapDigest(item storage.StudyItem) map[string]any {
	var raw map[string]any
	_ = json.Unmarshal(item.Content, &raw)
	overview := dshString(raw, "summary")
	if overview == "" {
		overview = dshString(raw, "overview")
	}
	keyIdeas := dshStrings(raw["keyPoints"])
	if len(keyIdeas) == 0 {
		keyIdeas = dshStrings(raw["keyIdeas"])
	}
	structure := make([]any, 0)
	for _, entry := range dshSlice(raw["structure"]) {
		obj := dshMap(entry)
		heading := dshString(obj, "heading")
		points := dshStrings(obj["points"])
		if len(points) == 0 {
			points = dshStrings(obj["items"])
		}
		structure = append(structure, map[string]any{"heading": heading, "points": points})
	}
	return map[string]any{
		"overview": overview, "structure": structure, "keyIdeas": keyIdeas,
		"arguments": []any{}, "glossary": []any{}, "questions": dshStrings(raw["questions"]), "missing": []any{},
	}
}

func dshMapFlashcard(card flashcard.Card, index int) map[string]any {
	return map[string]any{
		"id": fmt.Sprintf("c%d", index+1), "front": card.Front, "back": card.Back,
		"tag": card.ConceptID, "createdAt": card.CreatedAt,
	}
}

func dshMapStudyItem(item storage.StudyItem, state *dshCompatState) map[string]any {
	raw := dshMap(item.Content)
	switch item.Kind {
	case "sheet":
		sections := make([]any, 0)
		for i, sec := range dshSlice(raw["sections"]) {
			secObj := dshMap(sec)
			items := make([]any, 0)
			for _, entry := range dshSlice(secObj["items"]) {
				if text, ok := entry.(string); ok {
					items = append(items, map[string]any{"text": text})
				} else {
					items = append(items, entry)
				}
			}
			sections = append(sections, map[string]any{
				"id": fmt.Sprintf("sec%d", i+1), "title": firstNonEmpty(dshString(secObj, "heading"), dshString(secObj, "title")),
				"items": items,
			})
		}
		ids := make([]string, 0, len(sections))
		for _, sec := range sections {
			ids = append(ids, dshString(dshMap(sec), "id"))
		}
		return map[string]any{
			"id": dshID("sheet", item.ID), "kind": "cheatsheet", "title": item.Title, "language": "zh-CN",
			"updatedAt": item.UpdatedAt, "createdAt": item.CreatedAt,
			"sheet": map[string]any{"title": item.Title, "sections": sections, "layout": map[string]any{"columns": 2, "fontSize": 12, "highlight": true, "order": ids, "hidden": []string{}}},
		}
	case "notes":
		md := dshString(raw, "markdown")
		if md == "" {
			if overview := dshString(raw, "overview"); overview != "" {
				md = overview + "\n\n"
			}
			for _, sec := range dshSlice(raw["sections"]) {
				obj := dshMap(sec)
				md += "## " + dshString(obj, "heading") + "\n\n"
				if content := dshString(obj, "content"); content != "" {
					md += content + "\n\n"
				}
				for _, point := range dshStrings(obj["items"]) {
					md += "- " + point + "\n"
				}
				md += "\n"
			}
		}
		return map[string]any{
			"id": dshID("sheet", item.ID), "kind": "notes", "title": item.Title, "language": "zh-CN",
			"updatedAt": item.UpdatedAt, "createdAt": item.CreatedAt, "markdown": md,
		}
	case "cards":
		cards := make([]any, 0)
		for i, entry := range dshSlice(raw["cards"]) {
			obj := dshMap(entry)
			cards = append(cards, map[string]any{"id": fmt.Sprintf("c%d", i+1), "front": dshString(obj, "front"), "back": dshString(obj, "back")})
		}
		return map[string]any{
			"id": dshID("deck", item.ID), "kind": "cards", "title": item.Title, "language": "zh-CN",
			"updatedAt": item.UpdatedAt, "createdAt": item.CreatedAt, "cards": cards, "srs": map[string]any{},
		}
	case "quiz":
		items := make([]any, 0)
		for i, entry := range dshSlice(raw["items"]) {
			obj := dshMap(entry)
			opts := dshStrings(obj["options"])
			dshOpts := make([]any, 0, len(opts))
			for oi, text := range opts {
				dshOpts = append(dshOpts, map[string]any{"id": dshOptionID(oi), "text": text})
			}
			items = append(items, map[string]any{
				"id": fmt.Sprintf("i%d", i+1), "kind": dshString(obj, "kind"), "prompt": dshString(obj, "prompt"),
				"options": dshOpts, "answer": dshAnswerToDSH(obj["answer"], dshString(obj, "kind"), len(opts)),
				"hints": dshStrings(obj["hints"]), "explanation": dshString(obj, "explanation"), "conceptIds": []string{},
			})
		}
		return map[string]any{
			"id": dshID("deck", item.ID), "kind": "quiz", "title": item.Title, "language": "zh-CN",
			"updatedAt": item.UpdatedAt, "createdAt": item.CreatedAt, "items": items,
		}
	case "short":
		board := dshMapRawBoard(raw["steps"])
		return map[string]any{
			"id": dshID("short", item.ID), "kind": "short", "title": item.Title, "language": "zh-CN",
			"updatedAt": item.UpdatedAt, "createdAt": item.CreatedAt, "board": map[string]any{"steps": board},
		}
	default:
		return map[string]any{"id": item.ID, "kind": item.Kind, "title": item.Title}
	}
}

func dshMapErrors(errorMap map[string]any) map[string]any {
	return map[string]any{"ok": false, "error": errorMap}
}

// dshMapRawBoard converts stored Go lesson steps (whose ops carry a "type"
// key) into the DSH board step shape (ids s1.. and ops with "t").
func dshMapRawBoard(stepsValue any) []any {
	encoded, err := json.Marshal(stepsValue)
	if err != nil {
		return []any{}
	}
	var steps []lesson.Step
	if json.Unmarshal(encoded, &steps) != nil {
		return []any{}
	}
	board, _ := dshMapBoard(lesson.Lesson{Steps: steps})
	out, _ := board["steps"].([]any)
	return out
}
