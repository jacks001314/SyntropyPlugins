package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ai_teacher_board/internal/exam"
)

// assessmentRepairSystemPrompt is the narrow repair pass that runs after the
// paper has been authored. Real answer pages often print "作图略" or
// "证明见解析" and models copy that into the reference answer / rubric; the
// repair pass rewrites only those written-response fields from the reasoning
// the model already produced, so the grader and the report get real worked
// solutions and step-by-step scoring points. Everything else stays untouched.
const assessmentRepairSystemPrompt = `你是 AI 教师黑板考试系统的参考答案教研员。输入是一份已经整理好的试卷中若干道简答/解答/证明题的当前内容，以及它们存在的具体问题。请只补全列出的字段，返回修订后的文本。

规则：
- 只能改写列出的字段（answer 参考答案 / explanation 解析 / rubric 评分要点），题干、选项、分值、题号一律不要改动，也不要新增或删除题目。
- answer 必须是可以直接核对和教学的完整参考解答：写出关键推理步骤、依据与最终结论。原卷答案写的「作图略」「证明见解析」「略」不能保留：作图题要写清作法（作什么点/线、与谁对称、交点是什么、为什么），证明题要写出每一步的依据（如全等判定条件、角平分线/垂直平分线性质、等量代换）与结论。
- explanation 写出清晰的解题思路与关键步骤，不能只写结论。
- rubric 必须是 2–5 条可独立给分的评分要点，每条对应一个关键步骤或最终结论，并写明分值（各条分值之和等于该题满分）；不能只写一句话、不能写「略」。
- 所有数学公式用 $...$ 或 $$...$$ LaTeX；原卷题干里已有的数学表达式保持一致，不要改动题目条件，不要编造原卷没有的数据。
- 只返回 JSON：{"fixes":[{"itemId":"q-22","answer":"...","explanation":"...","rubric":["...","..."]}]}，每个 itemId 只出现一次，只包含需要修订的字段。不要输出代码围栏或解释文字。`

type assessmentRepairFix struct {
	ItemID      string
	Answer      *string
	Explanation *string
	Rubric      []string
}

func (s *Service) repairAssessmentQuality(ctx context.Context, tracker *jobTracker, items []exam.AssessmentItem, examTitle string) ([]exam.AssessmentItem, map[string]any) {
	notes := []string{}
	initial := inspectAssessmentPlaceholders(items)
	if len(initial) == 0 {
		return items, map[string]any{"found": 0, "fixed": 0, "remaining": []string{}}
	}
	byID := func(id string) int {
		for index := range items {
			if items[index].ID == id {
				return index
			}
		}
		return -1
	}
	fixedFields := map[string]bool{}
	for round := 0; round < 2; round++ {
		findings := inspectAssessmentPlaceholders(items)
		if len(findings) == 0 {
			break
		}
		prompt := buildAssessmentRepairPrompt(examTitle, items, findings)
		if tracker != nil {
			tracker.setPhase("authoring", 0, 1, fmt.Sprintf("智能体正在补全参考答案与评分要点（第 %d 轮）", round+1))
		}
		text, _, err := s.runAssessmentAgentChat(ctx, tracker, assessmentRepairSystemPrompt, prompt)
		if err != nil {
			notes = append(notes, fmt.Sprintf("第 %d 轮修订调用失败：%v", round+1, err))
			break
		}
		fixes, parseErr := parseAssessmentRepairFixes(text)
		if parseErr != nil || len(fixes) == 0 {
			notes = append(notes, fmt.Sprintf("第 %d 轮修订未返回可用的 fixes", round+1))
			break
		}
		changed := 0
		for _, fix := range fixes {
			index := byID(fix.ItemID)
			if index < 0 {
				continue
			}
			item := &items[index]
			if fix.Answer != nil && strings.TrimSpace(*fix.Answer) != "" {
				before := assessmentAnswerText(item.Answer)
				if strings.TrimSpace(*fix.Answer) != strings.TrimSpace(before) {
					item.Answer = strings.TrimSpace(*fix.Answer)
					fixedFields[item.ID+"|answer"] = true
					changed++
				}
			}
			if fix.Explanation != nil && strings.TrimSpace(*fix.Explanation) != "" && strings.TrimSpace(*fix.Explanation) != strings.TrimSpace(item.Explanation) {
				item.Explanation = strings.TrimSpace(*fix.Explanation)
				fixedFields[item.ID+"|explanation"] = true
				changed++
			}
			if len(fix.Rubric) > 0 && strings.Join(fix.Rubric, "\n") != strings.Join(item.Rubric, "\n") {
				item.Rubric = fix.Rubric
				fixedFields[item.ID+"|rubric"] = true
				changed++
			}
		}
		if changed == 0 {
			notes = append(notes, fmt.Sprintf("第 %d 轮修订没有带来任何改动", round+1))
			break
		}
	}
	remaining := inspectAssessmentPlaceholders(items)
	return items, map[string]any{
		"found": len(initial), "fixed": len(fixedFields), "remaining": findingsText(remaining), "notes": notes,
	}
}

