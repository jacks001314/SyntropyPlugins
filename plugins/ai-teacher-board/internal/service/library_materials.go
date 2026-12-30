package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func (s *Service) uploadMaterial(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Title    string `json:"title"`
		Kind     string `json:"kind,omitempty"`
		Content  string `json:"content,omitempty"`
		Source   string `json:"source,omitempty"`
		CourseID string `json:"courseId,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Title = bounded(strings.TrimSpace(request.Title), 500)
	request.Content = strings.TrimSpace(request.Content)
	if request.Title == "" || request.Content == "" {
		return nil, errors.New("title and text content are required")
	}
	if request.Kind == "" {
		request.Kind = "source"
	}
	if request.Kind != "source" && request.Kind != "pdf" && request.Kind != "note" && request.Kind != "web" {
		request.Kind = "source"
	}
	summary := bounded(strings.Join(strings.Fields(request.Content), " "), 360)
	record, err := s.store.CreateMaterial(ctx, storage.MaterialRecord{
		Title: request.Title, Kind: request.Kind, Content: request.Content, Summary: summary,
		Source: bounded(request.Source, 1000), CourseID: bounded(request.CourseID, 120),
	}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "material": record}, nil
}

func (s *Service) getMaterial(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "materialId")
	if err != nil {
		return nil, err
	}
	record, err := s.store.GetMaterial(ctx, request)
	if err != nil {
		return nil, err
	}
	return map[string]any{"material": record, "ok": true}, nil
}

func (s *Service) searchMaterials(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Query  string `json:"query"`
		Folder string `json:"folder,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	query := strings.TrimSpace(request.Query)
	if query == "" {
		return map[string]any{"ok": true, "results": []any{}}, nil
	}
	items, err := s.store.ListMaterials(ctx)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(query)
	type result struct {
		MaterialID string `json:"materialId"`
		Title      string `json:"title"`
		Snippet    string `json:"snippet"`
	}
	results := make([]result, 0)
	for _, item := range items {
		if request.Folder != "" && request.Folder != "all" && item.Kind != request.Folder {
			continue
		}
		// Search each field separately. Using one concatenated haystack and then
		// slicing item.Content by that byte offset corrupts Chinese snippets
		// because UTF-8 characters are 3 bytes while rune slices use character
		// offsets.
		summaryLower := strings.ToLower(item.Summary)
		contentLower := strings.ToLower(item.Content)
		if !strings.Contains(strings.ToLower(item.Title), lower) &&
			!strings.Contains(summaryLower, lower) &&
			!strings.Contains(contentLower, lower) {
			continue
		}
		snippet := item.Summary
		if snippet == "" || !strings.Contains(summaryLower, lower) {
			if bytePos := strings.Index(contentLower, lower); bytePos >= 0 {
				runes := []rune(item.Content)
				idx := utf8.RuneCountInString(contentLower[:bytePos])
				start := idx - 60
				if start < 0 {
					start = 0
				}
				end := idx + 140
				if end > len(runes) {
					end = len(runes)
				}
				if start < end && start < len(runes) {
					snippet = string(runes[start:end])
				} else {
					snippet = strings.Join(strings.Fields(item.Content), " ")
				}
			}
		}
		if snippet == "" {
			snippet = item.Title
		}
		results = append(results, result{MaterialID: item.ID, Title: item.Title, Snippet: snippet})
	}
	return map[string]any{"ok": true, "results": results}, nil
}

func (s *Service) deleteMaterial(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "materialId")
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteMaterial(ctx, request); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "removed": request}, nil
}

