package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/exam"
	storage "ai_teacher_board/internal/storage/sqlite"
)

// ── projects ───────────────────────────────────────────────────────────────

func dshMapProjectSubmission(sub storage.ProjectSubmission) map[string]any {
	review := sub.Review
	scores := make([]any, 0, len(review.Scores))
	for _, score := range review.Scores {
		scores = append(scores, map[string]any{
			"criterionId": score.CriterionID, "criterion": score.Criterion,
			"points": score.Points, "max": score.Max, "comment": score.Comment,
		})
	}
	strengths := append([]string{}, review.Strengths...)
	nextSteps := append([]string{}, review.NextSteps...)
	if strengths == nil {
		strengths = []string{}
	}
	if nextSteps == nil {
		nextSteps = []string{}
	}
	return map[string]any{
		"at": sub.CreatedAt, "notes": sub.Notes,
		"review": map[string]any{
			"total": review.Total, "max": review.Max, "summary": review.Summary,
			"scores": scores, "strengths": strengths, "nextSteps": nextSteps,
		},
	}
}

func (s *Service) dshProjectEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "project/get":
		courseValue, err := dshRequireID(payload, "courseId", "课程")
		if err != nil {
			return nil, err
		}
		goCourse, err := s.resolveCourseID(ctx, courseValue)
		if err != nil {
			return nil, err
		}
		raw, err := s.store.GetCourse(ctx, goCourse)
		if err != nil {
			return nil, err
		}
		projectValue := strings.TrimSpace(dshString(payload, "projectId"))
		request := map[string]any{"courseId": goCourse}
		if projectValue != "" {
			_, project, resolveErr := s.resolveProject(ctx, goCourse, projectValue)
			if resolveErr != nil {
				return nil, resolveErr
			}
			request["projectId"] = project.ID
		}
		response, err := s.callTeacher(ctx, "teacher.project_get", request)
		if err != nil {
			return nil, err
		}
		var project course.Project
		if encoded, marshalErr := json.Marshal(response["project"]); marshalErr == nil {
			_ = json.Unmarshal(encoded, &project)
		}
		submissions := make([]any, 0)
		for _, value := range dshSlice(response["submissions"]) {
			row := dshMap(value)
			if row == nil {
				continue
			}
			var sub storage.ProjectSubmission
			if encoded, mergeErr := json.Marshal(row); mergeErr == nil && json.Unmarshal(encoded, &sub) == nil {
				submissions = append(submissions, dshMapProjectSubmission(sub))
			}
		}
		language := raw.Language
		if language == "" {
			language = "zh-CN"
		}
		return map[string]any{
			"project":     dshMapProject(project, raw, ""),
			"language":    language,
			"workspace":   nil,
			"submissions": submissions,
		}, nil
	case "project/open":
		return map[string]any{"path": "", "prompt": ""}, nil
	case "project/submit":
		courseValue, err := dshRequireID(payload, "courseId", "课程")
		if err != nil {
			return nil, err
		}
		goCourse, err := s.resolveCourseID(ctx, courseValue)
		if err != nil {
			return nil, err
		}
		projectValue := strings.TrimSpace(dshString(payload, "projectId"))
		if projectValue == "" {
			return nil, dshErr("invalid", "缺少项目 id")
		}
		_, project, err := s.resolveProject(ctx, goCourse, projectValue)
		if err != nil {
			return nil, err
		}
		notes := bounded(strings.TrimSpace(dshString(payload, "notes")), 6000)
		response, err := s.callTeacher(ctx, "teacher.project_submit", map[string]any{
			"courseId": goCourse, "projectId": project.ID, "notes": notes,
		})
		if err != nil {
			return nil, err
		}
		result := map[string]any{"submission": nil}
		if rawSub := dshMap(response["submission"]); rawSub != nil {
			var sub storage.ProjectSubmission
			if encoded, mergeErr := json.Marshal(rawSub); mergeErr == nil && json.Unmarshal(encoded, &sub) == nil {
				result["submission"] = dshMapProjectSubmission(sub)
			}
		}
		return s.dshCompletedJob(ctx, "project", result), nil
	}
	return nil, dshUnsupported(endpoint)
}

// ── exams ──────────────────────────────────────────────────────────────────

func dshExamSummary(record storage.ExamRecord) map[string]any {
	courseID := ""
	if record.CourseID != "" {
		courseID = dshID("course", record.CourseID)
	}
	return map[string]any{
		"id": dshID("exam", record.ID), "title": record.Title, "day": record.Day, "courseId": courseID,
	}
}

