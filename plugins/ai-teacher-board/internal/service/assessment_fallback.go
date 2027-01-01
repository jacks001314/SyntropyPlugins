package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ai_teacher_board/internal/exam"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

// The desktop plugin app is invoked with a user principal but without a bound
// Agent principal. The host intentionally rejects agent.run in that context
// ("plugin agent run requires an Agent grant and plugin gateway"). The
// plugin's own work (reading materials, submitting items/grades) is still
// authorized through the app gateway, so those calls can run as a single
// no-tool agent.chat turn with the working-directory content embedded in the
// prompt. agent.run stays the primary tool-enabled path whenever a grant is
// present.
const assessmentGenerateChatSystemPrompt = `你是 AI 教师黑板考试系统的出题教师。

当前是插件内部的“无工具单轮模式”：本轮没有向模型提供任何工具。忽略 agent.md 中关于 call_v2_plugin、teacher.exam_* 工具调用的说明；不要调用工具，不要假装调用工具，也不要要求先读取工作目录。用户消息已经包含全部允许你使用的资料与规则，请直接完成任务。

只输出一个合法的 JSON 对象，顶层字段为 items 与 feedback：
{"items":[...],"feedback":"简短说明题量、分值与异常（没有异常可留空）"}
不要输出 Markdown 代码围栏、解释文字、思维过程或任何 JSON 之外的字符。

items 中每道题都必须包含（键名严格使用下列英文名，不要用 type 代替 kind）：
- id：字符串，从 "q-1" 开始按题号顺序递增；number：整数题号，从 1 开始。
- kind：只能是 choice（单选）| multi（多选）| blank（填空）| number（数值）| short（简答）| work（过程/解答）| order（排序）之一；不要写中文题型。
- prompt：完整题干，使用 Markdown；公式用 $...$ 或 $$...$$（LaTeX）；表格用 Markdown 表格语法；几何/函数图形用 svg（安全内联 SVG：不含脚本、事件属性、外链）或 plot（函数图数据）。
- options：choice/multi/order 必填，至少两个字符串选项；只写选项正文，不要带 "A." 前缀；选项里的公式同样用 $...$，不能留空选项；其他题型写 []。
- answer：choice 填正确选项字母（如 "B"）；multi/order 填字母数组（如 ["A","C"]）；blank 填可接受答案数组（如 ["15"]）；number 填数值；short/work 填参考答案。
- points：数字分值（> 0），资料给出每题分值时按原分值；不要写成字符串。
- tolerance：数值题可选数字；unit：单位字符串；rubric：字符串数组，每项一条评分要点（即使只有一条也写成数组）；explanation：解析字符串；difficulty：1-5 的整数。
- source：资料名，page：页码（没有则省略或留空）。

资料完整性是最高优先级：上传资料是试卷时，必须整理资料中的全部原题，不得只出少量题。`

const assessmentGradingChatSystemPrompt = `你是 AI 教师黑板考试系统的严谨判卷教师。

当前是插件内部的“无工具单轮模式”：本轮没有向模型提供任何工具。忽略 agent.md 中关于 call_v2_plugin、teacher.exam_* 工具调用的说明；不要调用工具，不要假装调用工具，也不要要求读取文件。用户消息已经包含全部题目、参考答案、评分标准与考生答案。

只输出一个合法的 JSON 对象，顶层字段为 grades 与 feedback：
{"grades":[{"itemId":"q-1","points":4,"feedback":"...","reference":"...","keyPoints":["..."],"needsReview":false}],"feedback":"总评"}
不要输出 Markdown 代码围栏、解释文字或 JSON 之外的字符。

评分要求：
- 必须为试卷中的每一道题都给出恰好一条 grade，itemId 必须与输入一致，不得遗漏，不得编造新题。
- points 必须在 0 到该题满分之间，可给部分分；客观题按标准答案判断（多选/排序按集合或顺序，数值题考虑 tolerance）；简答与过程题依据 rubric/参考答案、推理完整性和结论给分。
- feedback 用简洁具体的中文指出正确点、失分原因与如何改进；reference 写参考答案摘要；keyPoints 写关键得分点。
- 无法确定时给出保守部分分并把 needsReview 设为 true，同时说明原因；不要虚构考生未提交的答案。`

