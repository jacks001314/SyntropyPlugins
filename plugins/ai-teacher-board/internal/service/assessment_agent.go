package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ai_teacher_board/internal/exam"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const assessmentGenerateSystemPrompt = `你是 AI 教师黑板考试系统的出题智能体。只能使用工具 call_v2_plugin 访问插件声明的考试工具，不能编造没有读取过的资料内容。

工作流程：
1. 调用 call_v2_plugin({"method":"teacher.exam_workdir_list","params":{"examId":"<examId>"}}) 查看工作目录。
2. 用 teacher.exam_workdir_read 读取 manifest.md、course.md、exam.md 以及上传资料抽取的 .txt 文本（每次读取一个文件）。
3. 依据课程内容或上传资料出题，保证题目可解、答案正确、解析自洽。
4. 必须调用 call_v2_plugin({"method":"teacher.exam_submit_items","params":{"examId":"<examId>","items":[...],"feedback":"..."}}) 把试题写回考试系统。

每道题字段：
- kind：choice（单选）| multi（多选）| blank（填空）| number（数值）| short（简答）| work（过程/解答）| order（排序）。
- prompt：题干，使用 Markdown；公式用 $...$ 或 $$...$$（LaTeX）；表格用 Markdown 表格语法。
- options：choice/multi/order 必填，至少两个字符串选项。
- answer：choice 填正确选项字母（如 "B"）或选项文本；multi 填字母数组（如 ["A","C"]）；blank 填可接受答案数组；number 填数值；short/work 填参考答案文本。
- tolerance / unit：数值题可选；rubric：简答/过程题必填评分要点数组；explanation：解析；points：分值（数字 > 0）；difficulty：1-5。
- source / page：来自资料时注明文件名和页码（没有则为空）。
- svg：需要几何图形时提供安全的内联 SVG 字符串（不含脚本、事件属性、外链）；或用 plot 提供函数图数据（plotSvg 结构）。没有图形时不要填。

只返回通过 exam_submit_items 保存的题目；保存成功后可以简短说明题量、分值与覆盖内容。`

const assessmentGradingSystemPrompt = `你是 AI 教师黑板考试系统的判卷智能体。只能使用工具 call_v2_plugin 读取考试工作目录并回写成绩。

工作流程：
1. 调用 call_v2_plugin({"method":"teacher.exam_grading_context","params":{"examId":"<examId>"}}) 读取题目、参考答案、评分标准与考生答案。
2. 如需核对原文，可调用 teacher.exam_workdir_list / teacher.exam_workdir_read 读取工作目录资料。
3. 按每题 rubric/参考答案客观给分：points 必须在 0 到该题满分之间，可给部分分；选择题、多选、填空、数值题按标准答案判断（数值题考虑 tolerance）；简答与过程题依据 keyPoints 与推理完整性给分。
4. 每道题给出简洁、具体的中文反馈（指出正确点、失分原因、如何改进），并给出参考答案摘要。
5. 必须调用 call_v2_plugin({"method":"teacher.exam_submit_grades","params":{"examId":"<examId>","attemptId":"<attemptId>","grades":[{"itemId":"q-1","points":4,"feedback":"...","reference":"...","keyPoints":["..."],"needsReview":false}],"feedback":"总评"}}) 回写成绩。