func (s *Service) dshExamFind(ctx context.Context, value string) (storage.ExamRecord, error) {
	goID, err := s.resolveExamID(ctx, value)
	if err != nil {
		return storage.ExamRecord{}, err
	}
	exams, err := s.store.ListExams(ctx)
	if err != nil {
		return storage.ExamRecord{}, err
	}
	for _, item := range exams {
		if item.ID == goID {
			return item, nil
		}
	}
	return storage.ExamRecord{}, storage.ErrNotFound
}

func (s *Service) dshPaperTitles(ctx context.Context, ids []string) []map[string]any {
	out := make([]map[string]any, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		title := id
		kind := "text"
		if record, err := s.store.GetMaterial(ctx, id); err == nil {
			title = record.Title
			kind = record.Kind
		}
		out = append(out, map[string]any{"id": dshID("material", id), "title": title, "kind": kind})
	}
	return out
}

func (s *Service) dshExamPictures(ctx context.Context, ids []string, state *dshCompatState) []any {
	out := make([]any, 0, len(ids))
	if state == nil {
		return out
	}
	for _, rawID := range ids {
		if picture, ok := state.Pictures[rawID]; ok {
			out = append(out, picture)
			continue
		}
		for key, picture := range state.Pictures {
			if dshID("picture", key) == rawID {
				out = append(out, picture)
				break
			}
		}
	}
	return out
}

func dshExamPaperSummary(p exam.Paper, index int, state *dshCompatState) map[string]any {
	total := 0
	for _, item := range p.Items {
		total += item.Points
	}
	status := "new"
	paper := map[string]any{
		"id": dshID("paper", p.ID), "n": index, "title": p.Title, "total": total, "fullTotal": total,
		"questions": len(p.Items), "minutes": p.RequestedMinutes, "createdAt": p.CreatedAt, "status": status,
	}
	if p.StartedAt != nil {
		status = "started"
	}
	if p.FinishedAt != nil {
		status = "grading"
	}
	if state != nil && state.PaperAttempts != nil {
		if attempt := state.PaperAttempts[p.ID]; attempt != nil {
			if attempt["handedInAt"] != nil {
				if grades := dshMap(attempt["grades"]); grades != nil && len(grades) > 0 {
					status = "graded"
					if score := dshMap(attempt["score"]); score != nil {
						paper["score"] = map[string]any{"points": score["points"], "max": score["max"]}
						if within := dshMap(attempt["withinTime"]); within != nil {
							if withinScore := dshMap(within["score"]); withinScore != nil {
								paper["withinTime"] = withinScore["points"]
							}
						}
					}
				} else {
					status = "grading"
				}
			} else if status == "new" {
				status = "started"
			}
		}
	}
	paper["status"] = status
	return paper
}

func (s *Service) dshExamPapers(ctx context.Context, goExamID string, state *dshCompatState) ([]any, error) {
	papers, err := s.store.ListPapers(ctx, goExamID)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(papers))
	for index, paper := range papers {
		out = append(out, dshExamPaperSummary(paper, len(papers)-index, state))
	}
	return out, nil
}

func (s *Service) dshExamDetail(ctx context.Context, goExamID string) (map[string]any, error) {
	examRecord, err := s.dshExamFind(ctx, goExamID)
	if err != nil {
		return nil, err
	}
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	var courseInfo any
	if examRecord.CourseID != "" {
		if view, viewErr := s.courseViewByID(ctx, examRecord.CourseID); viewErr == nil {
			courseInfo = map[string]any{"id": dshID("course", view.ID), "title": view.Title, "emoji": view.Emoji}
		}
	}
	requirement := dshExamReq{}
	if state.ExamRequirements != nil {
		requirement = state.ExamRequirements[examRecord.ID]
	}
	if requirement.PictureIDs == nil {
		requirement.PictureIDs = []string{}
	}
	if requirement.MaterialIDs == nil {
		requirement.MaterialIDs = []string{}
	}
	if requirement.SampleIDs == nil {
		requirement.SampleIDs = []string{}
	}
	var structure any
	if state.ExamStructures != nil {
		if value := state.ExamStructures[examRecord.ID]; value != nil {
			structure = value
		}
	}
	var proposal any
	if state.ExamProposals != nil {
		if value := state.ExamProposals[examRecord.ID]; value != nil {
			proposal = value
		}
	}
	papers, err := s.dshExamPapers(ctx, examRecord.ID, state)
	if err != nil {
		return nil, err
	}
	var language any
	if examRecord.CourseID != "" {
		if raw, getErr := s.store.GetCourse(ctx, examRecord.CourseID); getErr == nil && raw.Language != "" {
			language = raw.Language
		}
	}
	return map[string]any{
		"exam":   dshExamSummary(examRecord),
		"course": courseInfo,
		"requirements": map[string]any{
			"text":      requirement.Text,
			"pictures":  s.dshExamPictures(ctx, requirement.PictureIDs, state),
			"materials": s.dshPaperTitles(ctx, requirement.MaterialIDs),
			"samples":   s.dshPaperTitles(ctx, requirement.SampleIDs),
		},
		"structure": structure,
		"research":  nil,
		"proposal":  proposal,
		"papers":    papers,
		"mistakes":  []any{},
		"language":  language,
		"jobs":      map[string]any{"structure": nil, "revise": nil, "paper": nil},
	}, nil
}
func dshDefaultExamStructure() map[string]any {
	return map[string]any{
		"subject": "", "grade": "", "minutes": 60, "level": "same",
		"mix":   map[string]any{"easy": 70, "medium": 20, "hard": 10},
		"rules": map[string]any{"multi": "proportional", "calculator": nil, "notes": ""},
		"sections": []any{map[string]any{
			"id": "s1", "title": "选择题", "kind": "choice", "count": 5,
			"points": []any{float64(20), float64(20), float64(20), float64(20), float64(20)},
		}},
		"topics":  []any{},
		"guessed": map[string]any{"sections": true, "points": true, "minutes": true, "mix": true, "rules": true, "topics": true},
		"style":   "", "language": nil,
	}
}

