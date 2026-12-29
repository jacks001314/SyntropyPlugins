package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/exam"
	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
)

type paperCreateRequest struct {
	ExamID       string `json:"examId,omitempty"`
	CourseID     string `json:"courseId,omitempty"`
	UnitID       string `json:"unitId,omitempty"`
	Title        string `json:"title,omitempty"`
	Count        int    `json:"count,omitempty"`
	Minutes      int    `json:"minutes,omitempty"`
	Instructions string `json:"instructions,omitempty"`
}

func (s *Service) paperCourseAndUnit(ctx context.Context, examID, courseID, unitID string) (examRecord, courseView, error) {
	var record examRecord
	if examID != "" {
		exams, err := s.store.ListExams(ctx)
		if err != nil {
			return record, courseView{}, err
		}
		found := false
		for _, item := range exams {
			if item.ID == examID {
				found = true
				record = examRecord{Title: item.Title, Day: item.Day, CourseID: item.CourseID}
				break
			}
		}
		if !found {
			return record, courseView{}, errors.New("examId does not identify a stored exam")
		}
	}
	if courseID == "" {
		courseID = record.CourseID
	}
	if courseID == "" {
		views, err := s.collectCourseViews(ctx)
		if err != nil {
			return record, courseView{}, err
		}
		for _, view := range views {
			if view.Status == "ready" {
				courseID = view.ID
				break
			}
		}
	}
	if courseID == "" {
		return record, courseView{}, errors.New("请先准备一门已确认的课程，或为考试关联课程")
	}
	view, err := s.courseViewByID(ctx, courseID)
	if err != nil {
		return record, courseView{}, errors.New("courseId does not identify a stored course")
	}
	if view.Status != "ready" {
		return record, courseView{}, errors.New("课程蓝图尚未确认，请先确认整门课再生成模拟卷")
	}
	if unitID != "" {
		found := false
		for _, unit := range view.Units {
			if unit.ID == unitID {
				found = true
				break
			}
		}
		if !found {
			return record, courseView{}, errors.New("unitId does not belong to this course")
		}
	}
	return record, view, nil
}

type examRecord struct {
	Title    string
	Day      string
	CourseID string
}

func (s *Service) createPaper(ctx context.Context, raw json.RawMessage) (any, error) {
	var request paperCreateRequest
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	request.ExamID = strings.TrimSpace(request.ExamID)
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.UnitID = strings.TrimSpace(request.UnitID)
	request.Title = strings.TrimSpace(request.Title)
	request.Instructions = bounded(strings.TrimSpace(request.Instructions), 600)
	record, view, err := s.paperCourseAndUnit(ctx, request.ExamID, request.CourseID, request.UnitID)
	if err != nil {
		return nil, err
	}
	if request.Count <= 0 || request.Count > 25 {
		request.Count = 8
	}
	if request.Minutes <= 0 || request.Minutes > 360 {
		request.Minutes = 45
	}
	title := request.Title
	if title == "" {
		if record.Title != "" {
			title = record.Title + " · 模拟卷"
		} else {
			title = view.Title + " · 模拟卷"
		}
	}
	value, err := s.store.GetCourse(ctx, view.ID)
	if err != nil {
		return nil, err
	}
	_, outline := paperOutline(value, request.UnitID)
	if strings.TrimSpace(outline) == "" {
		return nil, errors.New("课程大纲为空，无法生成模拟卷")
	}
	items, genErr := s.generatePaperItems(ctx, value, record, title, request, outline)
	if genErr != nil {
		return nil, genErr
	}
	if len(items) == 0 {
		return map[string]any{"ok": false, "error": "模型没有返回可用的题目"}, nil
	}
	normalizePaperPoints(items)
	paper := exam.Paper{ExamID: request.ExamID, CourseID: view.ID, CourseTitle: view.Title, Title: title, UnitID: request.UnitID, RequestedMinutes: request.Minutes, Items: items}
	created, err := s.store.CreatePaper(ctx, paper, s.now())
	if err != nil {
		return nil, err
	}
	created.CourseTitle = view.Title
	return map[string]any{"ok": true, "paper": created.Public()}, nil
}