func (s *Service) digestMaterial(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		MaterialID string `json:"materialId"`
		Focus      string `json:"focus,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.MaterialID = strings.TrimSpace(request.MaterialID)
	request.Focus = bounded(strings.TrimSpace(request.Focus), 500)
	if request.MaterialID == "" {
		return nil, errors.New("materialId is required")
	}
	record, err := s.store.GetMaterial(ctx, request.MaterialID)
	if err != nil {
		return nil, err
	}
	source := bounded(record.Content, 24000)
	prompt := fmt.Sprintf(`请把这份学习资料消化成结构化速记。
资料标题：%s
资料正文：
%s
`, record.Title, source)
	if request.Focus != "" {
		prompt += "重点关注：" + request.Focus + "\n"
	}
	prompt += `返回 JSON：{"title":"速记标题","summary":"3–5 句摘要","keyPoints":["核心要点，最多 8 条"],"structure":[{"heading":"主题","points":["要点"]}],"questions":["建议继续追问的问题，最多 4 条"]}。只返回合法 JSON，不要代码围栏。`
	value := minimalCourseForLesson(lesson.Lesson{CourseID: record.CourseID, CourseTitle: record.Title, Title: record.Title})
	parsed, err := s.generateJSON(ctx, "digest", value, prompt, 6000, func(raw json.RawMessage) error {
		var wire struct {
			Title     string   `json:"title"`
			Summary   string   `json:"summary"`
			KeyPoints []string `json:"keyPoints"`
			Structure []struct {
				Heading string   `json:"heading"`
				Points  []string `json:"points"`
			} `json:"structure"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		if strings.TrimSpace(wire.Summary) == "" && len(wire.KeyPoints) == 0 {
			return errors.New("digest needs a summary or key points")
		}
		return nil
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	var digest map[string]any
	if err := json.Unmarshal(parsed, &digest); err != nil {
		return nil, err
	}
	summary, _ := digest["summary"].(string)
	if summary != "" {
		if updated, updateErr := s.store.UpdateMaterialSummary(ctx, record.ID, bounded(summary, 2000), s.now()); updateErr == nil {
			record = updated
		}
	}
	item, err := s.store.CreateStudyItem(ctx, storage.StudyItem{
		Kind: "digest", Title: record.Title, Subtitle: "长文档消化 · 速记", SourceQuery: record.ID, Content: parsed,
	}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "item": item, "material": record}, nil
}

func cleanStudioContent(kind string, parsed json.RawMessage) (string, json.RawMessage, error) {
	var probe map[string]any
	if err := json.Unmarshal(parsed, &probe); err != nil {
		return "", nil, err
	}
	switch kind {
	case "sheet":
		var wire struct {
			Title    string `json:"title"`
			Sections []struct {
				Heading string   `json:"heading"`
				Items   []string `json:"items"`
			} `json:"sections"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return "", nil, err
		}
		if strings.TrimSpace(wire.Title) == "" {
			wire.Title = "速查表"
		}
		if len(wire.Sections) == 0 {
			return "", nil, errors.New("sheet needs sections")
		}
		encoded, _ := json.Marshal(wire)
		return wire.Title, encoded, nil
	case "notes":
		var wire struct {
			Title    string `json:"title"`
			Overview string `json:"overview"`
			Sections []struct {
				Heading string   `json:"heading"`
				Content string   `json:"content"`
				Items   []string `json:"items"`
			} `json:"sections"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return "", nil, err
		}
		if strings.TrimSpace(wire.Title) == "" {
			wire.Title = "学习笔记"
		}
		if len(wire.Sections) == 0 {
			return "", nil, errors.New("notes need sections")
		}
		encoded, _ := json.Marshal(wire)
		return wire.Title, encoded, nil
	case "cards":
		var wire struct {
			Title string `json:"title"`
			Cards []struct {
				Front string `json:"front"`
				Back  string `json:"back"`
			} `json:"cards"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return "", nil, err
		}
		if len(wire.Cards) == 0 {
			return "", nil, errors.New("flashcard response contained no cards")
		}
		if strings.TrimSpace(wire.Title) == "" {
			wire.Title = "闪卡"
		}
		encoded, _ := json.Marshal(wire)
		return wire.Title, encoded, nil
	case "quiz":
		var wire struct {
			Title string `json:"title"`
			Items []struct {
				Kind        string   `json:"kind"`
				Prompt      string   `json:"prompt"`
				Options     []string `json:"options"`
				Answer      any      `json:"answer"`
				Hints       []string `json:"hints"`
				Explanation string   `json:"explanation"`
				Difficulty  int      `json:"difficulty"`
			} `json:"items"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return "", nil, err
		}
		if len(wire.Items) == 0 {
			return "", nil, errors.New("quiz needs items")
		}
		if strings.TrimSpace(wire.Title) == "" {
			wire.Title = "随堂测验"
		}
		encoded, _ := json.Marshal(wire)
		return wire.Title, encoded, nil
	default:
		return "", nil, fmt.Errorf("unsupported studio kind %q", kind)
	}
}