func dshGoExamRequest(examID string) map[string]any {
	return map[string]any{"examId": examID}
}

// ── papers ─────────────────────────────────────────────────────────────────

func dshPaperItemTotal(p exam.Paper) int {
	total := 0
	for _, item := range p.Items {
		total += item.Points
	}
	return total
}

func dshPaperDSHItem(item exam.Item, index int) map[string]any {
	options := make([]any, 0, len(item.Options))
	for i, text := range item.Options {
		options = append(options, map[string]any{"id": dshOptionID(i), "text": text})
	}
	answer := dshAnswerToDSH(item.Answer, item.Kind, len(item.Options))
	concepts := make([]string, 0, len(item.ConceptIDs))
	for _, id := range item.ConceptIDs {
		concepts = append(concepts, dshID("concept", id))
	}
	number := strconv.Itoa(index + 1)
	return map[string]any{
		"id": fmt.Sprintf("q%d", index+1), "number": number, "kind": item.Kind, "prompt": item.Prompt,
		"options": options, "answer": answer, "points": float64(item.Points), "tolerance": item.Tolerance,
		"rubric": append([]string{}, item.Rubric...), "hints": []string{}, "explanation": item.Explanation,
		"conceptIds": concepts, "unit": "",
	}
}

func (s *Service) dshMapPaper(ctx context.Context, p exam.Paper, examRecord storage.ExamRecord, state *dshCompatState) (map[string]any, map[string]exam.Item) {
	total := dshPaperItemTotal(p)
	entries := make([]any, 0, len(p.Items))
	byID := map[string]exam.Item{}
	for index, item := range p.Items {
		id := fmt.Sprintf("q%d", index+1)
		byID[id] = item
		entries = append(entries, dshPaperDSHItem(item, index))
	}
	structure := map[string]any{
		"minutes": p.RequestedMinutes,
		"rules":   map[string]any{"multi": "proportional", "calculator": nil},
		"topics":  []any{},
	}
	section := map[string]any{
		"id": "s1", "title": "试卷", "kind": "mixed", "points": float64(total), "entries": entries,
	}
	paper := map[string]any{
		"id": dshID("paper", p.ID), "n": 1, "title": p.Title, "total": float64(total), "fullTotal": float64(total),
		"questions": len(p.Items), "minutes": p.RequestedMinutes, "structure": structure,
		"sections": []any{section}, "language": "zh-CN", "createdAt": p.CreatedAt, "finished": p.FinishedAt != nil,
	}
	if state != nil && state.PaperAttempts != nil {
		if attempt := state.PaperAttempts[p.ID]; attempt != nil {
			if n, ok := attempt["n"].(float64); ok && n > 0 {
				paper["n"] = int(n)
			} else if n, ok := attempt["n"].(int); ok && n > 0 {
				paper["n"] = n
			}
		}
	}
	_ = examRecord
	return paper, byID
}

func dshRoundHalf(value float64) float64 {
	return math.Round(value*2) / 2
}

func dshNormalizeText(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "$", "")
	value = strings.ReplaceAll(value, "，", ",")
	value = strings.ToLower(value)
	return strings.Join(strings.Fields(value), " ")
}