约束：不要修改题目；不要遗漏任何题目；无法确定时可以给出保守部分分并把 needsReview 设为 true，但必须保留 reason/feedback。不要虚构考生未提交的答案。`

func assessmentGeneratePrompt(value exam.Assessment, workDir string, options map[string]any) string {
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
	focus := firstNonEmpty(fmt.Sprint(options["focus"]), "")
	difficulty := firstNonEmpty(fmt.Sprint(options["difficulty"]), "")
	kinds := ""
	if list, ok := options["kinds"].([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			parts = append(parts, fmt.Sprint(item))
		}
		kinds = strings.Join(parts, ", ")
	} else if text, ok := options["kinds"].(string); ok {
		kinds = text
	}
	var b strings.Builder
	fmt.Fprintf(&b, "请为考试《%s》（examId: %s）出 %d 道题，并通过 teacher.exam_submit_items 回写。\n", value.Title, value.ID, count)
	fmt.Fprintf(&b, "工作目录逻辑路径：%s（在插件宿主上，仅能通过 teacher.exam_workdir_list / teacher.exam_workdir_read 访问）。\n", workDir)
	if value.CourseTitle != "" || value.CourseID != "" {
		fmt.Fprintf(&b, "关联课程：%s（courseId: %s）。请先读取 course.md 与课程大纲。\n", firstNonEmpty(value.CourseTitle, "未命名课程"), value.CourseID)
	}
	if len(value.Files) > 0 {
		b.WriteString("已上传资料（原件和抽取文本都在工作目录）：\n")
		for _, file := range value.Files {
			fmt.Fprintf(&b, "- %s -> %s", file.Name, file.Stored)
			if file.Extracted != "" {
				fmt.Fprintf(&b, "（文本：%s）", file.Extracted)
			}
			if file.Warning != "" {
				fmt.Fprintf(&b, "（警告：%s）", file.Warning)
			}
			b.WriteString("\n")
		}
	} else if value.CourseID == "" {
		b.WriteString("当前没有关联课程，也没有上传资料。请依据 exam.md 中的标题/说明出基础题，不要虚构具体教材页码。\n")
	}
	if strings.TrimSpace(value.Instructions) != "" {
		fmt.Fprintf(&b, "考试说明/要求：%s\n", value.Instructions)
	}
	if focus != "" && focus != "<nil>" {
		fmt.Fprintf(&b, "重点范围：%s\n", focus)
	}
	if difficulty != "" && difficulty != "<nil>" {
		fmt.Fprintf(&b, "难度：%s（1-5）。\n", difficulty)
	}
	if kinds != "" {
		fmt.Fprintf(&b, "题型要求：%s。\n", kinds)
	}
	b.WriteString("题干要支持 Markdown 表格、$...$ / $$...$$ LaTeX 公式；几何/函数图形请使用 svg 或 plot 字段。所有答案、解析、评分要点随题保存。")
	return b.String()
}

// assessmentGenerate runs the full agent.run loop to author questions from the
// exam work directory (course outline and uploaded documents).
func (s *Service) assessmentGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID     string         `json:"examId"`
		Count      int            `json:"count,omitempty"`
		Focus      string         `json:"focus,omitempty"`
		Difficulty string         `json:"difficulty,omitempty"`
		Kinds      []string       `json:"kinds,omitempty"`
		Options    map[string]any `json:"options,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.GetAssessment(ctx, id); err != nil {
		return nil, err
	}
	if attempt, attemptErr := s.store.GetAssessmentAttempt(ctx, id); attemptErr == nil && (attempt.SubmittedAt != nil || attempt.Status == "in_progress" || attempt.Status == "grading") {
		return nil, errors.New("a started or submitted exam cannot be regenerated; reset the attempt or create a new exam")
	}
	if active := s.activeJobForCourse(id, "exam_generate"); active.ID != "" {
		return map[string]any{"ok": true, "job": active}, nil
	}
	if _, err := s.ensureAssessmentWorkDir(id); err != nil {
		return nil, err
	}
	options := map[string]any{}
	if request.Count > 0 {
		options["count"] = request.Count
	}
	if strings.TrimSpace(request.Focus) != "" {
		options["focus"] = strings.TrimSpace(request.Focus)
	}
	if strings.TrimSpace(request.Difficulty) != "" {
		options["difficulty"] = strings.TrimSpace(request.Difficulty)
	}
	if len(request.Kinds) > 0 {
		options["kinds"] = request.Kinds
	}
	for key, value := range request.Options {
		options[key] = value
	}
	requestPayload := map[string]any{"examId": id, "options": options}
	return s.withGenericJob(ctx, "exam_generate", id, requestPayload, 1, "智能体出题中", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.runAssessmentGenerator(jobCtx, tracker, id, options)
	})
}