func findingsText(findings []assessmentPlaceholderFinding) []string {
	out := make([]string, 0, len(findings))
	for _, finding := range findings {
		out = append(out, fmt.Sprintf("q-%d %s: %s", finding.Number, finding.Field, finding.Problem))
	}
	return out
}

func buildAssessmentRepairPrompt(examTitle string, items []exam.AssessmentItem, findings []assessmentPlaceholderFinding) string {
	type repairItem struct {
		ItemID      string   `json:"itemId"`
		Number      int      `json:"number"`
		Kind        string   `json:"kind"`
		Points      float64  `json:"points"`
		Prompt      string   `json:"prompt"`
		Answer      string   `json:"answer"`
		Explanation string   `json:"explanation"`
		Rubric      []string `json:"rubric"`
		Problems    []string `json:"problems"`
		Guidance    []string `json:"guidance"`
	}
	index := map[string]int{}
	for i, item := range items {
		index[item.ID] = i
	}
	order := []string{}
	payload := map[string]*repairItem{}
	for _, finding := range findings {
		key := fmt.Sprintf("q-%d", finding.Number)
		entry, ok := payload[key]
		if !ok {
			pos, found := index[finding.ItemID]
			if !found {
				continue
			}
			item := items[pos]
			entry = &repairItem{
				ItemID: item.ID, Number: item.Number, Kind: item.Kind, Points: item.Points,
				Prompt: truncateRunes(item.Prompt, 1200), Answer: assessmentAnswerText(item.Answer),
				Explanation: item.Explanation, Rubric: append([]string{}, item.Rubric...),
			}
			payload[key] = entry
			order = append(order, key)
		}
		entry.Problems = append(entry.Problems, finding.Field+"（"+finding.Problem+"）")
		entry.Guidance = append(entry.Guidance, finding.Guidance)
	}
	list := make([]*repairItem, 0, len(order))
	for _, key := range order {
		list = append(list, payload[key])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "考试《%s》共有 %d 道题。以下 %d 道简答/解答/证明题的参考答案或评分要点需要补全。请依据题干与已有解析，把每一道题列出的问题全部修订。\n", examTitle, len(items), len(list))
	b.WriteString("注意：只改 answer / explanation / rubric 中确实有问题的字段；返回的 rubric 必须是 2–5 条带分值的步骤要点，各条分值之和等于该题 points。\n\n")
	encoded, _ := json.MarshalIndent(map[string]any{"items": list}, "", "  ")
	b.Write(encoded)
	b.WriteString("\n\n只返回 JSON：{\"fixes\":[...]}，不要代码围栏。")
	return b.String()
}