func dshGradePaperItem(item exam.Item, response any, rules map[string]any) (points float64, correct bool, partial bool, feedback string) {
	max := float64(item.Points)
	if max <= 0 {
		return 0, false, false, ""
	}
	answer := dshAnswerToDSH(item.Answer, item.Kind, len(item.Options))
	answerGo := dshDSHAnswerToGo(answer, item.Kind, len(item.Options))
	var given any = response
	if item.Kind == "choice" || item.Kind == "multi" {
		given = dshDSHAnswerToGo(response, item.Kind, len(item.Options))
	}
	switch item.Kind {
	case "choice":
		ok := dshNormalizeText(fmt.Sprint(given)) == dshNormalizeText(fmt.Sprint(answerGo)) && response != nil
		if _, isString := response.(string); !isString {
			ok = false
		}
		if ok {
			return max, true, false, "回答正确。"
		}
		return 0, false, false, dshPaperFeedback(item)
	case "multi":
		expected := fmt.Sprint(answerGo)
		givenText := fmt.Sprint(given)
		_ = expected
		expectedSet := dshIntSet(item.Answer)
		givenSet := dshIntSet(given)
		if len(expectedSet) == 0 || len(givenSet) == 0 {
			return 0, false, false, dshPaperFeedback(item)
		}
		hits, wrong := 0, 0
		for id := range givenSet {
			if expectedSet[id] {
				hits++
			} else {
				wrong++
			}
		}
		if wrong > 0 {
			return 0, false, false, dshPaperFeedback(item)
		}
		if hits == len(expectedSet) {
			return max, true, false, "回答正确。"
		}
		rule := strings.ToLower(dshString(rules, "multi"))
		var got float64
		switch rule {
		case "strict":
			got = 0
		case "half":
			got = math.Floor(max/2*2) / 2
		default:
			got = math.Floor(max*float64(hits)/float64(len(expectedSet))*2) / 2
		}
		_ = givenText
		return dshRoundHalf(got), false, got > 0, dshPaperFeedback(item)
	case "number":
		expected, errE := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(answerGo)), 64)
		actual, errA := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(response)), 64)
		if errE == nil && errA == nil {
			tolerance := item.Tolerance
			if tolerance <= 0 {
				tolerance = math.Max(1e-9, math.Abs(expected)*0.01)
			}
			if math.Abs(expected-actual) <= tolerance {
				return max, true, false, "回答正确。"
			}
		}
		return 0, false, false, dshPaperFeedback(item)
	case "blank":
		accepted := dshStrings(item.Answer)
		if len(accepted) == 0 && item.Answer != nil {
			accepted = []string{fmt.Sprint(item.Answer)}
		}
		given := dshNormalizeText(fmt.Sprint(response))
		for _, entry := range accepted {
			if given != "" && dshNormalizeText(entry) == given {
				return max, true, false, "回答正确。"
			}
		}
		return 0, false, false, dshPaperFeedback(item)
	default:
		text := strings.TrimSpace(fmt.Sprint(response))
		if text == "" || text == "<nil>" {
			return 0, false, false, "没有作答。"
		}
		score := 0.5
		if len([]rune(text)) >= 12 {
			score = 0.8
		}
		if reference := strings.TrimSpace(fmt.Sprint(answerGo)); reference != "" && dshNormalizeText(reference) == dshNormalizeText(text) {
			score = 1
		}
		got := dshRoundHalf(max * score)
		return got, score >= 1, score > 0 && score < 1, "答案已记录，请对照参考要点自检。"
	}
}

func dshPaperFeedback(item exam.Item) string {
	text := "答案不正确。"
	if strings.TrimSpace(item.Explanation) != "" {
		text += " " + item.Explanation
	}
	return text
}

func dshIntSet(value any) map[int]bool {
	out := map[int]bool{}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			switch v := item.(type) {
			case float64:
				out[int(v)] = true
			case int:
				out[v] = true
			case string:
				v = strings.TrimSpace(strings.ToLower(v))
				if len([]rune(v)) == 1 && v[0] >= 'a' && v[0] <= 'z' {
					out[int(v[0]-'a')] = true
				} else if n, err := strconv.Atoi(v); err == nil {
					out[n] = true
				}
			}
		}
	case []string:
		for _, item := range typed {
			out = dshMergeIntSet(out, dshIntSet([]any{item}))
		}
	case float64:
		out[int(typed)] = true
	case int:
		out[typed] = true
	case string:
		v := strings.TrimSpace(strings.ToLower(typed))
		if len([]rune(v)) == 1 && v[0] >= 'a' && v[0] <= 'z' {
			out[int(v[0]-'a')] = true
		}
	}
	return out
}

func dshMergeIntSet(a, b map[int]bool) map[int]bool {
	for key := range b {
		a[key] = true
	}
	return a
}