func (s *Service) runAssessmentGenerator(ctx context.Context, tracker *jobTracker, examID string, options map[string]any) (any, error) {
	value, err := s.store.GetAssessment(ctx, examID)
	if err != nil {
		return nil, err
	}
	dir, err := s.ensureAssessmentWorkDir(examID)
	if err != nil {
		return nil, err
	}
	if err := s.writeAssessmentCourseNotes(ctx, value, dir); err != nil {
		return nil, err
	}
	if err := s.writeAssessmentWorkManifest(value); err != nil {
		return nil, err
	}
	tracker.setPhase("authoring", 0, 1, "智能体正在阅读资料并出题")
	prompt := assessmentGeneratePrompt(value, s.store.AssessmentWorkDir(examID), options)
	rawResult, runErr := pluginruntime.AgentRun(ctx, map[string]any{
		"system": assessmentGenerateSystemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}, func(event pluginruntime.HostEvent) {
		if event.Event != "delta" {
			return
		}
		var delta struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(event.Data, &delta) != nil || delta.Text == "" {
			return
		}
		tracker.delta(delta.Text)
	})
	latest, loadErr := s.store.GetAssessment(ctx, examID)
	if loadErr == nil && len(latest.Items) > 0 && latest.Status == "ready" && (latest.UpdatedAt.After(value.UpdatedAt) || latest.TotalPoints != value.TotalPoints || len(latest.Items) != len(value.Items)) {
		return map[string]any{"ok": true, "exam": sanitizeAssessmentForStudent(latest)}, nil
	}
	if runErr != nil {
		return nil, runErr
	}
	text, model := decodeAgentRunText(rawResult)
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("智能体没有返回试题，也没有通过 exam_submit_items 写入，请重试")
	}
	var payload struct {
		Items    []exam.AssessmentItem `json:"items"`
		Feedback string                `json:"feedback"`
	}
	if rawJSON, parseErr := extractJSONObject(text); parseErr == nil {
		_ = json.Unmarshal(rawJSON, &payload)
	}
	if len(payload.Items) == 0 {
		return nil, errors.New("智能体没有调用 teacher.exam_submit_items 写入试题，也没有返回可解析的 items JSON；原有题目已保留，可重试")
	}
	items, itemErr := normalizeAssessmentItems(payload.Items)
	if itemErr != nil {
		return nil, itemErr
	}
	latest, err = s.store.GetAssessment(ctx, examID)
	if err != nil {
		return nil, err
	}
	latest.Items = items
	latest.TotalPoints = assessmentTotalPoints(items)
	latest.Status = "ready"
	latest.Source = firstNonEmpty(latest.Source, "agent")
	if _, err := s.store.UpdateAssessment(ctx, latest, s.now()); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "exam": sanitizeAssessmentForStudent(latest), "model": model}, nil
}