// parseAssessmentRepairFixes accepts the repair reply in the shapes models
// actually use: {"fixes":[...]}, {"items":[...]} or a bare array; keys may be
// camelCase or snake_case, rubric may be a string or an array.
func parseAssessmentRepairFixes(text string) ([]assessmentRepairFix, error) {
	// A bare JSON array is a valid reply shape; extractJSONObject only reads
	// objects, so wrap it under the canonical envelope first.
	trimmed := strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if strings.HasPrefix(trimmed, "[") {
		trimmed = `{"fixes":` + trimmed + `}`
	}
	raw, err := extractJSONObject(trimmed)
	if err != nil {
		return nil, err
	}
	var entries []map[string]json.RawMessage
	var probe map[string]json.RawMessage
	if json.Unmarshal(raw, &probe) == nil {
		lowerEnvelope := make(map[string]json.RawMessage, len(probe))
		for key, value := range probe {
			lowerEnvelope[strings.ToLower(strings.TrimSpace(key))] = value
		}
		for _, key := range []string{"fixes", "fix", "items", "results", "questions", "data"} {
			if list, ok := lowerEnvelope[key]; ok {
				var decoded []map[string]json.RawMessage
				if json.Unmarshal(list, &decoded) == nil && len(decoded) > 0 {
					entries = decoded
					break
				}
			}
		}
	}
	if len(entries) == 0 {
		var bare []map[string]json.RawMessage
		if json.Unmarshal(raw, &bare) == nil {
			entries = bare
		}
	}
	fixes := make([]assessmentRepairFix, 0, len(entries))
	for _, entry := range entries {
		lower := make(map[string]json.RawMessage, len(entry))
		for key, value := range entry {
			lower[strings.ToLower(strings.TrimSpace(key))] = value
		}
		fix := assessmentRepairFix{}
		for _, alias := range []string{"itemid", "item_id", "id", "qid", "number"} {
			if v, ok := lower[alias]; ok {
				var text string
				if json.Unmarshal(v, &text) == nil && strings.TrimSpace(text) != "" {
					fix.ItemID = normalizeRepairItemID(text, alias == "number")
					break
				}
				var number float64
				if json.Unmarshal(v, &number) == nil && number > 0 {
					fix.ItemID = fmt.Sprintf("q-%d", int(number))
					break
				}
			}
		}
		if fix.ItemID == "" {
			continue
		}
		for _, alias := range []string{"answer", "reference", "referenceanswer", "reference_answer"} {
			if v, ok := lower[alias]; ok {
				var text string
				if json.Unmarshal(v, &text) == nil && strings.TrimSpace(text) != "" {
					fix.Answer = &text
					break
				}
			}
		}
		for _, alias := range []string{"explanation", "analysis", "solution", "解析"} {
			if v, ok := lower[alias]; ok {
				var text string
				if json.Unmarshal(v, &text) == nil && strings.TrimSpace(text) != "" {
					fix.Explanation = &text
					break
				}
			}
		}
		for _, alias := range []string{"rubric", "rubrics", "criteria", "scoringpoints", "keypoints"} {
			if v, ok := lower[alias]; ok {
				if parsed := flexibleStringSlice(v); len(parsed) > 0 {
					fix.Rubric = parsed
					break
				}
			}
		}
		fixes = append(fixes, fix)
	}
	return fixes, nil
}

func normalizeRepairItemID(raw string, numeric bool) string {
	text := strings.TrimSpace(raw)
	if !numeric {
		lower := strings.ToLower(text)
		if strings.HasPrefix(lower, "q-") || strings.HasPrefix(lower, "q_") {
			return "q-" + lower[2:]
		}
	}
	if numeric || (len(text) > 0 && text[0] >= '0' && text[0] <= '9') {
		digits := strings.TrimLeft(text, "0")
		digits = strings.TrimFunc(digits, func(r rune) bool { return r < '0' || r > '9' })
		if digits != "" {
			return "q-" + digits
		}
	}
	return text
}