func dshPaperGrades(p exam.Paper, answers map[string]map[string]any, rules map[string]any) (map[string]any, map[string]any, float64) {
	grades := map[string]any{}
	maxTotal := 0.0
	for index, item := range p.Items {
		id := fmt.Sprintf("q%d", index+1)
		given := answers[id]
		response := any(nil)
		if given != nil {
			response = given["response"]
		}
		points, correct, partial, feedback := dshGradePaperItem(item, response, rules)
		max := float64(item.Points)
		grade := map[string]any{
			"points": points, "max": max, "correct": correct, "partial": partial, "feedback": feedback,
		}
		if correct {
			grade["points"] = max
		}
		grades[id] = grade
		maxTotal += max
	}
	total := 0.0
	right := 0
	graded := 0
	for _, value := range grades {
		row := dshMap(value)
		total += row["points"].(float64)
		if row["correct"].(bool) {
			right++
		}
		graded++
	}
	score := map[string]any{
		"points": dshRoundHalf(total), "max": dshRoundHalf(maxTotal), "graded": graded, "right": right,
		"sections": []any{map[string]any{"id": "s1", "title": "试卷", "kind": "mixed", "points": dshRoundHalf(total), "max": dshRoundHalf(maxTotal)}},
		"topics":   []any{},
	}
	return grades, score, dshRoundHalf(total)
}

func (s *Service) dshPaperLoad(ctx context.Context, examValue, paperValue string) (exam.Paper, storage.ExamRecord, *dshCompatState, error) {
	paperID := strings.TrimSpace(paperValue)
	if paperID == "" {
		paperID = strings.TrimSpace(examValue)
	}
	goPaperID, err := s.resolvePaperID(ctx, paperID)
	if err != nil {
		return exam.Paper{}, storage.ExamRecord{}, nil, err
	}
	paper, err := s.store.GetPaper(ctx, goPaperID)
	if err != nil {
		return exam.Paper{}, storage.ExamRecord{}, nil, err
	}
	examRecord := storage.ExamRecord{ID: paper.ExamID, CourseID: paper.CourseID, Title: paper.Title}
	if paper.ExamID != "" {
		if found, findErr := s.dshExamFind(ctx, paper.ExamID); findErr == nil {
			examRecord = found
		}
	}
	state, err := s.getDSHState(ctx)
	if err != nil {
		return exam.Paper{}, storage.ExamRecord{}, nil, err
	}
	return paper, examRecord, state, nil
}

func (s *Service) dshPaperGetView(ctx context.Context, goPaperID string) (map[string]any, error) {
	paper, err := s.store.GetPaper(ctx, goPaperID)
	if err != nil {
		return nil, err
	}
	examRecord := storage.ExamRecord{ID: paper.ExamID, CourseID: paper.CourseID, Title: paper.Title}
	if paper.ExamID != "" {
		if found, findErr := s.dshExamFind(ctx, paper.ExamID); findErr == nil {
			examRecord = found
		}
	}
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	paperView, _ := s.dshMapPaper(ctx, paper, examRecord, state)
	var courseInfo any
	if paper.CourseID != "" {
		if view, viewErr := s.courseViewByID(ctx, paper.CourseID); viewErr == nil {
			courseInfo = map[string]any{"id": dshID("course", view.ID), "title": view.Title, "emoji": view.Emoji}
		}
	}
	var attempt any
	if state.PaperAttempts != nil {
		if value := state.PaperAttempts[paper.ID]; value != nil {
			attempt = value
		}
	}
	return map[string]any{
		"exam": dshExamSummary(examRecord), "course": courseInfo, "paper": paperView,
		"attempt": attempt, "pictures": []any{}, "job": nil,
	}, nil
}