func (s *Service) writeAssessmentCourseNotes(ctx context.Context, value exam.Assessment, dir string) error {
	var b strings.Builder
	title := value.CourseTitle
	if value.CourseID != "" {
		if rawCourse, err := s.store.GetCourse(ctx, value.CourseID); err == nil {
			title = firstNonEmpty(rawCourse.Title, title)
			fmt.Fprintf(&b, "# 课程：%s\n\n", rawCourse.Title)
			if rawCourse.Goal != "" {
				fmt.Fprintf(&b, "- 学习目标：%s\n", rawCourse.Goal)
			}
			if rawCourse.Summary != "" {
				fmt.Fprintf(&b, "- 课程简介：%s\n", rawCourse.Summary)
			}
			if rawCourse.Level != "" {
				fmt.Fprintf(&b, "- 水平：%s\n", rawCourse.Level)
			}
			b.WriteString("\n## 课程大纲\n\n")
			for ui, unit := range rawCourse.Units {
				fmt.Fprintf(&b, "### 单元 %d：%s\n", ui+1, unit.Title)
				if unit.Summary != "" {
					fmt.Fprintf(&b, "%s\n", unit.Summary)
				}
				for _, objective := range unit.Objectives {
					fmt.Fprintf(&b, "- 目标：%s\n", objective)
				}
				for _, lecture := range unit.Lectures {
					fmt.Fprintf(&b, "\n#### 讲次：%s\n", lecture.Title)
					if lecture.Summary != "" {
						fmt.Fprintf(&b, "%s\n", lecture.Summary)
					}
					for _, entry := range lecture.Lessons {
						fmt.Fprintf(&b, "- 大纲条目：%s", entry.Title)
						if entry.Summary != "" {
							fmt.Fprintf(&b, " —— %s", entry.Summary)
						}
						b.WriteString("\n")
						for _, objective := range entry.Objectives {
							fmt.Fprintf(&b, "  - 目标：%s\n", objective)
						}
						if len(entry.Concepts) > 0 {
							conceptLabels := make([]string, 0, len(entry.Concepts))
							for _, concept := range entry.Concepts {
								conceptLabels = append(conceptLabels, firstNonEmpty(concept.Label, concept.ID))
							}
							fmt.Fprintf(&b, "  - 概念：%s\n", strings.Join(conceptLabels, "、"))
						}
					}
				}
			}
			if len(rawCourse.Projects) > 0 {
				b.WriteString("\n## 课程项目\n\n")
				for _, project := range rawCourse.Projects {
					fmt.Fprintf(&b, "- %s：%s\n", project.Title, project.Brief)
				}
			}
			if len(rawCourse.Materials) > 0 {
				b.WriteString("\n## 课程关联资料正文（供出题引用）\n\n")
				budget := 180000
				for _, material := range rawCourse.Materials {
					fmt.Fprintf(&b, "### %s\n", firstNonEmpty(material.Title, material.ID))
					if material.Summary != "" {
						fmt.Fprintf(&b, "- 摘要：%s\n", material.Summary)
					}
					if material.ID == "" {
						b.WriteString("（未找到资料正文）\n\n")
						continue
					}
					if record, getErr := s.store.GetMaterial(ctx, material.ID); getErr == nil && strings.TrimSpace(record.Content) != "" {
						content := record.Content
						if len([]rune(content)) > budget {
							content = string([]rune(content)[:budget]) + "…（已截断）"
						}
						b.WriteString("\n")
						b.WriteString(content)
						b.WriteString("\n\n")
						budget -= len([]rune(content))
						if budget <= 0 {
							b.WriteString("（其余资料正文已截断，可上传原始资料进一步核对。）\n")
							break
						}
					} else {
						b.WriteString("（资料正文不可用，可参考摘要或上传原始资料）\n\n")
					}
				}
			}
		}
	}
	if title == "" {
		title = "未关联课程"
	}
	content := b.String()
	if strings.TrimSpace(content) == "" {
		content = fmt.Sprintf("# 课程资料\n\n当前考试尚未关联课程，也没有课程大纲。请依据考试说明与上传资料出题。\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "course.md"), []byte(content), 0o600); err != nil {
		return err
	}
	examDoc := fmt.Sprintf("# 考试配置\n\n- 标题：%s\n- 时长：%d 分钟\n- 及格分：%.2f\n- 来源：%s\n\n## 考试说明\n\n%s\n",
		value.Title, value.DurationMin, value.PassScore, value.Source, firstNonEmpty(value.Instructions, "（无）"))
	return os.WriteFile(filepath.Join(dir, "exam.md"), []byte(examDoc), 0o600)
}

// ---------------------------------------------------------------------------
// Agent callback tools (manifest agent.tools). They are not exposed to app UI.
// ---------------------------------------------------------------------------

func (s *Service) handleAssessmentAgentTool(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "teacher.exam_workdir_list":
		var request struct {
			ExamID string `json:"examId"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, err
		}
		id, err := s.resolveAssessmentID(ctx, request.ExamID)
		if err != nil {
			return nil, err
		}
		return s.assessmentWorkList(ctx, id)
	case "teacher.exam_workdir_read":
		var request struct {
			ExamID string `json:"examId"`
			Path   string `json:"path"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, err
		}
		id, err := s.resolveAssessmentID(ctx, request.ExamID)
		if err != nil {
			return nil, err
		}
		return s.assessmentWorkRead(ctx, id, request.Path)
	case "teacher.exam_submit_items":
		return s.assessmentSubmitItemsTool(ctx, raw)
	case "teacher.exam_grading_context":
		return s.assessmentGradingContextTool(ctx, raw)
	case "teacher.exam_submit_grades":
		return s.assessmentSubmitGradesTool(ctx, raw)
	}
	return nil, fmt.Errorf("method not found: %s", method)
}