// generatePaperItems keeps each model round small enough to finish inside the
// host's roughly 60-second model.stream budget, then merges and deduplicates.
func (s *Service) generatePaperItems(ctx context.Context, value course.Course, record examRecord, title string, request paperCreateRequest, outline string) ([]exam.Item, error) {
	perChunk := 2
	chunks := (request.Count + perChunk - 1) / perChunk
	runes := []rune(outline)
	window := 900
	if len(runes) < window {
		window = len(runes)
	}
	items := make([]exam.Item, 0, request.Count)
	seen := map[string]struct{}{}
	for chunk := 0; chunk < chunks; chunk++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		want := perChunk
		if remaining := request.Count - len(items); remaining < want {
			want = remaining
		}
		if want <= 0 {
			break
		}
		start := chunk * window / 2
		if start+window > len(runes) {
			start = len(runes) - window
		}
		if start < 0 {
			start = 0
		}
		scope := string(runes[start : start+window])
		prompt := fmt.Sprintf("为课程《%s》设计模拟卷「%s」第 %d/%d 部分：%d 道题。\n", value.Title, title, chunk+1, chunks, want)
		if chunk == 0 {
			if record.Title != "" {
				prompt += "考试：" + record.Title + "（" + record.Day + "）。\n"
			}
			if request.Instructions != "" {
				prompt += "要求：" + request.Instructions + "\n"
			}
			prompt += "题型：1 道 choice（4 个选项），1 道 number 或 blank，题干与选项简洁。\n"
		} else {
			prompt += "请覆盖本部分的不同考点，题型：1 道 choice（4 个选项），1 道 number 或 blank，题干简洁。\n"
		}
		prompt += "范围：\n" + scope + "\n"
		prompt += "JSON：{\"items\":[{\"kind\":\"choice|number|blank\",\"prompt\":\"…\",\"options\":[\"…\"],\"answer\":0,\"points\":10,\"conceptIds\":[\"…\"],\"explanation\":\"一句\"}]}。只返回 JSON。"
		raw, err := s.generateJSONWithOptions(ctx, "quiz", value, prompt, generateOptions{MaxTokens: 2800, Effort: "none"}, func(parsed json.RawMessage) error {
			found, err := constructPaperItemPart(parsed, want, nil)
			if err != nil {
				return err
			}
			if len(found) == 0 {
				return errors.New("no items")
			}
			return nil
		})
		if err != nil {
			if chunk == chunks-1 && len(items) == 0 {
				return nil, err
			}
			continue
		}
		parsed, err := constructPaperItemPart(raw, want, nil)
		if err != nil {
			continue
		}
		for _, item := range parsed {
			key := strings.ToLower(strings.TrimSpace(item.Prompt))
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			items = append(items, item)
			if len(items) >= request.Count {
				break
			}
		}
	}
	for index := range items {
		items[index].ID = fmt.Sprintf("q-%d", index+1)
	}
	return items, nil
}

func paperOutline(value course.Course, unitID string) (string, string) {
	var out strings.Builder
	for _, unit := range value.Units {
		if unitID != "" && unit.ID != unitID {
			continue
		}
		out.WriteString("单元：" + unit.Title + "\n")
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				out.WriteString("- " + entry.Title + "：" + entry.Summary + "\n")
				for _, concept := range entry.Concepts {
					if concept.ID != "" {
						out.WriteString("  概念 " + concept.ID + "=" + concept.Label + "\n")
					}
				}
			}
		}
	}
	return "", out.String()
}