func (s *Service) dshPaperEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "paper/get":
		paperID := strings.TrimSpace(dshString(payload, "paperId"))
		if paperID == "" {
			return nil, dshErr("invalid", "缺少试卷 id")
		}
		goID, err := s.resolvePaperID(ctx, paperID)
		if err != nil {
			return nil, err
		}
		return s.dshPaperGetView(ctx, goID)
	case "paper/save":
		paperID := strings.TrimSpace(dshString(payload, "paperId"))
		if paperID == "" {
			return nil, dshErr("invalid", "缺少试卷 id")
		}
		goID, err := s.resolvePaperID(ctx, paperID)
		if err != nil {
			return nil, err
		}
		mode := strings.TrimSpace(dshString(payload, "mode"))
		if mode == "" {
			mode = "screen"
		}
		clockMs := dshInt(payload, "clockMs")
		running := dshBool(payload, "running")
		if _, err := s.store.StartPaper(ctx, goID, s.now()); err != nil {
			return nil, err
		}
		var attempt map[string]any
		_, err = s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.PaperAttempts == nil {
				state.PaperAttempts = map[string]map[string]any{}
			}
			current := state.PaperAttempts[goID]
			if current == nil {
				current = map[string]any{
					"paperId": dshID("paper", goID), "startedAt": s.now().UnixMilli(), "mode": mode,
					"clock": map[string]any{"ms": float64(0)}, "answers": map[string]any{},
				}
			}
			current["mode"] = mode
			clock := map[string]any{"ms": float64(clockMs)}
			if running {
				clock["since"] = float64(s.now().UnixMilli())
			}
			current["clock"] = clock
			if incoming := dshMap(payload["answers"]); incoming != nil {
				answers := dshMap(current["answers"])
				if answers == nil {
					answers = map[string]any{}
				}
				for id, raw := range incoming {
					row := dshMap(raw)
					if row == nil {
						row = map[string]any{}
					}
					if _, has := row["flag"]; !has {
						flagValue := row["flagged"]
						if flagValue == nil {
							flagValue = false
						}
						row["flagged"] = flagValue
					}
					if _, has := row["response"]; !has {
						row["response"] = nil
					}
					if _, has := row["pictures"]; !has {
						row["pictures"] = []any{}
					}
					answers[id] = row
				}
				current["answers"] = answers
			}
			if dshBool(payload, "timeUp") {
				current["timeUp"] = true
			}
			state.PaperAttempts[goID] = current
			attempt = current
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"attempt": attempt}, nil
	case "paper/hand-in":
		paperID := strings.TrimSpace(dshString(payload, "paperId"))
		if paperID == "" {
			return nil, dshErr("invalid", "缺少试卷 id")
		}
		goID, err := s.resolvePaperID(ctx, paperID)
		if err != nil {
			return nil, err
		}
		paper, err := s.store.GetPaper(ctx, goID)
		if err != nil {
			return nil, err
		}
		_, _ = s.callTeacher(ctx, "teacher.paper_finish", map[string]any{"paperId": goID})
		rules := map[string]any{"multi": "proportional"}
		if state, stateErr := s.getDSHState(ctx); stateErr == nil && state.ExamStructures != nil {
			if structure := state.ExamStructures[paper.ExamID]; structure != nil {
				if r := dshMap(structure["rules"]); r != nil {
					rules = r
				}
			}
		}
		var attempt map[string]any
		_, err = s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.PaperAttempts == nil {
				state.PaperAttempts = map[string]map[string]any{}
			}
			current := state.PaperAttempts[goID]
			if current == nil {
				current = map[string]any{"paperId": dshID("paper", goID), "startedAt": s.now().UnixMilli(), "mode": "screen", "clock": map[string]any{"ms": float64(0)}, "answers": map[string]any{}}
			}
			answers := map[string]map[string]any{}
			if rawAnswers := dshMap(current["answers"]); rawAnswers != nil {
				for key, value := range rawAnswers {
					answers[key] = dshMap(value)
				}
			}
			grades, score, points := dshPaperGrades(paper, answers, rules)
			current["grades"] = grades
			current["score"] = score
			if _, has := current["handedInAt"]; !has || current["handedInAt"] == nil {
				current["handedInAt"] = s.now().UnixMilli()
			}
			if clock := dshMap(current["clock"]); clock != nil {
				clock["since"] = nil
				current["clock"] = clock
				if used := dshInt(clock, "ms"); used > paper.RequestedMinutes*60*1000 && paper.RequestedMinutes > 0 {
					current["withinTime"] = map[string]any{"score": map[string]any{"points": points, "max": score["max"]}}
				}
			}
			state.PaperAttempts[goID] = current
			attempt = current
		})
		if err != nil {
			return nil, err
		}
		return s.dshCompletedJob(ctx, "paper", map[string]any{"attempt": attempt}), nil
	case "paper/regrade":
		paperID := strings.TrimSpace(dshString(payload, "paperId"))
		if paperID == "" {
			return nil, dshErr("invalid", "缺少试卷 id")
		}
		goID, err := s.resolvePaperID(ctx, paperID)
		if err != nil {
			return nil, err
		}
		var attempt any
		state, err := s.getDSHState(ctx)
		if err != nil {
			return nil, err
		}
		if state.PaperAttempts != nil {
			attempt = state.PaperAttempts[goID]
		}
		return s.dshCompletedJob(ctx, "paper", map[string]any{"attempt": attempt, "ok": true}), nil
	case "paper/delete":
		paperID := strings.TrimSpace(dshString(payload, "paperId"))
		if paperID == "" {
			return nil, dshErr("invalid", "缺少试卷 id")
		}
		goID, err := s.resolvePaperID(ctx, paperID)
		if err != nil {
			return nil, err
		}
		if _, err := s.callTeacher(ctx, "teacher.paper_delete", map[string]any{"paperId": goID}); err != nil {
			return nil, err
		}
		_, _ = s.updateDSHState(ctx, func(state *dshCompatState) { delete(state.PaperAttempts, goID) })
		return map[string]any{"ok": true}, nil
	}
	return nil, dshUnsupported(endpoint)
}