func (s *Service) assessmentSubmitItemsTool(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID   string                `json:"examId"`
		Items    []exam.AssessmentItem `json:"items"`
		Feedback string                `json:"feedback,omitempty"`
		Source   string                `json:"source,omitempty"`
		Summary  map[string]any        `json:"summary,omitempty"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	if attempt, attemptErr := s.store.GetAssessmentAttempt(ctx, id); attemptErr == nil && (attempt.SubmittedAt != nil || attempt.Status == "in_progress" || attempt.Status == "grading") {
		return nil, errors.New("a started or submitted exam cannot be overwritten")
	}
	items, err := normalizeAssessmentItems(request.Items)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("items must contain at least one question")
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	value.Items = items
	value.TotalPoints = assessmentTotalPoints(items)
	value.Status = "ready"
	if strings.TrimSpace(request.Source) != "" {
		value.Source = strings.TrimSpace(request.Source)
	} else if value.Source == "" || value.Source == "manual" {
		value.Source = "agent"
	}
	if strings.TrimSpace(request.Feedback) != "" {
		value.Instructions = strings.TrimSpace(value.Instructions)
	}
	updated, err := s.store.UpdateAssessment(ctx, value, s.now())
	if err != nil {
		return nil, err
	}
	_ = s.writeAssessmentWorkManifest(updated)
	_ = writeAssessmentItemsBackup(updated, s.store.AssessmentWorkDir(id))
	return map[string]any{
		"ok": true, "examId": id, "count": len(updated.Items), "totalPoints": updated.TotalPoints,
		"status": updated.Status,
	}, nil
}

func writeAssessmentItemsBackup(value exam.Assessment, dir string) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "assessment.json"), encoded, 0o600)
}

func (s *Service) assessmentGradingContextTool(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID    string `json:"examId"`
		AttemptID string `json:"attemptId,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, err
		}
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	if request.AttemptID != "" && attempt.ID != request.AttemptID {
		return nil, errors.New("attemptId does not match the latest attempt")
	}
	return map[string]any{"ok": true, "exam": value, "attempt": attempt}, nil
}

func (s *Service) assessmentSubmitGradesTool(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID    string                 `json:"examId"`
		AttemptID string                 `json:"attemptId,omitempty"`
		Grades    []exam.AssessmentGrade `json:"grades"`
		Feedback  string                 `json:"feedback,omitempty"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	if len(request.Grades) == 0 {
		return nil, errors.New("grades must contain at least one item")
	}
	saved, err := s.saveAssessmentGrades(ctx, id, request.AttemptID, request.Grades, request.Feedback, "agent")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok": true, "examId": id, "attemptId": saved.ID, "status": saved.Status,
		"score": saved.Score, "maxScore": saved.MaxScore, "feedback": saved.Feedback,
	}, nil
}

func buildAssessmentGradingPrompt(value exam.Assessment, attempt exam.AssessmentAttempt, preGrades map[string]float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "请批改考试《%s》（examId: %s，attemptId: %s），最终通过 teacher.exam_submit_grades 回写每道题的得分与反馈。\n", value.Title, value.ID, attempt.ID)
	fmt.Fprintf(&b, "满分：%.2f。\n", value.TotalPoints)
	b.WriteString("已提交的答案在 answers.json，题目与参考答案/评分要点在 questions.json，也可直接调用 teacher.exam_grading_context 获取完整上下文。\n")
	if len(preGrades) > 0 {
		keys := make([]string, 0, len(preGrades))
		for id := range preGrades {
			keys = append(keys, id)
		}
		sort.Strings(keys)
		b.WriteString("客观题确定性预判（请逐题复核，保留或修正为合理分数）：")
		for _, id := range keys {
			fmt.Fprintf(&b, " %s=%.2f；", id, preGrades[id])
		}
		b.WriteString("\n")
	}
	b.WriteString("要求：每题 points 在 0 到该题满分之间，可给部分分；客观题按标准答案精确判分，简答与过程题按 rubric/参考答案与推理完整性给分；必须逐题给出具体中文反馈和参考答案摘要；不要遗漏题目。")
	return b.String()
}

// resumeAssessmentJob re-runs an interrupted exam_generate or exam_grade job
// with the request payload persisted on the job row.
func (s *Service) resumeAssessmentJob(ctx context.Context, params json.RawMessage, grading bool, attemptID string) (any, error) {
	var request struct {
		ExamID  string         `json:"examId"`
		Options map[string]any `json:"options,omitempty"`
	}
	if err := json.Unmarshal(params, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	tracker := trackerFromContext(ctx)
	if grading {
		return s.runAssessmentGrader(ctx, tracker, id)
	}
	return s.runAssessmentGenerator(ctx, tracker, id, request.Options)
}