func (s *Service) generateStudio(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Kind        string   `json:"kind"`
		Focus       string   `json:"focus,omitempty"`
		MaterialIDs []string `json:"materialIds,omitempty"`
		CourseID    string   `json:"courseId,omitempty"`
		UnitID      string   `json:"unitId,omitempty"`
		LessonID    string   `json:"lessonId,omitempty"`
		Count       int      `json:"count,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Kind = strings.ToLower(strings.TrimSpace(request.Kind))
	request.Focus = bounded(strings.TrimSpace(request.Focus), 500)
	switch request.Kind {
	case "sheet", "notes", "quiz", "cards":
	default:
		return nil, fmt.Errorf("unsupported studio kind %q", request.Kind)
	}
	if request.CourseID != "" && (request.UnitID != "" || request.LessonID != "") {
		return s.generateCourseStudio(ctx, request.Kind, request.CourseID, request.UnitID, request.LessonID, request.Focus, request.Count)
	}
	materials := make([]storage.MaterialRecord, 0, len(request.MaterialIDs))
	for _, id := range request.MaterialIDs {
		record, err := s.store.GetMaterial(ctx, strings.TrimSpace(id))
		if err != nil {
			return nil, err
		}
		materials = append(materials, record)
	}
	if len(materials) == 0 {
		return nil, errors.New("materialIds are required for a library study item")
	}
	titles := make([]string, 0, len(materials))
	var excerpts strings.Builder
	for _, item := range materials {
		titles = append(titles, item.Title)
		excerpts.WriteString("\n资料：" + item.Title + "\n" + bounded(item.Content, 12000) + "\n")
	}
	titleBase := strings.Join(titles, " + ")
	if request.Focus != "" {
		titleBase += " · " + request.Focus
	}
	prompt := "你正在基于学习者的资料制作" + map[string]string{"sheet": "一页复习速查表", "notes": "结构化学习笔记", "quiz": "一组练习题", "cards": "一组闪卡"}[request.Kind] + "。\n"
	prompt += "资料标题：" + strings.Join(titles, "、") + "\n资料内容：" + excerpts.String() + "\n"
	if request.Focus != "" {
		prompt += "聚焦：" + request.Focus + "\n"
	}
	switch request.Kind {
	case "sheet":
		prompt += `返回 {"title":"…","sections":[{"heading":"…","items":["…"]}]}，3–6 个部分，内容准确且适合扫读。`
	case "notes":
		prompt += `返回 {"title":"…","overview":"2–3 句概览","sections":[{"heading":"…","content":"1–2 段","items":["要点"]}]}，3–6 个部分。`
	case "quiz":
		prompt += `返回 {"title":"…","items":[{"kind":"choice|blank|number|short","prompt":"…","options":["…"],"answer":0,"hints":["…"],"explanation":"…","difficulty":1}]}，出 5 题，choice 答案为 0-based 索引。`
	case "cards":
		prompt += `返回 {"title":"…","cards":[{"front":"…","back":"…"}]}，出 10 张，一卡一个核心点。`
	}
	prompt += " 只返回合法 JSON，不要代码围栏或多余文字。"
	value := minimalCourseForLesson(lesson.Lesson{Title: titleBase})
	parsed, err := s.generateJSON(ctx, "studio-"+request.Kind, value, prompt, 8000, func(raw json.RawMessage) error {
		_, _, err := cleanStudioContent(request.Kind, raw)
		return err
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if request.Kind == "cards" {
		var wire struct {
			Title string `json:"title"`
			Cards []struct {
				Front string `json:"front"`
				Back  string `json:"back"`
			} `json:"cards"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return nil, err
		}
		if len(wire.Cards) == 0 {
			return map[string]any{"ok": false, "error": "flashcard response contained no cards"}, nil
		}
		contentRaw, _ := json.Marshal(wire)
		item, err := s.store.CreateStudyItem(ctx, storage.StudyItem{Kind: "cards", Title: wire.Title, Subtitle: titleBase, Content: contentRaw}, s.now())
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "item": item}, nil
	}
	title, content, err := cleanStudioContent(request.Kind, parsed)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if strings.TrimSpace(title) == "" {
		title = titleBase
	}
	item, err := s.store.CreateStudyItem(ctx, storage.StudyItem{Kind: request.Kind, Title: title, Subtitle: titleBase, Content: content}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "item": item}, nil
}