// ── exam actions ───────────────────────────────────────────────────────────

func (s *Service) dshExamEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "exam/get":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		return s.dshExamDetail(ctx, goID)
	case "exam/requirements":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		requirement := dshExamReq{
			Text: bounded(dshString(payload, "text"), 6000),
		}
		for _, id := range dshStrings(payload["pictureIds"]) {
			if goPicture, resolveErr := s.resolvePictureID(ctx, id); resolveErr == nil {
				requirement.PictureIDs = append(requirement.PictureIDs, goPicture)
			}
		}
		for _, id := range dshStrings(payload["materialIds"]) {
			if goMaterial, resolveErr := s.resolveMaterialID(ctx, id); resolveErr == nil {
				requirement.MaterialIDs = append(requirement.MaterialIDs, goMaterial)
			}
		}
		for _, id := range dshStrings(payload["sampleIds"]) {
			if goMaterial, resolveErr := s.resolveMaterialID(ctx, id); resolveErr == nil {
				requirement.SampleIDs = append(requirement.SampleIDs, goMaterial)
			}
		}
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.ExamRequirements == nil {
				state.ExamRequirements = map[string]dshExamReq{}
			}
			state.ExamRequirements[goID] = requirement
		}); err != nil {
			return nil, err
		}
		return s.dshExamDetail(ctx, goID)
	case "exam/save-structure":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		structure := dshMap(payload["structure"])
		if structure == nil {
			return nil, dshErr("invalid", "缺少试卷结构")
		}
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.ExamStructures == nil {
				state.ExamStructures = map[string]map[string]any{}
			}
			state.ExamStructures[goID] = structure
			if state.ExamProposals != nil {
				delete(state.ExamProposals, goID)
			}
		}); err != nil {
			return nil, err
		}
		return s.dshExamDetail(ctx, goID)
	case "exam/structure":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		var structure map[string]any
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.ExamStructures == nil {
				state.ExamStructures = map[string]map[string]any{}
			}
			if existing := state.ExamStructures[goID]; existing != nil {
				structure = existing
				return
			}
			structure = dshDefaultExamStructure()
			state.ExamStructures[goID] = structure
		}); err != nil {
			return nil, err
		}
		return s.dshCompletedJob(ctx, "structure", map[string]any{"structure": structure}), nil
	case "exam/revise":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		instruction := bounded(strings.TrimSpace(dshString(payload, "instruction")), 500)
		_, err = s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.ExamStructures == nil || state.ExamStructures[goID] == nil {
				if state.ExamStructures == nil {
					state.ExamStructures = map[string]map[string]any{}
				}
				state.ExamStructures[goID] = dshDefaultExamStructure()
			}
			if state.ExamProposals == nil {
				state.ExamProposals = map[string]map[string]any{}
			}
			state.ExamProposals[goID] = map[string]any{"instruction": instruction, "structure": state.ExamStructures[goID]}
		})
		if err != nil {
			return nil, err
		}
		return s.dshCompletedJob(ctx, "revise", map[string]any{"examId": dshID("exam", goID), "instruction": instruction}), nil
	case "exam/proposal-apply":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.ExamProposals == nil {
				return
			}
			proposal := state.ExamProposals[goID]
			if proposal == nil {
				return
			}
			if structure := dshMap(proposal["structure"]); structure != nil {
				if state.ExamStructures == nil {
					state.ExamStructures = map[string]map[string]any{}
				}
				state.ExamStructures[goID] = structure
			}
			delete(state.ExamProposals, goID)
		}); err != nil {
			return nil, err
		}
		return s.dshExamDetail(ctx, goID)
	case "exam/proposal-discard":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goID, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) { delete(state.ExamProposals, goID) }); err != nil {
			return nil, err
		}
		return s.dshExamDetail(ctx, goID)
	case "exam/paper":
		examValue, err := dshRequireID(payload, "examId", "考试")
		if err != nil {
			return nil, err
		}
		goExam, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		request := map[string]any{"examId": goExam}
		if courseValue := strings.TrimSpace(dshString(payload, "courseId")); courseValue != "" {
			if goCourse, resolveErr := s.resolveCourseID(ctx, courseValue); resolveErr == nil {
				request["courseId"] = goCourse
			}
		}
		if title := bounded(strings.TrimSpace(dshString(payload, "title")), 200); title != "" {
			request["title"] = title
		}
		if count := dshInt(payload, "count"); count > 0 {
			request["count"] = count
		}
		if minutes := dshInt(payload, "minutes"); minutes > 0 {
			request["minutes"] = minutes
		}
		if instructions := bounded(strings.TrimSpace(dshString(payload, "instructions")), 600); instructions != "" {
			request["instructions"] = instructions
		}
		response, err := s.callTeacher(ctx, "teacher.paper_create", request)
		if err != nil {
			return nil, err
		}
		transform := func(rawResult any) any {
			object := dshMap(rawResult)
			paper := dshMap(object["paper"])
			if paper == nil {
				return map[string]any{"paperId": nil}
			}
			paperID := dshString(paper, "id")
			state, _ := s.getDSHState(ctx)
			total := dshInt(paper, "totalPoints")
			items := dshSlice(paper["items"])
			dshPaper := map[string]any{
				"id": dshID("paper", paperID), "n": 1, "title": dshString(paper, "title"),
				"total": total, "fullTotal": total, "questions": len(items),
				"minutes": dshInt(paper, "requestedMinutes"), "createdAt": paper["createdAt"],
				"status": "new",
			}
			_ = state
			return map[string]any{"paperId": dshID("paper", paperID), "paper": dshPaper}
		}
		return s.dshJobOrCompleted(ctx, response, "paper", transform)
	case "exam/for-course":
		courseValue, err := dshRequireID(payload, "courseId", "课程")
		if err != nil {
			return nil, err
		}
		goCourse, err := s.resolveCourseID(ctx, courseValue)
		if err != nil {
			return nil, err
		}
		today := strings.TrimSpace(dshString(payload, "today"))
		if !validDay(today) {
			today = s.now().Format("2006-01-02")
		}
		exams, err := s.store.ListExams(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0)
		for _, item := range exams {
			if item.CourseID != goCourse || item.Day < today {
				continue
			}
			papers, _ := s.store.ListPapers(ctx, item.ID)
			out = append(out, map[string]any{
				"id": dshID("exam", item.ID), "title": item.Title, "day": item.Day,
				"courseId": dshID("course", goCourse), "ready": false, "papers": len(papers), "round": nil,
			})
		}
		return map[string]any{"exams": out}, nil
	case "exam/mistake-round":
		return map[string]any{"title": "错题", "items": []any{}, "more": 0}, nil
	case "exam/mistake-answer":
		evidenceID := dshID("evidence", "evd-"+s.idempotencyKey("exam-mistake", fmt.Sprint(payload["sig"], payload["response"])))
		_, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.Evidence == nil {
				state.Evidence = map[string]map[string]any{}
			}
			row := map[string]any{"kind": "exam-mistake", "at": s.now()}
			for key, value := range payload {
				row[key] = value
			}
			state.Evidence[evidenceID] = row
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"evidenceId": evidenceID}, nil
	}
	return nil, dshUnsupported(endpoint)
}