const assessmentFallbackMaxMaterialBytes = 1 << 20

// isAgentRunUnavailable reports whether agent.run failed before contacting a
// model because this installation has no bound Agent grant / plugin gateway.
// Cancellation, timeouts and upstream model errors are not eligible for a
// fallback retry.
func isAgentRunUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(err.Error()))
	for _, needle := range []string{
		"plugin agent run requires an agent grant",
		"plugin agent grant is unavailable",
		"requires an agent grant and plugin gateway",
		"plugin agent runtime is unavailable",
		"plugin agent runtime is not configured",
		"plugin host capability is not granted to the current user",
	} {
		if strings.Contains(message, needle) {
			return true
		}
	}
	return false
}

// runAssessmentAgentChat executes one no-tool agent.chat turn and returns the
// final text plus model name, preferring the final payload over streamed
// deltas so a provider that only returns a completed message still works.
func (s *Service) runAssessmentAgentChat(ctx context.Context, tracker *jobTracker, system, prompt string) (string, string, error) {
	if s.hostCaller != nil {
		ctx = pluginruntime.WithHostCaller(ctx, s.hostCaller)
	}
	// Match the agent.run contract used by the primary paths: the system prompt
	// travels in the top-level "system" field (appended after agent.md by the
	// host) and messages carries only the user turn, so instructions are never
	// duplicated in the developer prompt.
	params := map[string]any{
		"system": system,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	var streamed strings.Builder
	rawResult, err := pluginruntime.AgentChat(ctx, params, func(event pluginruntime.HostEvent) {
		if event.Event != "delta" {
			return
		}
		var delta struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(event.Data, &delta) != nil || delta.Text == "" {
			return
		}
		streamed.WriteString(delta.Text)
		tracker.delta(delta.Text)
	})
	if err != nil {
		return "", "", err
	}
	text, model := decodeAgentRunText(rawResult)
	if strings.TrimSpace(text) == "" {
		text = streamed.String()
	}
	if strings.TrimSpace(text) == "" {
		return "", model, errors.New("单轮模型没有返回正文")
	}
	return text, model, nil
}

func readLimitedAssessmentText(dir, name string) (string, error) {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "", nil
	}
	target := filepath.Join(dir, base)
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if info.Size() > assessmentFallbackMaxMaterialBytes {
		return "", fmt.Errorf("资料文本 %s 超过 %d 字节的无工具上下文上限", base, assessmentFallbackMaxMaterialBytes)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(data), "")), nil
}