func (s *Service) generateCourseStudio(ctx context.Context, kind, courseID, unitID, lessonID, focus string, count int) (any, error) {
	if kind == "sheet" {
		return s.saveSheet(ctx, mustRaw(map[string]any{"courseId": courseID, "unitId": unitID}))
	}
	if kind == "cards" {
		return s.generateFlashcards(ctx, mustRaw(map[string]any{"courseId": courseID, "unitId": unitID, "lessonId": lessonID, "count": count, "idempotencyKey": fmt.Sprintf("studio-%d", s.now().UnixNano())}))
	}
	if kind == "quiz" {
		if lessonID == "" && unitID == "" {
			return nil, errors.New("unitId or lessonId is required")
		}
		return s.generatePractice(ctx, mustRaw(map[string]any{"courseId": courseID, "unitId": unitID, "lessonId": lessonID, "mode": "quiz", "focus": focus, "count": count, "idempotencyKey": fmt.Sprintf("studio-%d", s.now().UnixNano())}))
	}
	value, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return nil, err
	}
	prompt := "请为课程《" + value.Title + "》整理一份结构化学习笔记。\n目标：" + value.Goal + "\n范围：\n"
	for _, unit := range value.Units {
		if unitID != "" && unit.ID != unitID {
			continue
		}
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				prompt += "- " + entry.Title + "：" + entry.Summary + "\n"
			}
		}
	}
	if focus != "" {
		prompt += "聚焦：" + focus + "\n"
	}
	prompt += `返回 {"title":"…","overview":"2–3 句概览","sections":[{"heading":"…","content":"1–2 段","items":["要点"]}]}，3–6 个部分。只返回合法 JSON。`
	parsed, err := s.generateJSON(ctx, "studio-notes", value, prompt, 7000, func(raw json.RawMessage) error { _, _, err := cleanStudioContent("notes", raw); return err })
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	title, content, err := cleanStudioContent("notes", parsed)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	item, err := s.store.CreateStudyItem(ctx, storage.StudyItem{Kind: "notes", Title: title, Subtitle: value.Title, Content: content}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "item": item}, nil
}

func (s *Service) listStudio(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Kind string `json:"kind,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	items, err := s.store.ListStudyItems(ctx, strings.ToLower(strings.TrimSpace(request.Kind)))
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items}, nil
}

func (s *Service) getStudio(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "itemId")
	if err != nil {
		return nil, err
	}
	item, err := s.store.GetStudyItem(ctx, request)
	if err != nil {
		return nil, err
	}
	return map[string]any{"item": item, "ok": true}, nil
}

func (s *Service) deleteStudio(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "itemId")
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteStudyItem(ctx, request); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "removed": request}, nil
}
