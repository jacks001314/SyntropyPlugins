package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/flashcard"
	"ai_teacher_board/internal/practice"
)

type practiceGenerateRequest struct {
	CourseID       string   `json:"courseId"`
	LessonID       string   `json:"lessonId,omitempty"`
	UnitID         string   `json:"unitId,omitempty"`
	Mode           string   `json:"mode,omitempty"`
	Focus          string   `json:"focus,omitempty"`
	ConceptIDs     []string `json:"conceptIds,omitempty"`
	Count          int      `json:"count,omitempty"`
	IdempotencyKey string   `json:"idempotencyKey,omitempty"`
}

// generatePractice creates a durable practice set for one lesson or an entire
// unit. Public questions never leak their answers; grading and explanations
// are stored by the existing practice service.
func (s *Service) generatePractice(ctx context.Context, raw json.RawMessage) (any, error) {
	var request practiceGenerateRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.LessonID = strings.TrimSpace(request.LessonID)
	request.UnitID = strings.TrimSpace(request.UnitID)
	if request.CourseID == "" || (request.LessonID == "" && request.UnitID == "") {
		return nil, errors.New("courseId and one of lessonId or unitId are required")
	}
	if request.Count <= 0 || request.Count > 20 {
		request.Count = 5
	}
	value, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	idKey := s.idempotencyKey("generate-practice", request.IdempotencyKey)
	if len(request.ConceptIDs) > 0 && request.LessonID == "" {
		return nil, errors.New("conceptIds requires lessonId")
	}
	if len(request.ConceptIDs) > 1 {
		return nil, errors.New("an adaptive drill focuses on one concept at a time")
	}
	title, promptOutline, conceptIDs := practiceContext(value, request.LessonID, request.UnitID, request.Mode)
	if strings.TrimSpace(title) == "" {
		return nil, errors.New("lesson or unit was not found in the course")
	}
	if len(request.ConceptIDs) == 1 {
		matched := false
		for _, id := range conceptIDs {
			if id == request.ConceptIDs[0] {
				matched = true
			}
		}
		if !matched {
			return nil, errors.New("the requested conceptId is not in this lesson")
		}
		conceptIDs = []string{request.ConceptIDs[0]}
		request.Focus = strings.TrimSpace(request.Focus)
		if request.Focus == "" {
			request.Focus = request.ConceptIDs[0]
		}
		if request.Mode == "" {
			request.Mode = "drill"
		}
	}
	requestHash := hashRequest(map[string]any{"course": request.CourseID, "lesson": request.LessonID, "unit": request.UnitID, "mode": request.Mode, "focus": request.Focus, "conceptIds": request.ConceptIDs, "count": request.Count})
	sets, err := s.store.ListPracticeSets(ctx)
	if err != nil {
		return nil, err
	}
	for _, existing := range sets {
		if existing.Title == title+" · "+idKey {
			return existing.Public(), nil
		}
	}
	prompt := fmt.Sprintf("请为课程《%s》的「%s」设计 %d 道高质量练习题。目标：%s\n", value.Title, title, request.Count, value.Goal)
	prompt += "学习者水平：" + value.Level + "。优先覆盖概念理解、计算与迁移应用，不要出纯记忆或重复题。\n"
	if request.Mode == "drill" {
		prompt += "这是一次只针对薄弱知识点的短练，需换问法和数字避免常见重复题，从易到难。\n"
	}
	prompt += "本范围大纲与知识点：\n" + promptOutline + "\n"
	if len(request.ConceptIDs) == 1 {
		label := request.Focus
		if label == request.ConceptIDs[0] {
			label = ""
			for _, unit := range value.Units {
				for _, lecture := range unit.Lectures {
					for _, entry := range lecture.Lessons {
						for _, concept := range entry.Concepts {
							if concept.ID == request.ConceptIDs[0] {
								label = concept.Label
							}
						}
					}
				}
			}
		}
		prompt += "只练一个知识点：" + bounded(label, 200) + "（" + request.ConceptIDs[0] + "）。所有题都必须直接考查它，不要混入同讲其它概念的独立题目；从识别、计算到新情境迁移逐步加深。\n"
	} else if request.Focus != "" {
		prompt += "特别关注：" + bounded(request.Focus, 300) + "\n"
	}
	prompt += "每个 item 的结构：{kind:'choice|multi|blank|number|short|work', prompt:'…', options:['…'], answer:…, tolerance:0, unit:'', hints:['…'], explanation:'…', rubric:['…'], difficulty:1, conceptIds:['cpt-…']}。\n"
	prompt += "choice 必须恰好 4 个选项且 answer 是正确选项的 0-based 索引；多选更合适时用 multi（4–5 个选项、answer 为 2 个以上正确选项的索引数组，题干注明“多选”）；blank answer 是可接受字符串的数组；number answer 为数值并可带 tolerance；short/work 的 answer 为示例答案，rubric 为 2–4 条分步要点。\n"
	prompt += "数学与变量在题目和解析中用 $…$ 行内 LaTeX；每个 item 给 1–2 条不直接泄露答案的 hints 和简洁 explanation。至少两道问概念为什么，至少一道应用到新情境。\n"
	prompt += "只返回 JSON：{\"items\":[...]}，不要代码围栏或其它文字。"
	resultRaw, err := s.generateJSON(ctx, "practice", value, prompt, maxPracticeTokens(request.Count), func(parsed json.RawMessage) error {
		_, parseErr := constructPractice(value, request, title, conceptIDs, parsed)
		return parseErr
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	generated, err := constructPractice(value, request, title, conceptIDs, resultRaw)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if generated.LessonID == "" && request.LessonID != "" {
		generated.LessonID = request.LessonID
	}
	// Practice evidence joins lessons(id), so a set created from an outline id
	// must point at the persisted lesson once one exists. Before a lesson is
	// prepared there is nothing to join and the outline id stays for display.
	if generated.LessonID != "" {
		for ui := range value.Units {
			for li := range value.Units[ui].Lectures {
				for _, entry := range value.Units[ui].Lectures[li].Lessons {
					if entry.ID == generated.LessonID && strings.TrimSpace(entry.LessonID) != "" {
						generated.LessonID = strings.TrimSpace(entry.LessonID)
					}
				}
			}
		}
	}
	generated.ID = ""
	generated.CourseID = value.ID
	generated.Title = title + " · " + idKey
	generated.CreatedAt, generated.UpdatedAt = s.now(), s.now()
	if err := generated.Normalize(); err != nil {
		return nil, err
	}
	id, err := s.newID("prs")
	if err != nil {
		return nil, err
	}
	generated.ID = id
	created, err := s.store.CreatePracticeSet(ctx, generated, idKey, requestHash)
	if err != nil {
		return nil, err
	}
	_ = s.store.CompleteRequestsForCourse(ctx, value.ID, "practice", "intake")
	return created.Public(), nil
}

func maxPracticeTokens(count int) int { return 2000 + count*900 }

func practiceContext(value course.Course, lessonID, unitID, mode string) (string, string, []string) {
	if lessonID != "" {
		for _, unit := range value.Units {
			for _, lecture := range unit.Lectures {
				for _, entry := range lecture.Lessons {
					if entry.LessonID == lessonID || entry.ID == lessonID {
						out := "- " + entry.Title + "：" + entry.Summary + "\n"
						ids := conceptStrings(entry.Concepts)
						if len(entry.Objectives) > 0 {
							out += "- 目标：" + strings.Join(entry.Objectives, "；") + "\n"
						}
						if len(ids) > 0 {
							out += "- 可用概念 conceptId：" + strings.Join(ids, "、") + "；conceptIds 只能填这些值。\n"
						}
						return "课后练习 · " + entry.Title, out, ids
					}
				}
			}
		}
	}
	for _, unit := range value.Units {
		if unit.ID != unitID {
			continue
		}
		var out strings.Builder
		ids := []string{}
		for _, lecture := range unit.Lectures {
			out.WriteString("章节：" + lecture.Title + "\n")
			for _, entry := range lecture.Lessons {
				if lessonID != "" {
					// A concept drill uses this lesson's full outline as context,
					// but its numbered cards must only target the requested concept.
					out.WriteString("- 参考讲次（不是出题范围）：" + entry.Title + "：" + entry.Summary + "\n")
					continue
				}
				out.WriteString("- " + entry.Title + "：" + entry.Summary + "\n")
				for _, concept := range entry.Concepts {
					if concept.ID != "" {
						out.WriteString("  概念 " + concept.ID + "=" + concept.Label + "\n")
					}
				}
				ids = append(ids, conceptStrings(entry.Concepts)...)
			}
		}
		label := "单元测验 · " + unit.Title
		if mode == "flashcards" {
			label = "单元闪卡 · " + unit.Title
		}
		return label, out.String(), ids
	}
	return "", "", nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func conceptStrings(concepts []course.Concept) []string {
	result := make([]string, 0, len(concepts))
	for _, concept := range concepts {
		if concept.ID != "" {
			result = append(result, concept.ID)
		}
	}
	return result
}

func constructPractice(value course.Course, request practiceGenerateRequest, title string, conceptIDs []string, raw json.RawMessage) (practice.Set, error) {
	var wire struct {
		Items []practice.Item `json:"items"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return practice.Set{}, err
	}
	if len(wire.Items) == 0 {
		return practice.Set{}, errors.New("practice response contained no items")
	}
	if len(wire.Items) > request.Count {
		wire.Items = wire.Items[:request.Count]
	}
	known := map[string]struct{}{}
	for _, id := range conceptIDs {
		known[id] = struct{}{}
	}
	prefix := "gen"
	if request.IdempotencyKey != "" {
		prefix = request.IdempotencyKey
	}
	for index := range wire.Items {
		item := &wire.Items[index]
		item.ID = fmt.Sprintf("item-%s-%d", prefix, index+1)
		if len(conceptIDs) > 0 {
			// Models often invent descriptive ids such as "cpt-linear-combination".
			// Keep ids that match the course, and map anything else onto the
			// scoped concepts so evidence still lands on the right knowledge point.
			kept := make([]string, 0, len(item.ConceptIDs))
			for _, id := range item.ConceptIDs {
				if _, ok := known[id]; ok && !containsString(kept, id) {
					kept = append(kept, id)
				}
			}
			if len(kept) == 0 {
				for _, id := range conceptIDs {
					if len(kept) < 2 && !containsString(kept, id) {
						kept = append(kept, id)
					}
				}
			}
			if len(request.ConceptIDs) == 1 {
				kept = []string{request.ConceptIDs[0]}
			}
			item.ConceptIDs = kept
		}
		if len(request.ConceptIDs) == 1 && len(item.ConceptIDs) > 0 {
			for _, id := range item.ConceptIDs {
				if id != request.ConceptIDs[0] {
					return practice.Set{}, fmt.Errorf("focused practice item must only test %s", request.ConceptIDs[0])
				}
			}
		}
		item.Prompt = strings.TrimSpace(item.Prompt)
		item.Kind = strings.ToLower(strings.TrimSpace(item.Kind))
		if item.Prompt == "" {
			return practice.Set{}, fmt.Errorf("item %d has empty prompt", index+1)
		}
		if item.Kind == "short" || item.Kind == "work" {
			if len(item.Rubric) == 0 {
				item.Rubric = []string{"结论正确", "关键推理或步骤完整", "表达清楚"}
			}
			if item.Answer == nil {
				item.Answer = ""
			}
		}
	}
	set := practice.Set{CourseID: value.ID, LessonID: request.LessonID, Title: title + " · " + prefix, Items: wire.Items}
	if err := set.Normalize(); err != nil {
		return practice.Set{}, err
	}
	return set, nil
}

type flashcardGenerateRequest struct {
	CourseID       string `json:"courseId"`
	UnitID         string `json:"unitId,omitempty"`
	LessonID       string `json:"lessonId,omitempty"`
	Count          int    `json:"count,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

func (s *Service) generateFlashcards(ctx context.Context, raw json.RawMessage) (any, error) {
	var request flashcardGenerateRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.UnitID = strings.TrimSpace(request.UnitID)
	request.LessonID = strings.TrimSpace(request.LessonID)
	if request.CourseID == "" || (request.UnitID == "" && request.LessonID == "") {
		return nil, errors.New("courseId and a unitId or lessonId are required")
	}
	if request.Count <= 0 || request.Count > 60 {
		request.Count = 12
	}
	value, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	key := s.idempotencyKey("generate-cards", request.IdempotencyKey)
	title, outline, ids := practiceContext(value, request.LessonID, request.UnitID, "flashcards")
	if title == "" {
		return nil, errors.New("lesson or unit was not found")
	}
	prefix := strings.TrimPrefix(key, "generate-cards-")
	requestHash := hashRequest(map[string]any{"course": value.ID, "lesson": request.LessonID, "unit": request.UnitID, "count": request.Count})
	allCards, err := s.store.ListFlashcards(ctx, false)
	if err != nil {
		return nil, err
	}
	deck := make([]flashcard.Card, 0, request.Count)
	for _, card := range allCards {
		if strings.HasPrefix(card.ID, "card-"+prefix+"-") {
			deck = append(deck, card)
		}
	}
	if len(deck) > 0 {
		return map[string]any{"cards": deck, "count": len(deck)}, nil
	}
	prompt := fmt.Sprintf("请为《%s》的「%s」制作 %d 张间隔复习闪卡，覆盖关键定义、公式、识别条件、易错点与简单例子，不要卡片只是抄原句。\n", value.Title, title, request.Count)
	prompt += "范围：\n" + outline + "\n"
	prompt += "每张 {front:'单一明确的问题或提示', back:'先给答案再给1–2句解释，可用 $…$ 数学公式', conceptIds:['cpt-…'], tags:['…']}。\n"
	prompt += "考点来自上面提供的 conceptIds，一张卡只考一个核心点。只返回 JSON：{\"cards\":[...]}，无代码围栏或多余文字。"
	resultRaw, err := s.generateJSON(ctx, "flashcards", value, prompt, 2000+request.Count*220, func(parsed json.RawMessage) error {
		_, err := constructCards(value, request, key, ids, parsed)
		return err
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	cards, err := constructCards(value, request, key, ids, resultRaw)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	now := s.now()
	created, err := s.store.CreateFlashcards(ctx, cards, key, requestHash, now)
	if err != nil {
		return nil, err
	}
	_ = s.store.CompleteRequestsForCourse(ctx, value.ID, "intake")
	return map[string]any{"cards": created, "count": len(created)}, nil
}

func constructCards(value course.Course, request flashcardGenerateRequest, key string, conceptIDs []string, raw json.RawMessage) ([]flashcard.Card, error) {
	var wire struct {
		Cards []struct {
			Front      string   `json:"front"`
			Back       string   `json:"back"`
			ConceptID  string   `json:"conceptId"`
			ConceptIDs []string `json:"conceptIds"`
			Tags       []string `json:"tags"`
		} `json:"cards"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	if len(wire.Cards) == 0 {
		return nil, errors.New("flashcard response contained no cards")
	}
	if len(wire.Cards) > request.Count {
		wire.Cards = wire.Cards[:request.Count]
	}
	cards := make([]flashcard.Card, 0, len(wire.Cards))
	prefix := strings.TrimPrefix(key, "generate-cards-")
	for _, item := range wire.Cards {
		if strings.TrimSpace(item.Front) == "" || strings.TrimSpace(item.Back) == "" {
			continue
		}
		card := flashcard.Card{ID: fmt.Sprintf("card-%s-%d", prefix, len(cards)+1), CourseID: value.ID, LessonID: request.LessonID, Front: item.Front, Back: item.Back}
		if len(item.ConceptIDs) > 0 {
			card.ConceptID = item.ConceptIDs[0]
		} else if item.ConceptID != "" {
			card.ConceptID = item.ConceptID
		}
		cards = append(cards, card)
	}
	if len(cards) == 0 {
		return nil, errors.New("flashcard response had no usable front and back")
	}
	if len(cards) > 60 {
		cards = cards[:60]
	}
	if err := flashcard.ValidateBatch(cards); err != nil {
		return nil, err
	}
	return cards, nil
}
