package service

import (
	"bytes"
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
2. 先读 manifest.md；再读 course.md、exam.md，以及每份上传资料的正文：PDF 读 manifest 中列出的 *.layout.md（这是考试页面用 pdf.js 按版面还原的转写，保留上下标、公式符号和原卷图形位置），TXT/Markdown/TeX 读 <文件名>.txt，DOCX 读 <文件名>.txt。每次读取一个文件。
3. 若本次任务有上传资料：完整读取全部资料的正文（包括 layout 的所有页与答案页），按资料中的原题逐题整理；不得按固定出题数量删减、增补或改写题目。
4. 若没有上传资料：依据课程内容或考试说明出题，保证题目可解、答案正确、解析自洽。
5. 必须调用 call_v2_plugin({"method":"teacher.exam_submit_items","params":{"examId":"<examId>","items":[...],"feedback":"..."}}) 把试题写回考试系统。

版面转写的读法（非常重要）：
- layout 里的公式是纯文本记号：x^{2} 是上标，S_{1} 是下标，x^{3}y 表示 x 的三次方乘以 y，a_{n}x^{n} 是下标 n 与上标 n，\frac{1}{2} 是竖排分数，Δ、△ 是三角形符号。整理成试题时必须写成规范 LaTeX：x^{2}→$x^2$，S_{1}→$S_1$，\frac{1}{2}→$\frac{1}{2}$；上下标一律放进 $...$ 里，不能丢掉指数、下标或系数，也不能写成 x2、S1。
- 选项里同样有公式：例如「x^{2} + 2xy − y^{2} = ( x − y)^{2}」要整理为选项正文 "$x^2+2xy-y^2=(x-y)^2$"（保留原式，不做计算）。四个选项必须逐一从 layout 抄全，不能留空、不能用占位文字。
- 「[原卷图 assets/fig-pN-M.jpg]」标记原卷中该位置有一幅图，图片已从原卷页面裁好放在工作目录 assets/ 下。凡是题目正文写了「如图」或依赖图形的题，必须把对应标记的文件放进该题的 media：media:[{"path":"assets/fig-pN-M.jpg","alt":"第 N 题原卷图形"}]。一个题需要多幅图时按阅读顺序全部列入。图片是原卷真题图，直接引用，不要用 svg 重画替换；只有纯函数图象且原卷没有提供图时才用 plot。
- 「□」表示原卷此处有字体无法识别的字形；结合上下文、同页其它位置或答案页/解析里的同一公式还原它，不要输出 □，更不要把整道题或某个选项退化成「无法还原」。
- 原文的表格（取值表、频数表、材料表等）转成 Markdown 表格；长除法竖式、杨辉三角、几何作图等排版图形若没有单独裁成原卷图，用 fenced code block 按 layout 的行列关系还原，或写成文字/公式说明，不得省略。
- layout 中夹杂的「参考答案」从标题页开始是答案与解析，按题号用来填写 answer、explanation、rubric，不得当作考题；题目正文只取题卷部分。答案页里的分数、上下标同样是还原好的，可据此核对题卷 layout 的缺字。

每道题字段：
- kind：choice（单选）| multi（多选）| blank（填空）| number（数值）| short（简答）| work（过程/解答）| order（排序）。
- prompt：题干，使用 Markdown；公式用 $...$ 或 $$...$$（LaTeX）；表格用 Markdown 表格语法；有图时在 media 引用原卷图。
- options：choice/multi/order 必填，至少两个字符串选项；只写选项正文（不带 "A." 前缀）；选项里的公式同样用 $...$。
- media：可选数组 [{"path":"assets/fig-pN-M.jpg","alt":"…","caption":"…"}]，path 只能是 layout 中出现过的原卷图文件（也接受 {"url":"assets/fig-pN-M.jpg"}，path 与 url 至少写一个）。
- answer：choice 填正确选项字母（如 "B"）或选项文本；multi 填字母数组（如 ["A","C"]）；blank 填可接受答案数组；number 填数值；short/work 填参考答案文本。
- tolerance / unit：数值题可选；rubric：简答/过程题必填评分要点数组（字符串数组）；explanation：解析；points：分值（数字 > 0）；difficulty：1-5。
- 简答/过程题（short/work）以及有多空的填空题：answer 写完整参考答案（含推理与结论），rubric 写 2–5 条评分要点（如「取点 F 使 BF=AB 并连线」「证得 △ABD≌△FBD」「得出 BC=AB+CE」），以便判卷时给步骤分与部分分；每道题的 explanation 都写清关键推理，不要只写「证明见解析」「作图见解析」「略」。
- source / page：来自资料时注明文件名和页码（没有则为空）。
- svg：只有在原卷没有图、且需要自绘辅助示意时才提供安全的内联 SVG 字符串（不含脚本、事件属性、外链）；原卷图已裁好时不要填。

保存前逐题自检：禁止占位文字（如「原卷公式为图片，无法还原」）、禁止空选项、禁止丢掉上下标；每个选项与题干都必须和 layout 原卷一致。\n只返回通过 exam_submit_items 保存的题目；保存成功后可以简短说明题量、分值与覆盖内容。`

const assessmentGenerateDocumentRules = `【上传资料模式：全部原题整理】本次考试已上传资料，题量以资料为准，不存在“出题数量”参数。
- 如果上传资料是试卷、练习卷或题库（含人教版/北师大版等校内试卷、教师版）：逐题整理资料中的全部原题，题量必须等于资料中的原题总数；不新增题、不删题、不合并、不拆分、不省略任何大题或小题，不因题量多、篇幅长而截断。
- 保持原卷的题目顺序、题型（选择/填空/解答/探究等）、选项内容和原题分值；资料中给出的每题分值、大题说明中的每题分值必须写入 points；未给分值时才按合理默认值。
- 若资料同时含有参考答案、解析或评分标准（如“教师版”“答案”），按题号把对应答案写入 answer、解析写入 explanation、评分要点写入 rubric；答案页不算作考题。
- 若上传的只是讲义或教材而不是现成试卷：按讲义覆盖的知识点整理可考的题目，题量由内容决定，同样不设固定数量、不截断。
- PDF 的正文在 *.layout.md 里（pdf.js 版面还原，不是旧式纯文本抽取）：其中的上下标记号 x^{2}、S_{1}、竖排分数 \frac{1}{2} 要转成规范 LaTeX；每个 [原卷图 assets/fig-pN-M.jpg] 都是原卷图形的裁剪图，题目用到它时写进该题 media 的 path，不要重画成 SVG，也不要声称「图片无法还原」。
- 禁止占位与残缺：任何一道题的 prompt 和每个 option 都必须是原卷完整的文字/公式/表格，不能出现「原卷公式为图片，无法还原」「原卷选项均为图片，文字无法抽取」「此处省略公式」「（略）」这类占位；写不出时回到 layout 对应页和答案页核对原式，或用 LaTeX 忠实转写原式，不得用猜测的题目代替原题。
- 无法从 layout 确认的个别字形（□）必须结合上下文或答案页还原；确实无法确认时在 feedback 中如实说明，不要静默丢弃题目或整个选项。`

const assessmentGradingSystemPrompt = `你是 AI 教师黑板考试系统的判卷智能体。只能使用工具 call_v2_plugin 读取考试工作目录并回写成绩。

工作流程：
1. 调用 call_v2_plugin({"method":"teacher.exam_grading_context","params":{"examId":"<examId>"}}) 读取题目、参考答案、评分标准与考生答案。
2. 如需核对原文，可调用 teacher.exam_workdir_list / teacher.exam_workdir_read 读取工作目录资料。
3. 按每题 rubric/参考答案客观给分：points 必须在 0 到该题满分之间，可给部分分；选择题、多选、填空、数值题按标准答案判断（数值题考虑 tolerance）；简答与过程题依据 keyPoints 与推理完整性给分。
4. 每道题给出简洁、具体的中文反馈（指出正确点、失分原因、如何改进），并给出参考答案摘要。
5. 必须调用 call_v2_plugin({"method":"teacher.exam_submit_grades","params":{"examId":"<examId>","attemptId":"<attemptId>","grades":[{"itemId":"q-1","points":4,"feedback":"...","reference":"...","keyPoints":["..."],"needsReview":false}],"feedback":"总评"}}) 回写成绩。

约束：不要修改题目；不要遗漏任何题目；无法确定时可以给出保守部分分并把 needsReview 设为 true，但必须保留 reason/feedback。不要虚构考生未提交的答案。`

// assessmentGeneratePrompt is the tool-enabled agent.run prompt. When the
// exam has uploaded materials, the question count is always derived from the
// source documents, never from a user-supplied number or the 10-question
// default used for course-only authoring.
func assessmentGeneratePrompt(value exam.Assessment, workDir string, options map[string]any) string {
	documents := len(value.Files) > 0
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
	if documents {
		fmt.Fprintf(&b, "请为考试《%s》（examId: %s）整理上传资料中的全部原题，并通过 teacher.exam_submit_items 回写。\n", value.Title, value.ID)
		fmt.Fprintf(&b, "工作目录逻辑路径：%s（在插件宿主上，仅能通过 teacher.exam_workdir_list / teacher.exam_workdir_read 访问）。\n", workDir)
		b.WriteString(assessmentGenerateDocumentRules)
		b.WriteString("\n已上传资料（每一份都要完整读取，逐页核对，直到读到最后一页）：\n")
		for _, file := range value.Files {
			fmt.Fprintf(&b, "- %s -> %s", file.Name, file.Stored)
			if file.Layout != "" {
				fmt.Fprintf(&b, "（正文：版面还原 %s；原卷图形在 assets/）", file.Layout)
				if file.Extracted != "" {
					fmt.Fprintf(&b, "（旧文本抽取 %s 残缺，不得用来做题）", file.Extracted)
				}
			} else if file.Extracted != "" {
				fmt.Fprintf(&b, "（文本：%s）", file.Extracted)
			} else if file.Kind == "pdf" {
				b.WriteString("（尚未版面还原：请提示用户在考试页面重新打开或上传该 PDF 完成还原）")
			}
			if file.Pages > 0 {
				fmt.Fprintf(&b, "（共 %d 页）", file.Pages)
			}
			if file.Warning != "" {
				fmt.Fprintf(&b, "（警告：%s）", file.Warning)
			}
			b.WriteString("\n")
		}
		b.WriteString("题量说明：没有“出题数量”参数，禁止按任何固定数量出题；最终 items 的数量与顺序必须对应资料中的全部原题。调用 teacher.exam_submit_items 时不要包含资料里的参考答案页作为题目。\n")
		b.WriteString("读取要求：PDF 一律先读 *.layout.md（全部页，含末尾答案页），不要把 .pdf 原件或旧的抽取文本当作题目正文；layout 的上下标记号转成 LaTeX，[原卷图 assets/…] 写进对应题的 media.path，每个选项与题干都要完整，禁止输出「无法还原」类占位。\n")
		b.WriteString("评分准备：原卷的依据必须逐字照原卷——题号后的第几题、每个选项、每道题的答案以原卷和答案页为准；不要凭印象改写、合并或补写原卷没有的条件（例如原文没有绝对值就不要自行添加）。如果 layout 里的某个条件与答案页或常识冲突，先回读对应页的原始转写，仍不能确认就把疑点写进 feedback，保持与已能确认的原文一致。\n")
		b.WriteString("解析质量：每道题的 explanation 要写关键推理；解答题/证明题的 answer 写完整可核对的参考解答，rubric 必须给出多条可给分的步骤要点；不能只写「证明见解析」「作图见解析」「查答案」。\n")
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
		fmt.Fprintf(&b, "请为考试《%s》（examId: %s）出 %d 道题，并通过 teacher.exam_submit_items 回写。\n", value.Title, value.ID, count)
		fmt.Fprintf(&b, "工作目录逻辑路径：%s（在插件宿主上，仅能通过 teacher.exam_workdir_list / teacher.exam_workdir_read 访问）。\n", workDir)
		if value.CourseTitle != "" || value.CourseID != "" {
			fmt.Fprintf(&b, "关联课程：%s（courseId: %s）。请先读取 course.md 与课程大纲。\n", firstNonEmpty(value.CourseTitle, "未命名课程"), value.CourseID)
		}
		if value.CourseID == "" {
			b.WriteString("当前没有关联课程。请依据 exam.md 中的标题/说明出基础题，不要虚构具体教材页码。\n")
		}
		focus := firstNonEmpty(fmt.Sprint(options["focus"]), "")
		if focus != "" && focus != "<nil>" {
			fmt.Fprintf(&b, "重点范围：%s\n", focus)
		}
	}
	if strings.TrimSpace(value.Instructions) != "" {
		fmt.Fprintf(&b, "考试说明/要求：%s\n", value.Instructions)
	}
	if difficulty != "" && difficulty != "<nil>" {
		fmt.Fprintf(&b, "难度：%s（1-5）。\n", difficulty)
	}
	if kinds != "" {
		fmt.Fprintf(&b, "题型要求：%s。\n", kinds)
	}
	b.WriteString("题干要支持 Markdown 表格、$...$ / $$...$$ LaTeX 公式；有原卷图时写进 media.path（assets/ 下的文件名），没有原卷图的函数图象才用 plot 或 svg。所有答案、解析、评分要点随题保存。")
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
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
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
	// Uploaded materials define the paper: when files exist, any caller-supplied
	// count/focus/kinds/difficulty are ignored so an old client or direct API
	// call cannot truncate or reshape the source exam.
	documents := len(value.Files) > 0
	options := map[string]any{}
	if !documents {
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
	}
	requestPayload := map[string]any{"examId": id, "options": options}
	if documents {
		requestPayload["mode"] = "documents"
	}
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
		repaired, quality := s.repairAndSaveAssessment(ctx, tracker, latest)
		return map[string]any{"ok": true, "exam": sanitizeAssessmentForStudent(repaired), "quality": quality}, nil
	}
	model := ""
	var text string
	if runErr != nil {
		// Desktop plugin apps have no bound Agent grant, so agent.run is
		// refused by the host before any model call. Fall back to one no-tool
		// agent.chat turn with every uploaded document embedded below.
		if !isAgentRunUnavailable(runErr) {
			return nil, runErr
		}
		tracker.setPhase("authoring", 0, 1, "未绑定 Agent，改用内置单轮模型")
		materials, bundleErr := s.assessmentMaterialBundle(value, dir)
		if bundleErr != nil {
			return nil, bundleErr
		}
		chatPrompt := buildAssessmentGenerateChatPrompt(value, options, materials)
		text, model, runErr = s.runAssessmentAgentChat(ctx, tracker, assessmentGenerateChatSystemPrompt, chatPrompt)
		if runErr != nil {
			return nil, fmt.Errorf("内置单轮模型调用失败：%w", runErr)
		}
	} else {
		text, model = decodeAgentRunText(rawResult)
	}
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("智能体没有返回试题，也没有通过 exam_submit_items 写入，请重试")
	}
	limit := assessmentMaxItems
	if len(value.Files) > 0 {
		limit = 0
	}
	items, _, parseErr := parseAssessmentGeneratedTextLimit(text, limit)
	if parseErr != nil {
		return nil, parseErr
	}
	latest, err = s.store.GetAssessment(ctx, examID)
	if err != nil {
		return nil, err
	}
	// The model answered with JSON instead of calling exam_submit_items:
	// apply the same original-figure binding the callback tool does.
	if err := bindAssessmentItemAssets(latest, dir, items); err != nil {
		return nil, err
	}
	latest.Items = items
	latest.TotalPoints = assessmentTotalPoints(items)
	latest.Status = "ready"
	latest.Source = firstNonEmpty(latest.Source, "agent")
	if _, err := s.store.UpdateAssessment(ctx, latest, s.now()); err != nil {
		return nil, err
	}
	repaired, quality := s.repairAndSaveAssessment(ctx, tracker, latest)
	return map[string]any{"ok": true, "exam": sanitizeAssessmentForStudent(repaired), "model": model, "quality": quality}, nil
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
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	// An uploaded paper sets its own question count: do not reject or truncate a
	// long source paper at the manual-entry cap. Course-only and manual papers
	// keep the 120-question safety limit.
	limit := assessmentMaxItems
	if len(value.Files) > 0 {
		limit = 0
	}
	items, err := normalizeAssessmentItemsLimit(request.Items, limit)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("items must contain at least one question")
	}
	if err := bindAssessmentItemAssets(value, s.store.AssessmentWorkDir(id), items); err != nil {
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
		ExamID    string          `json:"examId"`
		AttemptID string          `json:"attemptId,omitempty"`
		Grades    json.RawMessage `json:"grades"`
		Feedback  string          `json:"feedback,omitempty"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	// Tool arguments come from the same model that writes score/comment keys
	// in plain JSON: normalise them here too instead of dropping every point.
	grades, _, decodeErr := decodeGradesFlexibly(json.RawMessage(`{"grades":`+string(bytes.TrimSpace(request.Grades))+`}`), value)
	if decodeErr != nil || len(grades) == 0 {
		if decodeErr == nil {
			decodeErr = errors.New("grades must contain at least one item")
		}
		return nil, decodeErr
	}
	saved, err := s.saveAssessmentGrades(ctx, id, request.AttemptID, grades, request.Feedback, "agent")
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
	b.WriteString("要求：每题 points 在 0 到该题满分之间，可给部分分；客观题按标准答案精确判分，简答与过程题按 rubric/参考答案与推理完整性给分；必须逐题给出具体中文反馈和参考答案摘要；不要遗漏题目。\n")
	b.WriteString("输出字段：grades 数组每项必须是 {\"itemId\":\"q-1\",\"points\":3,\"feedback\":\"具体中文反馈\",\"reference\":\"参考答案摘要\",\"keyPoints\":[\"得分点\"],\"needsReview\":false}；总分必须等于逐题 points 之和，不要写成 score/comment 等其它键名。")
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