// ── item help ──────────────────────────────────────────────────────────────

func (s *Service) dshItemEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "item/challenge":
		return s.dshCompletedJob(ctx, "challenge", map[string]any{
			"verdict": "right", "summary": "", "explanation": "", "item": nil, "result": nil,
			"earlier": 0, "mastery": map[string]any{}, "needs": map[string]any{}, "recommendation": nil,
		}), nil
	case "item/explain", "quote/explain":
		return s.dshCompletedJob(ctx, "explain", map[string]any{
			"steps": []any{}, "board": map[string]any{"steps": []any{}},
			"mastery": map[string]any{}, "needs": map[string]any{}, "recommendation": nil,
		}), nil
	case "item/take-back":
		return map[string]any{"takenBack": true, "mastery": map[string]any{}, "needs": map[string]any{}, "recommendation": nil}, nil
	}
	return nil, dshUnsupported(endpoint)
}

// dshProjectExamEndpoint routes project, exam, paper and item endpoints.
func (s *Service) dshProjectExamEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "project/get", "project/open", "project/submit":
		return s.dshProjectEndpoint(ctx, endpoint, payload)
	case "paper/get", "paper/save", "paper/hand-in", "paper/regrade", "paper/delete":
		return s.dshPaperEndpoint(ctx, endpoint, payload)
	case "item/challenge", "item/explain", "quote/explain", "item/take-back":
		return s.dshItemEndpoint(ctx, endpoint, payload)
	case "exam/get", "exam/requirements", "exam/save-structure", "exam/structure", "exam/revise",
		"exam/proposal-apply", "exam/proposal-discard", "exam/paper", "exam/for-course",
		"exam/mistake-round", "exam/mistake-answer":
		return s.dshExamEndpoint(ctx, endpoint, payload)
	}
	return nil, dshUnsupported(endpoint)
}