func constructPaperItemPart(raw json.RawMessage, count int, _ []string) ([]exam.Item, error) {
	var wire struct {
		Items []struct {
			Kind        string   `json:"kind"`
			Type        string   `json:"type"`
			Prompt      string   `json:"prompt"`
			Question    string   `json:"question"`
			Options     []string `json:"options"`
			Answer      any      `json:"answer"`
			Tolerance   float64  `json:"tolerance"`
			Points      int      `json:"points"`
			Rubric      []string `json:"rubric"`
			Explanation string   `json:"explanation"`
			ConceptIDs  []string `json:"conceptIds"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	if len(wire.Items) == 0 {
		return nil, errors.New("paper response contained no items")
	}
	if len(wire.Items) > count {
		wire.Items = wire.Items[:count]
	}
	items := make([]exam.Item, 0, len(wire.Items))
	for index, wireItem := range wire.Items {
		kind := strings.ToLower(strings.TrimSpace(firstNonEmpty(wireItem.Kind, wireItem.Type)))
		switch kind {
		case "选择", "选择题", "single", "single_choice", "multiple_choice", "mcq":
			kind = "choice"
		case "填空", "填空题", "fill", "fill_blank":
			kind = "blank"
		case "数值", "计算", "计算题", "numeric":
			kind = "number"
		case "简答", "简答题", "问答", "问答式":
			kind = "short"
		case "过程", "过程题", "推导", "证明", "证明题", "解答", "解答题", "worked", "solution":
			kind = "work"
		}
		prompt := strings.TrimSpace(firstNonEmpty(wireItem.Prompt, wireItem.Question))
		if prompt == "" {
			continue
		}
		if kind == "" {
			switch {
			case len(wireItem.Options) > 0:
				kind = "choice"
			case len(wireItem.Rubric) > 0:
				kind = "work"
			default:
				kind = "short"
			}
		}
		answer := wireItem.Answer
		if kind == "number" {
			if parsed, ok := parseNumberLike(answer); ok {
				answer = parsed
			}
		}
		item := exam.Item{ID: fmt.Sprintf("q-%d", index+1), Kind: kind, Prompt: prompt, Options: wireItem.Options, Answer: answer, Tolerance: wireItem.Tolerance, Rubric: wireItem.Rubric, Explanation: wireItem.Explanation, ConceptIDs: wireItem.ConceptIDs, Points: wireItem.Points}
		check := lesson.Check{ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: item.Options, Answer: item.Answer, Tolerance: item.Tolerance, Rubric: item.Rubric, Difficulty: 1, Explanation: item.Explanation}
		probe := lesson.Lesson{Title: "paper", Steps: []lesson.Step{{ID: "paper-item", Say: "paper", Ops: []lesson.Op{}, Check: &check}}}
		if err := probe.Normalize(); err != nil {
			return nil, fmt.Errorf("paper item %d: %w", index+1, err)
		}
		item.Kind, item.Options, item.Answer, item.Tolerance, item.Rubric = check.Kind, check.Options, check.Answer, check.Tolerance, check.Rubric
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, errors.New("paper response contained no usable items")
	}
	return items, nil
}

func parseNumberLike(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case string:
		var parsed float64
		if _, err := fmt.Sscan(strings.TrimSpace(typed), &parsed); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func normalizePaperPoints(items []exam.Item) {
	if len(items) == 0 {
		return
	}
	total := 0
	for _, item := range items {
		total += item.Points
	}
	if total <= 0 {
		// Spread 100 points across the paper, giving the remainder to the first items.
		base := 100 / len(items)
		rem := 100 % len(items)
		for index := range items {
			items[index].Points = base
			if index < rem {
				items[index].Points++
			}
		}
		return
	}
	if total != 100 {
		// Scale proportionally to 100 and fix rounding drift on the largest item.
		scaled := 0
		largest := 0
		for index := range items {
			value := items[index].Points * 100 / total
			if value < 1 {
				value = 1
			}
			items[index].Points = value
			scaled += value
			if items[index].Points > items[largest].Points {
				largest = index
			}
		}
		if scaled != 100 {
			items[largest].Points += 100 - scaled
			if items[largest].Points < 1 {
				items[largest].Points = 1
			}
		}
	}
}

func (s *Service) listPapers(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID   string `json:"examId,omitempty"`
		CourseID string `json:"courseId,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	papers, err := s.store.ListPapers(ctx, strings.TrimSpace(request.ExamID))
	if err != nil {
		return nil, err
	}
	views := make([]exam.PublicPaper, 0, len(papers))
	for _, paper := range papers {
		if request.CourseID != "" && paper.CourseID != request.CourseID {
			continue
		}
		public := paper.Public()
		if public.CourseTitle == "" {
			if view, viewErr := s.courseViewByID(ctx, paper.CourseID); viewErr == nil {
				public.CourseTitle = view.Title
			}
		}
		answers, _ := s.store.ListPaperAnswers(ctx, paper.ID)
		answered := map[string]json.RawMessage{}
		for _, answer := range answers {
			answered[answer.ItemID] = answer.Answer
		}
		public.Answered = len(answered)
		if public.Finished {
			for _, item := range paper.Items {
				answer, ok := answered[item.ID]
				if !ok {
					continue
				}
				var value any
				if json.Unmarshal(answer, &value) != nil {
					continue
				}
				result := lesson.Grade(lesson.Check{ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: item.Options, Answer: item.Answer, Tolerance: item.Tolerance, Rubric: item.Rubric, Explanation: item.Explanation}, value)
				if result.NeedsReview {
					public.NeedsReview++
				} else if result.Correct {
					public.EarnedPoints += item.Points
				}
			}
		}
		views = append(views, public)
	}
	return map[string]any{"papers": views}, nil
}

func (s *Service) startPaper(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		PaperID string `json:"paperId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.PaperID = strings.TrimSpace(request.PaperID)
	if request.PaperID == "" {
		return nil, errors.New("paperId is required")
	}
	paper, err := s.store.GetPaper(ctx, request.PaperID)
	if err != nil {
		return nil, err
	}
	started, err := s.store.StartPaper(ctx, paper.ID, s.now())
	if err != nil {
		return nil, err
	}
	return s.paperView(ctx, started, false)
}

func (s *Service) getPaper(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		PaperID string `json:"paperId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.PaperID = strings.TrimSpace(request.PaperID)
	paper, err := s.store.GetPaper(ctx, request.PaperID)
	if err != nil {
		return nil, err
	}
	return s.paperView(ctx, paper, paper.FinishedAt != nil)
}

func (s *Service) answerPaper(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		PaperID   string `json:"paperId"`
		ItemID    string `json:"itemId"`
		Answer    any    `json:"answer"`
		AutoGrade bool   `json:"autoGrade,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.PaperID = strings.TrimSpace(request.PaperID)
	request.ItemID = strings.TrimSpace(request.ItemID)
	if request.PaperID == "" || request.ItemID == "" {
		return nil, errors.New("paperId and itemId are required")
	}
	paper, err := s.store.GetPaper(ctx, request.PaperID)
	if err != nil {
		return nil, err
	}
	if paper.FinishedAt != nil {
		return nil, errors.New("这份模拟卷已经交卷")
	}
	var item *exam.Item
	for index := range paper.Items {
		if paper.Items[index].ID == request.ItemID {
			item = &paper.Items[index]
			break
		}
	}
	if item == nil {
		return nil, storage.ErrNotFound
	}
	if err := s.store.SavePaperAnswer(ctx, paper.ID, request.ItemID, request.Answer, s.now()); err != nil {
		return nil, err
	}
	if !request.AutoGrade {
		return map[string]any{"ok": true}, nil
	}
	check := lesson.Check{ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: item.Options, Answer: item.Answer, Tolerance: item.Tolerance, Explanation: item.Explanation}
	grade := lesson.Grade(check, request.Answer)
	return map[string]any{"ok": true, "correct": grade.Correct, "needsReview": grade.NeedsReview, "feedback": grade.Feedback, "explanation": item.Explanation, "points": item.Points}, nil
}

func (s *Service) finishPaper(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		PaperID string `json:"paperId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.PaperID = strings.TrimSpace(request.PaperID)
	if request.PaperID == "" {
		return nil, errors.New("paperId is required")
	}
	paper, err := s.store.GetPaper(ctx, request.PaperID)
	if err != nil {
		return nil, err
	}
	finished := paper
	if paper.FinishedAt == nil {
		finished, err = s.store.FinishPaper(ctx, paper.ID, s.now())
		if err != nil {
			return nil, err
		}
	}
	return s.paperView(ctx, finished, true)
}

func (s *Service) deletePaper(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		PaperID string `json:"paperId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.PaperID = strings.TrimSpace(request.PaperID)
	if request.PaperID == "" {
		return nil, errors.New("paperId is required")
	}
	if err := s.store.DeletePaper(ctx, request.PaperID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) paperView(ctx context.Context, paper exam.Paper, reveal bool) (any, error) {
	answers, err := s.store.ListPaperAnswers(ctx, paper.ID)
	if err != nil {
		return nil, err
	}
	byItem := make(map[string]any, len(answers))
	for _, answer := range answers {
		var value any
		if len(answer.Answer) > 0 && json.Unmarshal(answer.Answer, &value) == nil {
			byItem[answer.ItemID] = value
		}
	}
	courseTitle := paper.CourseTitle
	if courseTitle == "" {
		if view, viewErr := s.courseViewByID(ctx, paper.CourseID); viewErr == nil {
			courseTitle = view.Title
		}
	}
	view := paper.Public()
	view.CourseTitle = courseTitle
	results := make([]exam.ResultItem, 0, len(paper.Items))
	for _, item := range paper.Items {
		publicItem := exam.PublicItem{ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: append([]string(nil), item.Options...), ConceptIDs: append([]string(nil), item.ConceptIDs...), Points: item.Points}
		result := exam.ResultItem{PublicItem: publicItem}
		answer, answered := byItem[item.ID]
		if answered {
			result.Answered = true
			result.Answer = answer
			view.Answered++
		}
		if reveal {
			result.CorrectAnswer = item.Answer
			result.Rubric = item.Rubric
			result.Explanation = item.Explanation
			if answered {
				grade := lesson.Grade(lesson.Check{ID: item.ID, Kind: item.Kind, Prompt: item.Prompt, Options: item.Options, Answer: item.Answer, Tolerance: item.Tolerance, Rubric: item.Rubric, Explanation: item.Explanation}, answer)
				result.Correct, result.NeedsReview, result.Feedback = grade.Correct, grade.NeedsReview, grade.Feedback
				if grade.Correct {
					result.Earned = item.Points
				}
				if grade.NeedsReview {
					view.NeedsReview++
				}
			}
		}
		results = append(results, result)
	}
	if reveal {
		for _, result := range results {
			view.EarnedPoints += result.Earned
		}
	}
	return map[string]any{
		"paper": view, "results": results, "finished": paper.FinishedAt != nil,
		"answers": byItem, "reveal": reveal,
	}, nil
}