// assessmentMaterialBundle returns the text of every source the no-tool
// fallback may use. Uploaded documents take precedence and are included in
// full; there is no fixed question count or silent truncation. If the source
// would exceed the host's agent.chat payload budget the caller receives an
// explicit error instead of a paper built from a partial upload.
func (s *Service) assessmentMaterialBundle(value exam.Assessment, dir string) (string, error) {
	var b strings.Builder
	used := 0
	appendSection := func(heading, body string) error {
		body = strings.TrimSpace(body)
		if body == "" {
			return nil
		}
		section := "\n\n### " + heading + "\n\n" + body + "\n"
		used += len(section)
		if used > assessmentFallbackMaxMaterialBytes {
			return fmt.Errorf("资料文本合计超过 %d 字节的无工具上下文上限，无法保证不遗漏题目", assessmentFallbackMaxMaterialBytes)
		}
		b.WriteString(section)
		return nil
	}
	if len(value.Files) > 0 {
		for index, file := range value.Files {
			text := ""
			if file.Extracted != "" {
				loaded, err := readLimitedAssessmentText(dir, file.Extracted)
				if err == nil {
					text = loaded
				}
			}
			if text == "" && file.Stored != "" {
				// Older uploads may not have an extracted copy yet; try once
				// from the preserved original. Read at most 40 MiB to avoid
				// loading a very large binary into the plugin process.
				if original, err := os.Open(filepath.Join(dir, filepath.Base(file.Stored))); err == nil {
					buf := make([]byte, 40<<20)
					n, _ := original.Read(buf)
					_ = original.Close()
					if extracted, _, _, warning := extractTextForAssessment(file.Name, buf[:n]); strings.TrimSpace(extracted) != "" {
						text = extracted
					} else if warning != "" && file.Warning == "" {
						file.Warning = warning
					}
				}
			}
			if text == "" {
				note := "（该文件没有可抽取的文字层，无工具回退无法读取）"
				if file.Warning != "" {
					note += " " + file.Warning
				}
				text = note
			}
			heading := fmt.Sprintf("上传资料 %d：%s", index+1, file.Name)
			if file.Pages > 0 {
				heading += fmt.Sprintf("（共 %d 页）", file.Pages)
			}
			if err := appendSection(heading, text); err != nil {
				return "", err
			}
		}
		return strings.TrimSpace(b.String()), nil
	}
	// Course-only authoring: course.md already carries the outline and the
	// linked material bodies written by writeAssessmentCourseNotes.
	if text, err := readLimitedAssessmentText(dir, "course.md"); err == nil && text != "" {
		if err := appendSection("课程资料（course.md）", text); err != nil {
			return "", err
		}
	}
	if text, err := readLimitedAssessmentText(dir, "exam.md"); err == nil && text != "" {
		if err := appendSection("考试配置（exam.md）", text); err != nil {
			return "", err
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func buildAssessmentGenerateChatPrompt(value exam.Assessment, options map[string]any, materials string) string {
	var b strings.Builder
	documents := len(value.Files) > 0
	if documents {
		fmt.Fprintf(&b, "请为考试《%s》整理上传资料中的全部原题，并返回试题 JSON。\n", value.Title)
		b.WriteString(assessmentGenerateDocumentRules)
		b.WriteString("\n上传的文件（每一份都已附在下方，必须从头到尾核对）：\n")
		for _, file := range value.Files {
			fmt.Fprintf(&b, "- %s", file.Name)
			if file.Pages > 0 {
				fmt.Fprintf(&b, "（共 %d 页）", file.Pages)
			}
			if file.Warning != "" {
				fmt.Fprintf(&b, "（警告：%s）", file.Warning)
			}
			b.WriteString("\n")
		}
		b.WriteString("再次强调：本次没有“出题数量”参数。原卷有多少道题就输出多少道题，按原顺序、原题型、原选项、原分值和原答案整理；参考答案页不算考题。\n")
	} else {
		count := 10
		if n, ok := options["count"].(float64); ok && n > 0 {
			count = int(n)
		} else if n, ok := options["count"].(int); ok && n > 0 {
			count = n
		}
		if count < 1 {
			count = 1
		}
		if count > assessmentMaxItems {
			count = assessmentMaxItems
		}
		fmt.Fprintf(&b, "请为考试《%s》出 %d 道题，并返回试题 JSON。\n", value.Title, count)
		if value.CourseTitle != "" || value.CourseID != "" {
			fmt.Fprintf(&b, "关联课程：%s（courseId: %s）。\n", firstNonEmpty(value.CourseTitle, "未命名课程"), value.CourseID)
		} else {
			b.WriteString("没有关联课程。请依据考试标题与说明出基础题，不要虚构具体教材页码。\n")
		}
		focus := firstNonEmpty(fmt.Sprint(options["focus"]), "")
		if focus != "" && focus != "<nil>" {
			fmt.Fprintf(&b, "重点范围：%s\n", focus)
		}
		if kinds := strings.TrimSpace(fmt.Sprint(options["kinds"])); kinds != "" && kinds != "<nil>" {
			fmt.Fprintf(&b, "题型要求：%s。\n", kinds)
		}
	}
	if strings.TrimSpace(value.Instructions) != "" {
		fmt.Fprintf(&b, "考试说明/要求：%s\n", value.Instructions)
	}
	b.WriteString("\n## 可用资料全文\n")
	b.WriteString(materials)
	b.WriteString("\n\n## 本轮输出\n只返回 JSON：{\"items\":[...],\"feedback\":\"...\"}。题干支持 Markdown 表格、$...$ / $$...$$ LaTeX 公式、svg 与 plot。")
	return b.String()
}

// buildAssessmentGradingChatPrompt embeds the full grading packet because the
// no-tool chat path cannot call teacher.exam_grading_context itself.
func buildAssessmentGradingChatPrompt(value exam.Assessment, attempt exam.AssessmentAttempt, preGrades map[string]float64) string {
	type gradingItem struct {
		ID          string   `json:"id"`
		Number      int      `json:"number"`
		Kind        string   `json:"kind"`
		Prompt      string   `json:"prompt"`
		Options     []string `json:"options,omitempty"`
		Points      float64  `json:"points"`
		Answer      any      `json:"answer,omitempty"`
		Tolerance   float64  `json:"tolerance,omitempty"`
		Unit        string   `json:"unit,omitempty"`
		Rubric      []string `json:"rubric,omitempty"`
		Explanation string   `json:"explanation,omitempty"`
	}
	items := make([]gradingItem, 0, len(value.Items))
	for _, item := range value.Items {
		items = append(items, gradingItem{
			ID: item.ID, Number: item.Number, Kind: item.Kind, Prompt: item.Prompt, Options: item.Options,
			Points: item.Points, Answer: item.Answer, Tolerance: item.Tolerance, Unit: item.Unit,
			Rubric: item.Rubric, Explanation: item.Explanation,
		})
	}
	packet := map[string]any{
		"examId": value.ID, "title": value.Title, "totalPoints": value.TotalPoints,
		"items": items, "answers": attempt.Answers,
	}
	if len(preGrades) > 0 {
		packet["objectiveSuggestions"] = preGrades
	}
	encoded, err := json.MarshalIndent(packet, "", "  ")
	if err != nil {
		encoded = []byte("{}")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "请批改考试《%s》（examId: %s，attemptId: %s），满分 %.2f。\n", value.Title, value.ID, attempt.ID, value.TotalPoints)
	b.WriteString("以下 JSON 包含全部题目、参考答案、评分要点/rubric，以及考生已提交的答案（answers 以 itemId 为键）。objectiveSuggestions 是客观题确定性预判，供参考；请逐题复核后给出最终得分。\n\n")
	b.WriteString("```json\n")
	b.Write(encoded)
	b.WriteString("\n```\n\n")
	b.WriteString("请为 items 中的每道题各返回一条 grade（itemId 精确匹配），只输出 {\"grades\":[...],\"feedback\":\"总评\"}。")
	return b.String()
}

// assessmentKindFromLabel maps the many labels a model may use for a question
// kind (English aliases or Chinese school-exam names) onto the seven canonical
// kinds. The canonical kinds themselves pass through unchanged.
func assessmentKindFromLabel(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.NewReplacer(" ", "", "_", "", "-", "", "（", "(", "）", ")").Replace(value)
	switch value {
	case "choice", "singlechoice", "single", "radio", "选择题", "单选题", "单项选择", "单项选择题":
		return "choice"
	case "multi", "multiple", "multiplechoice", "multichoice", "checkbox", "多选题", "多项选择题", "多项选择", "不定项选择", "不定项选择题", "不定项":
		return "multi"
	case "blank", "fill", "fillblank", "fillintheblank", "fillintheblanks", "cloze", "填空题", "填空":
		return "blank"
	case "number", "numeric", "numerical", "数值题", "数值", "计算数值":
		return "number"
	case "short", "shortanswer", "简答", "简答题", "问答题", "文字题", "名词解释":
		return "short"
	case "work", "essay", "solution", "process", "calculation", "解答题", "解答", "过程题", "证明题", "应用题", "探究题", "实验题", "综合题", "综合探究题", "作图题", "作图与综合题", "作图与证明题", "操作题", "阅读理解", "阅读题", "材料题", "化简求值题", "改错题":
		return "work"
	case "order", "ordering", "sort", "sorting", "排序题", "排序":
		return "order"
	}
	// Unknown label: classify by the Chinese/English keywords it contains. The
	// order matters: "多项选择" must be checked before "选择".
	if strings.Contains(value, "多选") || strings.Contains(value, "多项") || strings.Contains(value, "multiple") || strings.Contains(value, "multi") {
		return "multi"
	}
	if strings.Contains(value, "判断") || strings.Contains(value, "truefalse") || strings.Contains(value, "trueorfalse") {
		return "choice"
	}
	if strings.Contains(value, "选择") || strings.Contains(value, "choice") || strings.Contains(value, "radio") {
		return "choice"
	}
	if strings.Contains(value, "填空") || strings.Contains(value, "blank") || strings.Contains(value, "fill") {
		return "blank"
	}
	if strings.Contains(value, "排序") || strings.Contains(value, "order") || strings.Contains(value, "sort") {
		return "order"
	}
	if strings.Contains(value, "数值") || strings.Contains(value, "numeric") {
		return "number"
	}
	if strings.Contains(value, "简答") || strings.Contains(value, "问答") || strings.Contains(value, "shortanswer") {
		return "short"
	}
	for _, keyword := range []string{"作图", "综合", "探究", "实验", "解答", "计算", "证明", "应用", "操作", "阅读", "材料", "work", "essay", "solution", "process"} {
		if strings.Contains(value, keyword) {
			return "work"
		}
	}
	return ""
}

// decodeAssessmentItemsFlexibly accepts the JSON shape a no-tool single-turn
// model actually produces. It is deliberately tolerant about naming:
//   - kind may arrive as kind, type, category, questionType or question_type,
//     as canonical English or Chinese school-exam labels ("选择题", "探究题", ...);
//   - rubric may be a string or a string array;
//   - id/number may be absent (assigned from the source order);
//   - points may be a number or a numeric string.
//
// Everything else still goes through normalizeAssessmentItem, so unsupported
// kinds or missing answers are reported rather than silently accepted.
func decodeAssessmentItemsFlexibly(raw []byte) ([]exam.AssessmentItem, error) {
	var envelope struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	items := make([]exam.AssessmentItem, 0, len(envelope.Items))
	for index, entry := range envelope.Items {
		item := exam.AssessmentItem{ID: fmt.Sprintf("q-%d", index+1), Number: index + 1}
		if rawID, ok := entry["id"]; ok {
			_ = json.Unmarshal(rawID, &item.ID)
		}
		if strings.TrimSpace(item.ID) == "" {
			item.ID = fmt.Sprintf("q-%d", index+1)
		}
		if rawPrompt, ok := entry["prompt"]; ok {
			_ = json.Unmarshal(rawPrompt, &item.Prompt)
		}
		if strings.TrimSpace(item.Prompt) == "" {
			for _, alias := range []string{"question", "stem", "content", "text", "title"} {
				if v, ok := entry[alias]; ok && json.Unmarshal(v, &item.Prompt) == nil && strings.TrimSpace(item.Prompt) != "" {
					break
				}
			}
		}
		if rawOptions, ok := entry["options"]; ok {
			_ = json.Unmarshal(rawOptions, &item.Options)
		}
		if len(item.Options) == 0 {
			for _, alias := range []string{"choices", "optionList", "optionsList"} {
				if v, ok := entry[alias]; ok && json.Unmarshal(v, &item.Options) == nil && len(item.Options) > 0 {
					break
				}
			}
		}
		item.Options = normalizeFlexibleOptions(item.Options)

		kindLabel := ""
		for _, alias := range []string{"kind", "type", "category", "questionType", "question_type", "questionKind"} {
			if v, ok := entry[alias]; ok {
				var label string
				if json.Unmarshal(v, &label) == nil && strings.TrimSpace(label) != "" {
					kindLabel = label
					break
				}
			}
		}
		if mapped := assessmentKindFromLabel(kindLabel); mapped != "" {
			item.Kind = mapped
		} else if len(item.Options) >= 2 {
			// An unrecognised label next to real options is still a choice
			// question; a multiple-answer array makes it a multi-select.
			if _, isList := omitEmptyAnswer(item.Answer).([]any); isList {
				item.Kind = "multi"
			} else {
				item.Kind = "choice"
			}
		} else if strings.TrimSpace(item.Prompt) != "" {
			// An unrecognised subjective label ("作图与综合题", "材料分析" …) is a
			// written-response question. Keeping it as work preserves every
			// question of the uploaded paper instead of failing the whole run on
			// a label the model invented.
			item.Kind = "work"
		}
		if len(item.Options) >= 2 && item.Kind == "" {
			item.Kind = "choice"
		}
		if item.Kind == "" && strings.Contains(item.Prompt, "__") {
			item.Kind = "blank"
		}

		if rawAnswer, ok := entry["answer"]; ok {
			var answer any
			if json.Unmarshal(rawAnswer, &answer) == nil {
				item.Answer = answer
			}
		}
		if answer, ok := entry["answers"]; ok && item.Answer == nil {
			var parsed any
			if json.Unmarshal(answer, &parsed) == nil {
				item.Answer = parsed
			}
		}
		if strings.TrimSpace(item.Kind) == "blank" {
			item.Answer = normalizeBlankAnswer(item.Answer)
		}
		if rawPoints, ok := entry["points"]; ok {
			item.Points = flexiblePoints(rawPoints)
		} else if rawPoints, ok := entry["score"]; ok {
			item.Points = flexiblePoints(rawPoints)
		}
		for alias, target := range map[string]*float64{"tolerance": &item.Tolerance} {
			if v, ok := entry[alias]; ok {
				*target = flexiblePoints(v)
			}
		}
		if rawUnit, ok := entry["unit"]; ok {
			_ = json.Unmarshal(rawUnit, &item.Unit)
		}
		if rawRubric, ok := entry["rubric"]; ok {
			item.Rubric = flexibleStringSlice(rawRubric)
		}
		if len(item.Rubric) == 0 {
			for _, alias := range []string{"rubrics", "scoringPoints", "keyPoints", "criteria"} {
				if v, ok := entry[alias]; ok {
					if parsed := flexibleStringSlice(v); len(parsed) > 0 {
						item.Rubric = parsed
						break
					}
				}
			}
		}
		if rawExplanation, ok := entry["explanation"]; ok {
			_ = json.Unmarshal(rawExplanation, &item.Explanation)
		}
		if strings.TrimSpace(item.Explanation) == "" {
			for _, alias := range []string{"analysis", "solution", "解析"} {
				if v, ok := entry[alias]; ok && json.Unmarshal(v, &item.Explanation) == nil && strings.TrimSpace(item.Explanation) != "" {
					break
				}
			}
		}
		if rawDifficulty, ok := entry["difficulty"]; ok {
			item.Difficulty = int(flexiblePoints(rawDifficulty))
		}
		if rawSource, ok := entry["source"]; ok {
			_ = json.Unmarshal(rawSource, &item.Source)
		}
		if rawPage, ok := entry["page"]; ok {
			item.Page = int(flexiblePoints(rawPage))
		}
		if rawSVG, ok := entry["svg"]; ok {
			_ = json.Unmarshal(rawSVG, &item.SVG)
		}
		if rawPlot, ok := entry["plot"]; ok && len(rawPlot) > 0 && string(rawPlot) != "null" {
			item.Plot = append(json.RawMessage(nil), rawPlot...)
		}
		if rawNumber, ok := entry["number"]; ok {
			if parsed := int(flexiblePoints(rawNumber)); parsed > 0 {
				item.Number = parsed
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// normalizeFlexibleOptions trims option text, drops blank entries and removes a
// leading option label ("A.", "A、", "A．", "A)") because the UI already draws
// its own letter badge; leaving it would render "A A. 实".
func normalizeFlexibleOptions(options []string) []string {
	out := make([]string, 0, len(options))
	for index, option := range options {
		text := strings.TrimSpace(option)
		if text == "" {
			continue
		}
		letter := string(rune('A' + index))
		for _, prefix := range []string{letter + ".", letter + "．", letter + "、", letter + ")", letter + "）", letter + ":", letter + "：", strings.ToLower(letter) + "."} {
			if strings.HasPrefix(text, prefix) {
				rest := strings.TrimSpace(strings.TrimPrefix(text, prefix))
				if rest != "" {
					text = rest
				}
				break
			}
		}
		out = append(out, text)
	}
	return out
}

// omitEmptyAnswer treats an empty string or empty list as "no answer" so the
// shape check does not mistake it for a multi-select answer array.
func omitEmptyAnswer(answer any) any {
	switch v := answer.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return v
	case []any:
		if len(v) == 0 {
			return nil
		}
		return v
	case []string:
		if len(v) == 0 {
			return nil
		}
		return v
	}
	return answer
}

func flexibleStringSlice(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return cleanStringSlice(list)
	}
	var mixed []any
	if json.Unmarshal(raw, &mixed) == nil {
		list = make([]string, 0, len(mixed))
		for _, entry := range mixed {
			if text := strings.TrimSpace(fmt.Sprint(entry)); text != "" && text != "<nil>" {
				list = append(list, text)
			}
		}
		return list
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		single = strings.TrimSpace(single)
		if single == "" {
			return nil
		}
		// Split a multi-point rubric written on separate lines into items.
		parts := make([]string, 0)
		for _, line := range strings.Split(single, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		return parts
	}
	return nil
}

func cleanStringSlice(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func flexiblePoints(raw json.RawMessage) float64 {
	var number float64
	if json.Unmarshal(raw, &number) == nil {
		return number
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		replacer := strings.NewReplacer("，", "", ",", "", "分", "", " ", "")
		if parsed, err := strconv.ParseFloat(replacer.Replace(strings.TrimSpace(text)), 64); err == nil {
			return parsed
		}
	}
	return 0
}

func parseAssessmentGeneratedText(text string) ([]exam.AssessmentItem, string, error) {
	return parseAssessmentGeneratedTextLimit(text, assessmentMaxItems)
}

func parseAssessmentGeneratedTextLimit(text string, limit int) ([]exam.AssessmentItem, string, error) {
	rawJSON, err := extractJSONObject(text)
	if err != nil {
		return nil, "", errors.New("智能体返回的内容中没有可解析的试题 JSON（可能输出不完整），原有题目已保留，可重试")
	}
	var envelope struct {
		Items    []json.RawMessage `json:"items"`
		Feedback string            `json:"feedback"`
	}
	if err := json.Unmarshal(rawJSON, &envelope); err != nil {
		return nil, "", fmt.Errorf("试题 JSON 解析失败：%w；原有题目已保留，可重试", err)
	}
	if len(envelope.Items) == 0 {
		return nil, envelope.Feedback, errors.New("智能体返回的试题 items 为空，原有题目已保留，可重试")
	}
	rawItems, err := decodeAssessmentItemsFlexibly(rawJSON)
	if err != nil {
		return nil, envelope.Feedback, fmt.Errorf("试题 JSON 解析失败：%w；原有题目已保留，可重试", err)
	}
	items, normErr := normalizeAssessmentItemsLimit(rawItems, limit)
	if normErr != nil {
		// The flexible decode can misread an unusual shape (for example an
		// option list that is not plain strings). Fall back to the canonical
		// struct decode so the original, more specific validation error wins.
		var strict struct {
			Items []exam.AssessmentItem `json:"items"`
		}
		if strictErr := json.Unmarshal(rawJSON, &strict); strictErr == nil && len(strict.Items) > 0 {
			if strictItems, strictNormErr := normalizeAssessmentItemsLimit(strict.Items, limit); strictNormErr == nil {
				return strictItems, envelope.Feedback, nil
			}
		}
		return nil, envelope.Feedback, normErr
	}
	return items, envelope.Feedback, nil
}
