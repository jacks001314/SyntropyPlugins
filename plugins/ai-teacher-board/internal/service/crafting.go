package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const tutorPersona = "你是一位温暖、严谨的私人教师，面对一位学习者。先判断对方已经会什么，再设计贴合其目标、基础、时间与偏好的课程；不从零重复，不编造知识。"

const jsonOnly = "只返回合法 JSON，不要 Markdown 代码围栏、注释或前后说明。"

func minimalCourseForLesson(value lesson.Lesson) course.Course {
	return course.Course{ID: value.CourseID, Title: value.CourseTitle, Goal: value.Summary, Status: "ready"}
}

type blueprintConcept struct {
	Label string `json:"label"`
	Name  string `json:"name"`
	Title string `json:"title"`
}

func (c *blueprintConcept) UnmarshalJSON(data []byte) error {
	var textValue string
	if json.Unmarshal(data, &textValue) == nil {
		c.Label = textValue
		return nil
	}
	type plain blueprintConcept
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*c = blueprintConcept(value)
	return nil
}

func (c blueprintConcept) String() string {
	return firstNonEmpty(c.Label, c.Name, c.Title)
}

type blueprintMilestone struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

func (m *blueprintMilestone) UnmarshalJSON(data []byte) error {
	var textValue string
	if json.Unmarshal(data, &textValue) == nil {
		m.Title = textValue
		return nil
	}
	type plain blueprintMilestone
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*m = blueprintMilestone(value)
	return nil
}

type craftStartRequest struct {
	Goal           string            `json:"goal"`
	Mode           string            `json:"mode,omitempty"`
	WebResearch    bool              `json:"webResearch,omitempty"`
	SkipQuestions  bool              `json:"skipQuestions,omitempty"`
	Attachments    []course.Material `json:"attachments,omitempty"`
	IdempotencyKey string            `json:"idempotencyKey,omitempty"`
}

type blueprintWire struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Emoji    string `json:"emoji"`
	Summary  string `json:"summary"`
	Level    string `json:"level"`
	Units    []struct {
		Title      string   `json:"title"`
		Summary    string   `json:"summary"`
		Objectives []string `json:"objectives"`
		Lectures   []struct {
			Title   string `json:"title"`
			Summary string `json:"summary"`
			Lessons []struct {
				Title            string             `json:"title"`
				Summary          string             `json:"summary"`
				Objectives       []string           `json:"objectives"`
				Concepts         []blueprintConcept `json:"concepts"`
				EstimatedMinutes int                `json:"estMinutes"`
				EstimatedMin     int                `json:"estimatedMinutes"`
				Depth            string             `json:"depth"`
				Description      string             `json:"description"`
				Minutes          int                `json:"minutes"`
			} `json:"lessons"`
		} `json:"lectures"`
		Lessons []struct {
			Title            string             `json:"title"`
			Summary          string             `json:"summary"`
			Objectives       []string           `json:"objectives"`
			Concepts         []blueprintConcept `json:"concepts"`
			EstimatedMinutes int                `json:"estMinutes"`
			EstimatedMin     int                `json:"estimatedMinutes"`
			Depth            string             `json:"depth"`
			Description      string             `json:"description"`
			Minutes          int                `json:"minutes"`
		} `json:"lessons"`
	} `json:"units"`
	Projects []struct {
		Title      string               `json:"title"`
		Kind       string               `json:"kind"`
		Brief      string               `json:"brief"`
		Summary    string               `json:"summary"`
		Skills     []string             `json:"skills"`
		UnitIndex  *int                 `json:"unitIndex"`
		Milestones []blueprintMilestone `json:"milestones"`
		Rubric     []struct {
			Criterion   string `json:"criterion"`
			Points      int    `json:"points"`
			Weight      int    `json:"weight"`
			Detail      string `json:"detail"`
			Descriptor  string `json:"descriptor"`
			Description string `json:"description"`
		} `json:"rubric"`
	} `json:"projects"`
}

func (s *Service) craftStart(ctx context.Context, raw json.RawMessage) (any, error) {
	var request craftStartRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Goal = bounded(strings.TrimSpace(request.Goal), 2000)
	if request.Goal == "" && len(request.Attachments) == 0 {
		return nil, errors.New("learning goal or material is required")
	}
	if request.Mode == "" {
		request.Mode = "course"
	}
	now := s.now()
	value := course.Course{
		Title: request.Goal, Emoji: "📘", Goal: request.Goal, Language: "zh-CN", Status: "intake",
		Settings:  course.Settings{Timeline: "balanced", Size: "standard", WeeklyMinutes: 180, StudyDays: []int{1, 2, 3, 4, 5, 6, 0}},
		Materials: request.Attachments, CreatedAt: now, UpdatedAt: now,
	}
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	id, err := s.newID("crs")
	if err != nil {
		return nil, err
	}
	value.ID = id
	value.CreatedAt, value.UpdatedAt = now, now
	created, err := s.store.CreateCourse(ctx, value, s.idempotencyKey("craft", request.IdempotencyKey), hashRequest(map[string]any{"goal": request.Goal, "mode": request.Mode, "materials": request.Attachments}))
	if err != nil {
		return nil, err
	}
	if created.Intake != nil && len(created.Intake.Questions) > 0 {
		return map[string]any{"course": s.courseViewFor(created), "questions": created.Intake.Questions, "resume": true}, nil
	}
	if request.Mode != "course" {
		return map[string]any{"course": s.courseViewFor(created), "questions": []course.IntakeQuestion{}, "skipQuestions": true, "available": false, "notice": "已保存为课程草稿。当前黑板交互聚焦完整课程，其他学习模式尚未接入对应专用流程。"}, nil
	}
	if request.SkipQuestions {
		return map[string]any{"course": s.courseViewFor(created), "questions": []course.IntakeQuestion{}, "skipQuestions": true}, nil
	}
	questions, err := s.generateIntakeQuestions(ctx, created)
	if err != nil {
		// Keep the saved intake course so the learner can retry blueprint generation or use fallback questions.
		return nil, fmt.Errorf("generate intake questions: %w", err)
	}
	created.Intake = &course.Intake{Questions: questions, Answers: map[string]course.IntakeAnswer{}, At: s.now()}
	probe := created
	if err := probe.Normalize(); err != nil {
		return nil, err
	}
	created = probe
	created.UpdatedAt = s.now()
	updated, err := s.store.UpdateCourse(ctx, created, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"course": s.courseViewFor(updated), "questions": updated.Intake.Questions}, nil
}

func (s *Service) courseViewFor(value course.Course) courseView {
	return buildStoredCourseView(value, map[string]storage.LessonSummary{}, map[string]storage.LessonSummary{})
}

func (s *Service) generateIntakeQuestions(ctx context.Context, value course.Course) ([]course.IntakeQuestion, error) {
	reader := strings.Builder{}
	reader.WriteString("请先了解学习者，再设计一门真正适合他的课程。现在只出入学访谈。\n")
	reader.WriteString("学习目标：" + value.Goal + "\n")
	for _, material := range value.Materials {
		reader.WriteString(fmt.Sprintf("已有资料：%s（%s）%s\n", material.Title, material.Kind, bounded(material.Summary, 500)))
	}
	reader.WriteString(`请写 3–5 道针对这个学习目标的选择题，不要问“你是什么水平”这种通用题。
每题考察最影响课程设计的因素：目的/用途、现有基础、可用时间、偏好讲解方式、最想侧重的内容。
每题 3–6 个具体而真实的选项，每个选项带一句 detail 说明；只有可多选时才设 multi=true。
返回结构：
{"questions":[{"prompt":"…","topic":"purpose|level|timeline|style|focus|other","multi":false,"options":[{"label":"…","detail":"…"}]}]}`)
	raw, err := s.generateJSON(ctx, "questions", value, reader.String(), 5500, func(parsed json.RawMessage) error {
		var wire struct {
			Questions []course.IntakeQuestion `json:"questions"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		probe := course.Course{Title: value.Title, Status: "intake", Intake: &course.Intake{Questions: wire.Questions}}
		if err := probe.Normalize(); err != nil {
			return err
		}
		if len(probe.Intake.Questions) == 0 {
			return errors.New("the model did not return at least one usable question")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var wire struct {
		Questions []course.IntakeQuestion `json:"questions"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	probe := course.Course{Title: value.Title, Status: "intake", Intake: &course.Intake{Questions: wire.Questions}}
	if err := probe.Normalize(); err != nil {
		return nil, err
	}
	return probe.Intake.Questions, nil
}

type craftBlueprintRequest struct {
	CourseID      string                         `json:"courseId"`
	Answers       map[string]course.IntakeAnswer `json:"answers,omitempty"`
	Timeline      string                         `json:"timeline,omitempty"`
	Size          string                         `json:"size,omitempty"`
	WeeklyMinutes int                            `json:"weeklyMinutes,omitempty"`
	Deadline      string                         `json:"deadline,omitempty"`
	Async         bool                           `json:"async,omitempty"`
}

func (s *Service) craftBlueprint(ctx context.Context, raw json.RawMessage) (any, error) {
	return s.craftBlueprintWithJob(ctx, raw)
}

func buildBlueprintPrompt(value course.Course) string {
	var out strings.Builder
	out.WriteString("请为学习者设计课程蓝图，直接输出合法 JSON。\n")
	out.WriteString("学习目标：" + value.Goal + "\n")
	if value.Intake != nil {
		for _, question := range value.Intake.Questions {
			answer, ok := value.Intake.Answers[question.ID]
			if !ok {
				continue
			}
			selected := make([]string, 0, len(answer.Choice))
			for _, id := range answer.Choice {
				for _, option := range question.Options {
					if option.ID == id {
						selected = append(selected, option.Label)
					}
				}
			}
			if answer.Other != "" {
				selected = append(selected, "其他："+answer.Other)
			}
			if len(selected) > 0 {
				out.WriteString("- " + question.Prompt + " → " + strings.Join(selected, "；") + "\n")
			}
		}
	}
	if len(value.Materials) > 0 {
		out.WriteString("学习者资料：\n")
		for _, material := range value.Materials {
			out.WriteString("- " + material.Title + "：" + bounded(material.Summary, 400) + "\n")
		}
	}
	sizeRules := map[string]string{
		"short":    "精简：1–2 个单元，每单元 1–2 个 lecture，每个 lecture 1–2 个 lesson（3–6 讲）",
		"standard": "标准：2–3 个单元，每单元 2 个 lecture，每个 lecture 2–3 个 lesson（8–15 讲）",
		"full":     "完整：3–4 个单元，每单元 2 个 lecture，每个 lecture 2–3 个 lesson（12–20 讲）",
		"system":   "系统课：4 个单元，每单元 2 个 lecture，每个 lecture 2 个 lesson（约 16 讲，后续可扩展）",
		"auto":     "让老师决定：根据目标和时间预算给出合适规模，小块目标可以只有 1–4 讲，不凑数",
	}
	timelineRules := map[string]string{"intensive": "冲刺节奏", "balanced": "稳步节奏", "relaxed": "不设期限"}
	out.WriteString("课程规模：" + sizeRules[value.Settings.Size] + "。学习节奏：" + timelineRules[value.Settings.Timeline] + "；每周可用 " + fmt.Sprint(value.Settings.WeeklyMinutes) + " 分钟。\n")
	out.WriteString(`要求：结合访谈答案与先修关系设计个性化课程；每讲 10–20 分钟并只讲清一个核心概念；先建立直觉，再给定义、推导和应用；写 1 个贴合目标的实战项目（3 条里程碑，3 条 rubric，合计 100 分）。
必须使用以下枚举值：depth 只能是 intuition、definition、derivation、application、extension 之一；level 只能是 beginner、intermediate、advanced 之一；kind 只能是 code、writing、analysis、design、practice、other 之一。
返回结构：
{"title":"…","subtitle":"…","emoji":"🧮","summary":"…","level":"intermediate","units":[{"title":"…","summary":"…","objectives":["…"],"lectures":[{"title":"…","summary":"…","lessons":[{"title":"…","summary":"…","objectives":["…"],"concepts":["…"],"estMinutes":15,"depth":"intuition"}]}]}],"projects":[{"title":"…","kind":"code","brief":"…","skills":["…"],"unitIndex":1,"milestones":[{"title":"…","detail":"…"}],"rubric":[{"criterion":"…","points":40,"detail":"…"}]}]}`)
	return out.String()
}

func constructBlueprint(existing course.Course, raw json.RawMessage) (course.Course, error) {
	var wire blueprintWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return course.Course{}, err
	}
	if len(wire.Units) == 0 {
		return course.Course{}, errors.New("the blueprint has no units")
	}
	value := course.Course{
		Title: wire.Title, Subtitle: wire.Subtitle, Emoji: wire.Emoji, Summary: wire.Summary,
		Level: wire.Level, Goal: existing.Goal, Language: "zh-CN", Status: "blueprint",
		Settings: existing.Settings, Intake: existing.Intake, Materials: existing.Materials,
		CreatedAt: existing.CreatedAt,
	}
	seenConcepts := map[string]int{}
	for _, unit := range wire.Units {
		outUnit := course.Unit{Title: unit.Title, Summary: unit.Summary, Objectives: unit.Objectives}
		lectures := unit.Lectures
		if len(lectures) == 0 && len(unit.Lessons) > 0 {
			lectures = append(lectures, struct {
				Title   string `json:"title"`
				Summary string `json:"summary"`
				Lessons []struct {
					Title            string             `json:"title"`
					Summary          string             `json:"summary"`
					Objectives       []string           `json:"objectives"`
					Concepts         []blueprintConcept `json:"concepts"`
					EstimatedMinutes int                `json:"estMinutes"`
					EstimatedMin     int                `json:"estimatedMinutes"`
					Depth            string             `json:"depth"`
					Description      string             `json:"description"`
					Minutes          int                `json:"minutes"`
				} `json:"lessons"`
			}{Title: unit.Title, Summary: unit.Summary, Lessons: unit.Lessons})
		}
		for _, lecture := range lectures {
			outLecture := course.Lecture{Title: lecture.Title, Summary: lecture.Summary}
			for _, lesson := range lecture.Lessons {
				item := course.OutlineLesson{
					Title: lesson.Title, Summary: firstNonEmpty(lesson.Summary, lesson.Description), Objectives: lesson.Objectives,
					EstimatedMinutes: firstPositive(lesson.EstimatedMinutes, lesson.EstimatedMin, lesson.Minutes), Depth: normalizeBlueprintDepth(lesson.Depth), Kind: "lesson",
				}
				for _, conceptItem := range lesson.Concepts {
					concept := strings.TrimSpace(conceptItem.String())
					if concept == "" {
						continue
					}
					// Reuse a concept id when the same idea returns across lessons,
					// so progress and practice evidence accumulate in one place.
					if existingIndex, ok := seenConcepts[concept]; ok {
						item.Concepts = append(item.Concepts, course.Concept{Label: concept, ID: fmt.Sprintf("cpt-%03d", existingIndex)})
						continue
					}
					seenConcepts[concept] = len(seenConcepts) + 1
					item.Concepts = append(item.Concepts, course.Concept{Label: concept, ID: fmt.Sprintf("cpt-%03d", seenConcepts[concept])})
				}
				outLecture.Lessons = append(outLecture.Lessons, item)
			}
			outUnit.Lectures = append(outUnit.Lectures, outLecture)
		}
		value.Units = append(value.Units, outUnit)
	}
	for _, project := range wire.Projects {
		brief := firstNonEmpty(project.Brief, project.Summary)
		out := course.Project{Title: project.Title, Kind: normalizeBlueprintProjectKind(project.Kind), Brief: brief, Skills: project.Skills}
		if project.UnitIndex != nil && len(wire.Units) > 0 {
			index := *project.UnitIndex
			if index < 0 {
				index = 0
			}
			if index >= len(wire.Units) {
				index = len(wire.Units) - 1
			}
			out.UnitID = fmt.Sprintf("unt-%d", index+1)
		} else if len(wire.Units) > 0 {
			out.UnitID = fmt.Sprintf("unt-%d", len(wire.Units))
		}
		for _, milestone := range project.Milestones {
			if title := strings.TrimSpace(milestone.Title); title != "" {
				out.Milestones = append(out.Milestones, course.Milestone{Title: title, Detail: milestone.Detail})
			}
		}
		for _, criterion := range project.Rubric {
			points := firstPositive(criterion.Points, criterion.Weight)
			detail := firstNonEmpty(criterion.Detail, criterion.Descriptor, criterion.Description)
			if strings.TrimSpace(criterion.Criterion) == "" {
				continue
			}
			out.Rubric = append(out.Rubric, course.RubricCriterion{Criterion: criterion.Criterion, Points: points, Detail: detail})
		}
		value.Projects = append(value.Projects, out)
	}
	if len(value.Projects) == 0 && len(value.Units) > 0 {
		lastUnit := value.Units[len(value.Units)-1]
		value.Projects = append(value.Projects, course.Project{
			Title: "综合实践：" + lastUnit.Title, Kind: "practice",
			Brief:  "把本课程的核心概念用一个小型真实问题串起来，提交完整过程、结果与反思。",
			Skills: []string{"概念迁移", "问题解决", "表达与反思"}, UnitID: lastUnit.ID,
			Milestones: []course.Milestone{{Title: "明确问题与输入", Detail: "写下目标、已知条件与预期结果。"}, {Title: "完成核心任务", Detail: "用课程方法分步求解并记录关键选择。"}, {Title: "检查与反思", Detail: "核对结果、解释理由并总结易错点。"}},
			Rubric:     []course.RubricCriterion{{Criterion: "核心概念运用", Points: 40, Detail: "方法正确、步骤完整。"}, {Criterion: "结果与检验", Points: 35, Detail: "结果可验证，能解释关键步骤。"}, {Criterion: "表达与反思", Points: 25, Detail: "结构清晰，能指出局限与改进。"}},
		})
	}
	if err := value.Normalize(); err != nil {
		return course.Course{}, err
	}
	return value, nil
}

func normalizeBlueprintDepth(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "intuition", "入门", "直觉", "直观", "inductive":
		return "intuition"
	case "definition", "定义", "核心", "概念":
		return "definition"
	case "derivation", "推导", "证明", "derive", "proof":
		return "derivation"
	case "application", "应用", "练习", "实战":
		return "application"
	case "extension", "进阶", "扩展", "拓展", "advanced":
		return "extension"
	default:
		return ""
	}
}

func normalizeBlueprintProjectKind(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "code", "编程", "代码", "开发":
		return "code"
	case "writing", "写作", "报告":
		return "writing"
	case "analysis", "分析", "数据分析":
		return "analysis"
	case "design", "设计":
		return "design"
	case "practice", "实战", "实战项目", "练习", "项目":
		return "practice"
	case "other", "":
		return "practice"
	default:
		return "practice"
	}
}

type generateOptions struct {
	MaxTokens int
	Effort    string
}

func (s *Service) generateJSON(ctx context.Context, stage string, value course.Course, user string, maxTokens int, validate func(json.RawMessage) error) (json.RawMessage, error) {
	return s.generateJSONWithProgress(ctx, trackerFromContext(ctx), stage, value, user, validate)
}

func (s *Service) generateJSONWithOptions(ctx context.Context, stage string, value course.Course, user string, options generateOptions, validate func(json.RawMessage) error) (json.RawMessage, error) {
	return s.generateJSONWithProgress(ctx, trackerFromContext(ctx), stage, value, user, validate)
}

// generateJSONWithProgress asks the Node-local agent.chat capability for
// strict JSON, forwards streaming deltas to the durable job when present, and
// gives the model one repair attempt for malformed or schema-invalid output.
func (s *Service) generateJSONWithProgress(ctx context.Context, tracker *jobTracker, stage string, value course.Course, user string, validate func(json.RawMessage) error) (json.RawMessage, error) {
	if s.hostCaller != nil {
		ctx = pluginruntime.WithHostCaller(ctx, s.hostCaller)
	}
	system := tutorPersona + "\n" + jsonOnly
	switch stage {
	case "skeleton":
		system += "\n你是一名资深课程设计师：只做简洁的课程骨架规划，给出单元标题、简短摘要和讲数，不写讲次正文，不展开长篇解释，直接返回 JSON。"
	case "blueprint":
		system += "\n你是一名资深课程设计师：课程有清晰先修关系、每讲一个核心概念、充分练习与真实应用项目。"
	case "practice", "flashcards", "quiz":
		system += "\n你是一名严谨的命题教师：问题必须可判定、无歧义、覆盖常见误区，解析解释为什么，题目难度与学习者匹配。"
	case "lesson", "aside", "assist", "short":
		system += "\n你是一名会写黑板的私教：把抽象知识拆成连续的教学步子，用图、公式、例题和即时检查让学习者跟得上；无法确认的内容先说明边界。"
	case "sheet":
		system += "\n你是一名做考前速查页的老师：只保留准确、可快速扫读的定义、公式、识别条件、例子与易错点。"
	case "notes":
		system += "\n你是一名善于整理学习笔记的老师：结构清晰、忠于资料、区分事实与推论，并给出可执行的复习线索。"
	case "digest":
		system += "\n你是一名长文档消化专家：提炼主旨、结构、关键论据与自测问题，不编造原文没有的事实。"
	default:
		system += "\n你是一名擅长首次面谈的导师：先提出最影响课程设计的短选择题。"
	}
	text, streamErr := s.streamWithProgress(ctx, tracker, stage, system, user, nil)
	if streamErr != nil {
		if partial, parseErr := extractJSONObject(text); parseErr == nil {
			if validateErr := validate(partial); validateErr == nil {
				return partial, nil
			}
		}
		return nil, friendlyModelError(streamErr)
	}
	parsed, parseErr := extractJSONObject(text)
	checkErr := parseErr
	if checkErr == nil {
		checkErr = validate(parsed)
	}
	if checkErr == nil {
		return parsed, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	repairUser := user + "\n\n<previous_reply>\n" + bounded(text, 12000) + "\n</previous_reply>\n上一次输出未通过校验： " + bounded(checkErr.Error(), 700) + "\n请重新返回完整且合法的 JSON，严格遵循要求的字段名，不要代码围栏或解释。"
	second, err := s.streamWithProgress(ctx, tracker, stage, system, repairUser, nil)
	if err != nil {
		return nil, friendlyModelError(err)
	}
	parsed, err = extractJSONObject(second)
	if err != nil {
		return nil, fmt.Errorf("model returned invalid JSON after repair: %w", err)
	}
	if err := validate(parsed); err != nil {
		return nil, fmt.Errorf("model returned an unusable %s: %w", stage, err)
	}
	return parsed, nil
}

// friendlyModelError turns host capability errors into a learner-facing reason
// while preserving the original cause for logs and tests.
func friendlyModelError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "timed out") || strings.Contains(message, "timeout"):
		return fmt.Errorf("模型响应超时，请稍后重试或继续未完成的生成: %w", err)
	case strings.Contains(message, "returned no text") || strings.Contains(message, "no content"):
		return fmt.Errorf("模型没有返回正文，请重试: %w", err)
	default:
		return err
	}
}

// streamWithProgress calls Node-local agent.chat. Unlike the legacy model.*
// gateway it has no per-call maxOutputTokens or forced reasoningEffort; the
// Node profile decides output length and reasoning budget.
func (s *Service) streamWithProgress(ctx context.Context, tracker *jobTracker, stage, system, user string, onDelta func(string)) (string, error) {
	if s.hostCaller != nil {
		ctx = pluginruntime.WithHostCaller(ctx, s.hostCaller)
	}
	messages := make([]map[string]string, 0, 2)
	if strings.TrimSpace(system) != "" {
		messages = append(messages, map[string]string{"role": "system", "content": system})
	}
	messages = append(messages, map[string]string{"role": "user", "content": user})
	var streamed strings.Builder
	seq := uint64(0)
	result, err := pluginruntime.AgentChat(ctx, map[string]any{"messages": messages}, func(event pluginruntime.HostEvent) {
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
		if tracker != nil {
			tracker.delta(delta.Text)
			if stage == "blueprint" && strings.EqualFold(tracker.job.Kind, "blueprint") {
				if preview := streamingOutlinePreview(streamed.String()); preview != nil {
					tracker.setPreview(preview, "blueprint")
				}
			}
		}
		if onDelta != nil {
			onDelta(delta.Text)
		}
		seq++
		_ = pluginruntime.Emit(ctx, "delta", seq, map[string]any{"text": delta.Text, "stage": stage}, false)
	})
	if err != nil {
		return streamed.String(), err
	}
	var payload struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(result, &payload) == nil && strings.TrimSpace(payload.Text) != "" {
		return payload.Text, nil
	}
	if text := strings.TrimSpace(streamed.String()); text != "" {
		return text, nil
	}
	return "", errors.New("model returned no content")
}

func streamingOutlinePreview(partial string) map[string]any {
	text := strings.TrimSpace(partial)
	if !strings.Contains(text, "\"title\"") && !strings.Contains(text, "\"units\"") {
		return nil
	}
	title := ""
	if index := strings.Index(text, "\"title\""); index >= 0 {
		rest := text[index+len("\"title\""):]
		if colon := strings.IndexByte(rest, ':'); colon >= 0 {
			rest = strings.TrimSpace(rest[colon+1:])
			if len(rest) > 0 && rest[0] == '"' {
				rest = rest[1:]
				if end := strings.IndexByte(rest, '"'); end >= 0 {
					title = rest[:end]
				} else {
					title = tailRunes(rest, 80)
				}
			}
		}
	}
	units := make([]string, 0)
	unitKey := "\"units\""
	if index := strings.Index(text, unitKey); index >= 0 {
		rest := text[index+len(unitKey):]
		for {
			titleIndex := strings.Index(rest, "\"title\"")
			if titleIndex < 0 {
				break
			}
			piece := rest[titleIndex+len("\"title\""):]
			if colon := strings.IndexByte(piece, ':'); colon >= 0 {
				piece = strings.TrimSpace(piece[colon+1:])
				if len(piece) > 0 && piece[0] == '"' {
					piece = piece[1:]
					if end := strings.IndexByte(piece, '"'); end >= 0 {
						if value := strings.TrimSpace(piece[:end]); value != "" && value != title {
							units = append(units, value)
						}
					}
				}
			}
			next := rest[titleIndex+len("\"title\""):]
			if len(next) <= 1 {
				break
			}
			rest = next
		}
	}
	lessonCount := strings.Count(text, "\"estMinutes\"")
	return map[string]any{"title": title, "units": units, "lessonCount": lessonCount, "streaming": true}
}

// extractJSONObject is strict on purpose: if the JSON is incomplete or malformed,
// generateJSON repairs it rather than saving a truncated model response. It
// returns the first complete JSON object and ignores anything the model repeats
// after it (some providers stream the same reply twice).
func extractJSONObject(raw string) (json.RawMessage, error) {
	text := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if strings.HasPrefix(text, "```") {
		if newline := strings.IndexByte(text, '\n'); newline >= 0 {
			text = text[newline+1:]
		}
		if end := strings.LastIndex(text, "```"); end >= 0 {
			text = text[:end]
		}
		text = strings.TrimSpace(text)
	}
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return nil, errors.New("response did not contain a JSON object")
	}
	body := text[start:]
	decoder := json.NewDecoder(strings.NewReader(body))
	var parsed json.RawMessage
	if err := decoder.Decode(&parsed); err != nil {
		return nil, err
	}
	if len(parsed) == 0 {
		return nil, errors.New("response did not contain a JSON object")
	}
	return json.RawMessage(parsed), nil
}

type sheetRequest struct {
	CourseID string `json:"courseId"`
	UnitID   string `json:"unitId"`
}

func (s *Service) saveSheet(ctx context.Context, raw json.RawMessage) (any, error) {
	var request sheetRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID, request.UnitID = strings.TrimSpace(request.CourseID), strings.TrimSpace(request.UnitID)
	if request.CourseID == "" || request.UnitID == "" {
		return nil, errors.New("courseId and unitId are required")
	}
	existing, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	unit, _ := findCourseUnit(existing, request.UnitID)
	if unit == nil {
		return nil, errors.New("course unit was not found")
	}
	for _, sheet := range existing.Sheets {
		if sheet.UnitID == request.UnitID && len(sheet.Sections) > 0 {
			return map[string]any{"ok": true, "sheet": sheet, "course": s.courseViewFor(existing)}, nil
		}
	}
	var prompt strings.Builder
	prompt.WriteString("为下面这个单元生成一页可打印的复习速查表。只保留能在 3 分钟内扫读的要点、公式、易错点与微型例子，不编造资料。\n")
	prompt.WriteString("课程：" + existing.Title + "；单元：" + unit.Title + "\n" + bounded(unit.Summary, 500) + "\n")
	prompt.WriteString("学习本单元前的已有基础：")
	basis := make([]string, 0, len(unit.Objectives))
	basis = append(basis, unit.Objectives...)
	if existing.Level != "" {
		basis = append(basis, "课程标注的基础级别："+existing.Level)
	}
	prompt.WriteString(strings.Join(basis, "；") + "\n")
	for _, lecture := range unit.Lectures {
		for _, lesson := range lecture.Lessons {
			prompt.WriteString("- " + lesson.Title + "：" + bounded(lesson.Summary, 300) + "\n")
		}
	}
	prompt.WriteString(`返回 {"title":"速查表标题","sections":[{"heading":"部分标题","items":["一条速查内容，含公式时用 $…$"]}]}，3–6 个 sections。`)
	generated, err := s.generateJSONWithProgress(ctx, trackerFromContext(ctx), "sheet", existing, prompt.String(), func(parsed json.RawMessage) error {
		var wire struct {
			Title    string                `json:"title"`
			Sections []course.SheetSection `json:"sections"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		probe := existing
		probe.Sheets = append(append([]course.CheatSheet{}, existing.Sheets...), course.CheatSheet{ID: fmt.Sprintf("sheet-%s", unit.ID), UnitID: unit.ID, Title: wire.Title, Sections: wire.Sections})
		if err := probe.Normalize(); err != nil {
			return err
		}
		if len(probe.Sheets) == len(existing.Sheets) || len(probe.Sheets[len(probe.Sheets)-1].Sections) == 0 {
			return errors.New("sheet needs non-empty sections")
		}
		return nil
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	var wire struct {
		Title    string                `json:"title"`
		Sections []course.SheetSection `json:"sections"`
	}
	if err := json.Unmarshal(generated, &wire); err != nil {
		return nil, err
	}
	if wire.Title == "" {
		wire.Title = unit.Title + " · 速查表"
	}
	existing.Sheets = append(existing.Sheets, course.CheatSheet{ID: fmt.Sprintf("sheet-%s", unit.ID), UnitID: unit.ID, Title: wire.Title, Sections: wire.Sections})
	probe := existing
	if err := probe.Normalize(); err != nil {
		return nil, err
	}
	for _, sheet := range probe.Sheets {
		if sheet.UnitID == unit.ID {
			existing.Sheets = append([]course.CheatSheet{}, probe.Sheets...)
			updated, updateErr := s.store.UpdateCourse(ctx, existing, s.now())
			if updateErr != nil {
				return nil, updateErr
			}
			return map[string]any{"ok": true, "sheet": sheet, "course": s.courseViewFor(updated)}, nil
		}
	}
	return nil, errors.New("sheet was not saved")
}

func findCourseUnit(value course.Course, unitID string) (*course.Unit, int) {
	count := 0
	for index := range value.Units {
		if value.Units[index].ID != unitID {
			continue
		}
		for _, lecture := range value.Units[index].Lectures {
			count += len(lecture.Lessons)
		}
		return &value.Units[index], count
	}
	return nil, 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstPositive(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

type lessonGenerateRequest struct {
	CourseID        string `json:"courseId,omitempty"`
	OutlineLessonID string `json:"outlineLessonId,omitempty"`
	LessonID        string `json:"lessonId,omitempty"`
	Regenerate      bool   `json:"regenerate,omitempty"`
	Async           bool   `json:"async,omitempty"`
	IdempotencyKey  string `json:"idempotencyKey,omitempty"`
}

func (s *Service) generateLesson(ctx context.Context, raw json.RawMessage) (any, error) {
	var request lessonGenerateRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Async = false
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.OutlineLessonID = strings.TrimSpace(request.OutlineLessonID)
	request.LessonID = strings.TrimSpace(request.LessonID)
	var value course.Course
	var unit *course.Unit
	var lecture *course.Lecture
	var outline course.OutlineLesson
	position := 0
	if request.LessonID != "" {
		stored, err := s.store.GetLesson(ctx, request.LessonID)
		if err != nil {
			return nil, err
		}
		if !request.Regenerate {
			return stored, nil
		}
		request.CourseID, request.OutlineLessonID = stored.CourseID, stored.OutlineLessonID
	}
	if request.CourseID == "" || request.OutlineLessonID == "" {
		return nil, errors.New("courseId and outlineLessonId (or lessonId) are required")
	}
	value, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	if value.Status != "ready" {
		return nil, errors.New("confirm the course blueprint before preparing lessons")
	}
	found := false
	for ui := range value.Units {
		for li := range value.Units[ui].Lectures {
			for oi, entry := range value.Units[ui].Lectures[li].Lessons {
				position++
				if entry.ID == request.OutlineLessonID {
					unit, lecture, outline, found = &value.Units[ui], &value.Units[ui].Lectures[li], entry, true
					if entry.LessonID != "" {
						request.LessonID = entry.LessonID
					}
					_ = oi
					break
				}
			}
			if found {
				break
			}
		}
		if found {
			break
		}
	}
	if !found || unit == nil || lecture == nil {
		return nil, errors.New("outline lesson was not found in the course")
	}
	key := s.idempotencyKey("lesson-generate", request.IdempotencyKey)
	if request.LessonID != "" && !request.Regenerate {
		if existing, err := s.store.GetLesson(ctx, request.LessonID); err == nil {
			return existing, nil
		}
	}
	prompt := buildLessonPrompt(value, *unit, *lecture, outline, position)
	resultRaw, err := s.generateJSONWithProgress(ctx, trackerFromContext(ctx), "lesson", value, prompt, func(parsed json.RawMessage) error {
		_, err := constructLesson(value, *unit, *lecture, outline, parsed)
		return err
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	created, err := constructLesson(value, *unit, *lecture, outline, resultRaw)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	created.IdempotencyKey = ""
	created.SourceFormat = "syntropy.ai-teacher-board/generated-v1"
	created.CourseID, created.UnitID, created.LectureID, created.OutlineLessonID = value.ID, unit.ID, lecture.ID, outline.ID
	created.CourseTitle, created.UnitTitle = value.Title, unit.Title
	if request.Regenerate {
		return nil, errors.New("已有讲次暂不支持原地重备，因为会变动随堂检查与错题引用；请改用新的蓝图提案")
	}
	idKey := key + "-" + outline.ID
	if request.IdempotencyKey != "" {
		idKey = request.IdempotencyKey
	}
	persisted, err := s.persistLesson(ctx, created, idKey)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.AttachCourseLesson(ctx, value.ID, outline.ID, persisted.ID, persisted.UpdatedAt); err != nil {
		return nil, fmt.Errorf("lesson saved but course outline was not linked: %w", err)
	}
	_ = s.store.CompleteRequestsForCourse(ctx, value.ID, "intake")
	return persisted, nil
}

type blueprintReviseRequest struct {
	CourseID    string `json:"courseId"`
	Instruction string `json:"instruction"`
}

// proposeBlueprintRevision returns a preview only. The learner must explicitly
// apply it, which avoids silently rewriting a confirmed course's progress.
func (s *Service) proposeBlueprintRevision(ctx context.Context, raw json.RawMessage) (any, error) {
	var request blueprintReviseRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.Instruction = bounded(strings.TrimSpace(request.Instruction), 2000)
	if request.CourseID == "" || request.Instruction == "" {
		return nil, errors.New("courseId and instruction are required")
	}
	existing, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	if existing.Status == "intake" || existing.Status == "archived" {
		return nil, errors.New("生成蓝图后才能提出修改")
	}
	base := existing
	base.Status = "blueprint"
	var revision course.Course
	validator := func(parsed json.RawMessage) error {
		candidate, e := constructBlueprint(base, parsed)
		if e != nil {
			return e
		}
		candidate.ID, candidate.CreatedAt, candidate.Settings = existing.ID, existing.CreatedAt, existing.Settings
		candidate.Intake, candidate.Materials = existing.Intake, existing.Materials
		candidate.Sheets = nil
		if candidate.Title == "" {
			candidate.Title = existing.Title
		}
		revision = candidate
		return nil
	}
	parsed, err := s.generateJSONWithProgress(ctx, trackerFromContext(ctx), "blueprint", base, buildRevisePrompt(base, request.Instruction), validator)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if err := validator(parsed); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if existing.Status == "blueprint" {
		if err := s.store.SaveBlueprintProposal(ctx, existing.ID, request.Instruction, revision, s.now()); err != nil {
			return nil, err
		}
		view := s.courseViewFor(revision)
		return map[string]any{"ok": true, "course": view, "proposal": view, "summary": "已依据修改意见重新设计蓝图；尚未覆盖原课程。"}, nil
	}
	if err := s.store.SaveBlueprintProposal(ctx, existing.ID, request.Instruction, revision, s.now()); err != nil {
		return nil, err
	}
	view := s.courseViewFor(revision)
	return map[string]any{"ok": true, "course": view, "summary": "已依据修改意见重新设计蓝图；尚未覆盖原课程。"}, nil
}

func (s *Service) applyBlueprintRevision(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CourseID string `json:"courseId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	if request.CourseID == "" {
		return nil, errors.New("courseId is required")
	}
	existing, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	revision, found, err := s.store.GetBlueprintProposal(ctx, existing.ID)
	if err != nil {
		return nil, err
	}
	if !found {
		return map[string]any{"ok": false, "error": "还没有待应用的蓝图提案"}, nil
	}
	// The new outline starts without attached lessons: the old outline lesson IDs
	// no longer identify the same topics. The previous lessons remain available
	// by ID in history and in the undo snapshot.
	revision.ID, revision.Goal, revision.Language = existing.ID, existing.Goal, existing.Language
	revision.Settings, revision.Intake, revision.Materials = existing.Settings, existing.Intake, existing.Materials
	revision.Status = "blueprint"
	revision.CreatedAt = existing.CreatedAt
	for ui := range revision.Units {
		for li := range revision.Units[ui].Lectures {
			for oi := range revision.Units[ui].Lectures[li].Lessons {
				revision.Units[ui].Lectures[li].Lessons[oi].LessonID = ""
			}
		}
	}
	if err := revision.Normalize(); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	updated, err := s.store.ApplyBlueprintProposal(ctx, revision, s.now())
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	return map[string]any{"ok": true, "course": s.courseViewFor(updated)}, nil
}

func buildRevisePrompt(value course.Course, instruction string) string {
	var current strings.Builder
	current.WriteString("现有课程标题：" + value.Title + "\n摘要：" + value.Summary + "\n")
	current.WriteString("学习者原目标：" + value.Goal + "\n")
	for _, unit := range value.Units {
		current.WriteString("- 单元 " + unit.Title + "\n")
		for _, lecture := range unit.Lectures {
			current.WriteString("  章节 " + lecture.Title + "\n")
			for _, item := range lecture.Lessons {
				current.WriteString("    - " + item.Title + "（" + fmt.Sprint(item.EstimatedMinutes) + " 分钟）\n")
			}
		}
	}
	current.WriteString("现有项目：" + fmt.Sprint(len(value.Projects)) + " 个。\n")
	return buildBlueprintPrompt(value) + "\n修改意见（最高优先级）：" + instruction + "\n" + current.String() + "\n请只返回修改后的完整蓝图 JSON；保留用户学习目标和有效先修关系，不要返回只含改动的片段，不要解释。"
}

func buildLessonPrompt(value course.Course, unit course.Unit, lecture course.Lecture, outline course.OutlineLesson, position int) string {
	var out strings.Builder
	out.WriteString("请为这一讲写可直接在课堂白板逐句讲授的板书。只返回合法 JSON，不要代码围栏或解释。\n")
	out.WriteString("课程：" + value.Title + "；目标：" + value.Goal + "\n")
	out.WriteString("位置：" + unit.Title + " / " + lecture.Title + " / 第 " + fmt.Sprint(position) + " 讲：" + outline.Title + "（" + fmt.Sprint(minutesForLesson(lessonView{OutlineLesson: outline})) + " 分钟，" + firstNonEmpty(outline.Depth, "intuition") + "）\n")
	if outline.Summary != "" {
		out.WriteString("本讲摘要：" + outline.Summary + "\n")
	}
	if len(outline.Objectives) > 0 {
		out.WriteString("学习目标：" + strings.Join(outline.Objectives, "；") + "\n")
	}
	if len(outline.Concepts) > 0 {
		parts := make([]string, 0, len(outline.Concepts))
		for _, concept := range outline.Concepts {
			parts = append(parts, concept.ID+"="+concept.Label)
		}
		out.WriteString("概念（id=名称）：" + strings.Join(parts, "，") + "\n")
	}
	if value.Level != "" {
		out.WriteString("学习者基础：" + value.Level + "\n")
	}
	if value.Intake != nil {
		for _, question := range value.Intake.Questions {
			a, ok := value.Intake.Answers[question.ID]
			if !ok || (len(a.Choice) == 0 && strings.TrimSpace(a.Other) == "") {
				continue
			}
			out.WriteString("访谈：" + question.Prompt + " → ")
			for _, cid := range a.Choice {
				for _, option := range question.Options {
					if option.ID == cid {
						out.WriteString(option.Label + "；")
					}
				}
			}
			if a.Other != "" {
				out.WriteString("其他：" + a.Other)
			}
			out.WriteString("\n")
		}
	}
	out.WriteString("课程大纲（保持先修顺序）：")
	for _, u := range value.Units {
		out.WriteString(" " + u.Title + "；")
		for _, l := range u.Lectures {
			for _, item := range l.Lessons {
				out.WriteString(item.Title + "(" + firstNonEmpty(item.Depth, "intuition") + ")；")
			}
		}
	}
	out.WriteString("\n要求：\n")
	out.WriteString("- 写 8 个教学步骤（可按内容在 6–12 步之间调整），每步一个核心动作；第1步从真实问题或几何直观引入，中间建立直觉与定义、完整算一道例题，最后总结 2–3 个要点。\n")
	out.WriteString("- 每步只给 1–2 句自然中文口语 say，以及 1–3 个白板 ops，数学用 $…$，不要冗长段落。白板操作统一用 ‘t’ 字段（不是 ‘type’），公式 op 写 {\"t\":\"math\",\"tex\":\"…\"}。\n")
	out.WriteString("- 能画图就更直观：讲到几何、向量、函数、概率分布、矩阵变换时，主动用 op 画图——正是这些图让板书像老师在黑板上示范。\n")
	out.WriteString("  · {\"t\":\"svg\",\"svg\":\"<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 480 300'>...</svg>\",\"caption\":\"图上文字\"}：几何图、坐标系、向量箭头、示意图。必须完整闭合 XML；只用 line/polyline/polygon/circle/rect/ellipse/path/text/tspan/g 和基本 fill/stroke 属性；文字标签不要写 LaTeX，用普通 Unicode（如 ω₀、x²、√2）。\n")
	out.WriteString("  · {\"t\":\"chart\",\"kind\":\"bar|line|scatter|area|pie\",\"title\":\"…\",\"xLabel\":\"…\",\"yLabel\":\"…\",\"series\":[{\"name\":\"…\",\"points\":[[x,y],…]}]} 或 {\"t\":\"chart\",\"kind\":\"bar\",\"data\":[{\"label\":\"…\",\"value\":1}]}：数据图表，由应用按数据精确绘制。\n")
	out.WriteString("  · {\"t\":\"plot\",\"fns\":[{\"y\":\"x^2\"}],\"x\":[-3,3],\"y\":[-1,9],\"title\":\"…\",\"xLabel\":\"x\",\"yLabel\":\"y\"}：函数图像，由应用按公式计算逐点绘制；可用 sin/cos/tan/asin/acos/atan/exp/ln/log10/sqrt/abs/min/max/floor/ceil/round/pow/if/piecewise 和常数 pi、e；支持 params 滑块、points、lines、shade、tangents。公式必须用括号写函数调用，如 sin(2*x)。\n")
	out.WriteString("- 8 个步骤中至少 2–3 步要有 svg/chart/plot 图，尤其是引入、定义、例题步骤；不要只写文字。\n")
	out.WriteString("- 每张图必须让观众一眼看懂：svg 用 520×320 左右 viewBox，线宽 2–3、字号 15–18、主色 #2f6fde / #d64545 / #2f9e6e，标签用普通 Unicode（不要写 LaTeX）；plot 至少含一个有意义的参数或几何标记；chart 用真实数据。图后配一句 caption。\n")
	out.WriteString("- 每个图 op 只放该图的领域字段，不要把无关字段塞进去；表格用 {\"t\":\"table\",\"head\":[...],\"rows\":[[...]]}。\n")
	out.WriteString(boardPromptReference("完整课堂板书"))
	out.WriteString("- 第3、6、8步各放一个顶层 check 字段（不要写进 ops！）：第3步 choice（4个选项），第6步 blank 或 number，第8步 work 或 short；每题给 hints、explanation、conceptIds、difficulty。多选题用 kind=\"multi\"，answer 为选项索引数组。\n")
	out.WriteString("- 讲解与板书同步：每个 op 给 at 字段，表示它应在 say 第几句被写出（0-based，句号/问号/感叹号/分号断句），同一步内 at 不下降。\n")
	out.WriteString("- 返回结构示例（注意第3步的 check 与 ops 同级）：{\"steps\":[{\"id\":\"step-1\",\"title\":\"短标题\",\"say\":\"口语讲解\",\"ops\":[{\"t\":\"title\",\"text\":\"…\",\"at\":0}],\"conceptIds\":[\"cpt-001\"]},{\"id\":\"step-3\",\"title\":\"检查\",\"say\":\"试一下。\",\"ops\":[{\"t\":\"p\",\"text\":\"先算再选。\",\"at\":0}],\"check\":{\"kind\":\"choice\",\"prompt\":\"…？\",\"options\":[\"A\",\"B\",\"C\",\"D\"],\"answer\":0,\"hints\":[\"…\"],\"explanation\":\"…\",\"conceptIds\":[\"cpt-001\"],\"difficulty\":\"easy\"}}, …]}；steps 建议 8 项（6–12 项可接受）。")
	return out.String()
}

type modelLessonStep struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Say        string            `json:"say"`
	Source     string            `json:"source,omitempty"`
	Goal       int               `json:"goal,omitempty"`
	ConceptIDs []string          `json:"conceptIds,omitempty"`
	Ops        []json.RawMessage `json:"ops,omitempty"`
	Check      *modelCheckBody   `json:"check,omitempty"`
}

type modelCheckBody struct {
	ID          string   `json:"id,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	Type        string   `json:"type,omitempty"`
	Prompt      string   `json:"prompt,omitempty"`
	Question    string   `json:"question,omitempty"`
	Options     []string `json:"options,omitempty"`
	Answer      any      `json:"answer,omitempty"`
	Tolerance   float64  `json:"tolerance,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Rubric      []string `json:"rubric,omitempty"`
	Difficulty  any      `json:"difficulty,omitempty"`
	Hints       []string `json:"hints,omitempty"`
	Explanation string   `json:"explanation,omitempty"`
	ConceptIDs  []string `json:"conceptIds,omitempty"`
}

func decodeModelSteps(raw json.RawMessage) ([]lesson.Step, error) {
	var wire struct {
		Steps []modelLessonStep `json:"steps"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	steps := make([]lesson.Step, 0, len(wire.Steps))
	for index, item := range wire.Steps {
		ops, checkOp := splitBoardOps(item.Ops)
		step := lesson.Step{
			ID:    firstNonEmpty(strings.TrimSpace(item.ID), fmt.Sprintf("step-%d", index+1)),
			Title: item.Title, Say: item.Say, Source: item.Source, Goal: item.Goal,
			ConceptIDs: item.ConceptIDs, Ops: ops,
		}
		if len(step.Ops) == 0 {
			step.Ops = []lesson.Op{{Type: "p", Text: step.Say}}
		}
		// A malformed figure must not invalidate the entire lesson. Keep the
		// rest of the board and leave a caption-preserving placeholder where
		// the figure would have appeared, matching DSH's MissingFigure.
		step.Ops = normalizeBoardOps(step.Ops)
		checkItem := item.Check
		if checkItem == nil && checkOp != nil {
			checkItem = checkOp
		}
		if checkItem != nil {
			check := &lesson.Check{
				ID:      firstNonEmpty(strings.TrimSpace(checkItem.ID), fmt.Sprintf("check-%d", index+1)),
				Kind:    normalizeCheckKind(checkItem.Kind, checkItem.Type),
				Prompt:  firstNonEmpty(checkItem.Prompt, checkItem.Question),
				Options: checkItem.Options, Answer: checkItem.Answer, Tolerance: checkItem.Tolerance,
				Unit: checkItem.Unit, Rubric: checkItem.Rubric, Difficulty: normalizeDifficulty(checkItem.Difficulty),
				Hints: checkItem.Hints, Explanation: checkItem.Explanation, ConceptIDs: checkItem.ConceptIDs,
			}
			// If the model omitted the kind but the shape is unambiguous, infer it.
			if check.Kind == "" {
				switch {
				case len(check.Options) >= 2:
					check.Kind = "choice"
				case len(check.Rubric) > 0:
					check.Kind = "short"
				default:
					check.Kind = "blank"
				}
			}
			if check.Kind == "choice" || check.Kind == "multi" {
				check.Answer = lesson.ResolveOptionAnswer(check.Answer, check.Options, nil, check.Kind == "multi")
			}
			if check.Kind == "number" {
				if textAnswer, ok := check.Answer.(string); ok {
					if f, err := strconv.ParseFloat(strings.TrimSpace(textAnswer), 64); err == nil {
						check.Answer = f
					}
				}
			}
			if check.Prompt == "" {
				check.Prompt = step.Title
			}
			step.Check = check
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// splitBoardOps decodes raw ops while promoting a model-written check op
// ({"t":"check",...}) into the step-level check slot. Real models occasionally
// emit checks inside ops despite the prompt; keeping them there would downgrade
// the check to a stray note and lose the answer key.
func splitBoardOps(rawOps []json.RawMessage) ([]lesson.Op, *modelCheckBody) {
	ops := make([]lesson.Op, 0, len(rawOps))
	var check *modelCheckBody
	for _, raw := range rawOps {
		var probe struct {
			T    string `json:"t"`
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &probe)
		kind := strings.ToLower(strings.TrimSpace(firstNonEmpty(probe.T, probe.Type)))
		if kind == "check" {
			if check == nil {
				var body modelCheckBody
				if err := json.Unmarshal(raw, &body); err == nil {
					check = &body
				}
			}
			continue
		}
		var op lesson.Op
		if err := json.Unmarshal(raw, &op); err != nil {
			continue
		}
		ops = append(ops, op)
	}
	return ops, check
}

func normalizeCheckKind(kind, fallback string) string {
	value := strings.ToLower(strings.TrimSpace(kind))
	if value == "" {
		value = strings.ToLower(strings.TrimSpace(fallback))
	}
	switch value {
	case "choice", "single_choice", "single", "选择题":
		return "choice"
	case "multi", "multiple_select", "multi_choice", "multiple_choice", "mcq", "多选题", "多选":
		return "multi"
	case "blank", "fill_blank", "fill-in-blank", "fill", "填空":
		return "blank"
	case "number", "numeric", "计算", "数字":
		return "number"
	case "short", "short_answer", "简答":
		return "short"
	case "work", "worked", "process", "steps", "解题", "过程题":
		return "work"
	default:
		return value
	}
}

func normalizeDifficulty(value any) int {
	switch typed := value.(type) {
	case float64:
		return clampDifficultyInt(int(typed))
	case int:
		return clampDifficultyInt(typed)
	case string:
		textValue := strings.ToLower(strings.TrimSpace(typed))
		if parsed, err := strconv.Atoi(textValue); err == nil {
			return clampDifficultyInt(parsed)
		}
		switch textValue {
		case "easy", "简单", "入门", "低":
			return 1
		case "medium", "中等", "适中", "基础":
			return 2
		case "hard", "困难", "较难", "难":
			return 3
		default:
			return 1
		}
	default:
		return 1
	}
}

func clampDifficultyInt(value int) int {
	if value < 1 {
		return 1
	}
	if value > 5 {
		return 5
	}
	return value
}

// ValidateModelLesson decodes raw model output into a complete lesson without
// requiring a stored course. It shares the exact decode/validation path used by
// generateLesson so offline and live checks reject or accept the same replies.
func ValidateModelLesson(title string, raw json.RawMessage) (lesson.Lesson, error) {
	steps, err := decodeModelSteps(raw)
	if err != nil {
		return lesson.Lesson{}, err
	}
	if len(steps) < 8 || len(steps) > 16 {
		return lesson.Lesson{}, fmt.Errorf("the board lesson must contain 8 to 16 teaching steps (got %d)", len(steps))
	}
	value := lesson.Lesson{Title: title, Language: "zh-CN", Steps: steps}
	if err := value.Normalize(); err != nil {
		return lesson.Lesson{}, err
	}
	checks, rich := 0, 0
	for _, step := range value.Steps {
		if len(step.Ops) == 0 {
			return lesson.Lesson{}, fmt.Errorf("step %q needs at least one board operation", step.ID)
		}
		if step.Check != nil {
			checks++
			if step.Check.Kind == "work" || step.Check.Kind == "short" {
				rich++
			}
		}
	}
	if checks < 3 {
		return lesson.Lesson{}, errors.New("the lesson must include at least three checks")
	}
	if rich == 0 {
		return lesson.Lesson{}, errors.New("the lesson needs a reasoning or short-answer check")
	}
	return value, nil
}

func optionIndexForAnswer(answer string, options []string) int {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return -1
	}
	for index, option := range options {
		if strings.TrimSpace(option) == answer {
			return index
		}
	}
	normalized := strings.ToUpper(strings.TrimSpace(answer))
	for index := range options {
		if normalized == string(rune('A'+index)) || normalized == string(rune('a'+index)) || normalized == strconv.Itoa(index) {
			return index
		}
	}
	return -1
}

func constructLesson(value course.Course, unit course.Unit, lecture course.Lecture, outline course.OutlineLesson, raw json.RawMessage) (lesson.Lesson, error) {
	steps, err := decodeModelSteps(raw)
	if err != nil {
		return lesson.Lesson{}, err
	}
	if len(steps) < 8 || len(steps) > 16 {
		return lesson.Lesson{}, fmt.Errorf("the board lesson must contain 8 to 16 teaching steps (got %d)", len(steps))
	}
	valueLesson := lesson.Lesson{
		Title: outline.Title, CourseID: value.ID, UnitID: unit.ID, LectureID: lecture.ID, OutlineLessonID: outline.ID,
		CourseTitle: value.Title, UnitTitle: unit.Title, Summary: outline.Summary, Language: "zh-CN",
		Level: value.Level, Kind: outline.Kind, Depth: outline.Depth, EstimatedMinutes: minutesForLesson(lessonView{OutlineLesson: outline}),
		Objectives: outline.Objectives, Steps: steps,
	}
	for _, concept := range outline.Concepts {
		valueLesson.Concepts = append(valueLesson.Concepts, lesson.Concept{ID: concept.ID, Label: concept.Label})
	}
	if valueLesson.Depth == "" {
		valueLesson.Depth = "intuition"
	}
	if err := valueLesson.Normalize(); err != nil {
		return lesson.Lesson{}, err
	}
	// Lesson normalization does not accept a check without hints; validate a small structure contract before saving.
	checks := 0
	richChecks := 0
	for _, step := range valueLesson.Steps {
		if len(step.Ops) == 0 {
			return lesson.Lesson{}, fmt.Errorf("step %q needs at least one board operation", step.ID)
		}
		if step.Check != nil {
			checks++
			if step.Check.Kind == "work" || step.Check.Kind == "short" {
				richChecks++
			}
		}
	}
	if checks < 3 {
		return lesson.Lesson{}, errors.New("the lesson must include at least three checks")
	}
	if richChecks == 0 {
		return lesson.Lesson{}, errors.New("the lesson needs a reasoning or short-answer check")
	}
	return valueLesson, nil
}

// boardPromptReference is the shared board contract used by lesson, assist,
// aside and short prompts. It mirrors DSH's BOARD_SPEC so every generation
// path can produce the same visual, interactive whiteboard.
func boardPromptReference(context string) string {
	return "\n板书规范（" + context + "）：\n" +
		"- 白板模拟老师在黑板上边讲边写：先填满左栏，再用 {\"t\":\"col\"} 转到右栏，两栏都满后用 {\"t\":\"page\",\"title\":\"…\"} 另起一页；每页约 8–12 个 op，不要无谓堆文字。\n" +
		"- 白板只写值得停留的标题、关键短语、公式、图和例题；先直觉、再形式化、再完整例子。\n" +
		"- 所有 op 统一使用 t 字段（不是 type）：title/h/p/note/math/list/table/code/svg/chart/plot/anim/mark/col/page。\n" +
		"- p 写 1–3 行短句，支持行内 $…$、**粗体**、==高亮==；h/title 是短标题；note 带 tone=key|tip|warn|example；list 用 items，可按需 ordered。\n" +
		"- math：{\"t\":\"math\",\"tex\":\"…\"} 是一条 KaTeX 公式；可加 text 用纯 Unicode 读法说明（如 θ(t)=θ₀·cos(ωt+φ)）。\n" +
		"- code：{\"t\":\"code\",\"lang\":\"python\",\"code\":\"…\"}；表格用 head + rows，单元格与标题中同样使用行内 $…$。\n" +
		"- mark：{\"t\":\"mark\",\"ref\":\"<前面某个 op 的 id>\",\"style\":\"underline|circle|box\"}，在已有内容上做圈画，只能引用前面的 op。\n" +
		"- svg：完整闭合 XML，必须含 xmlns 和 viewBox（不超过 640×420，常用 520×320），线宽 2–3、字号 14–18；仅用 line/polyline/polygon/circle/rect/ellipse/path/text/tspan/g，颜色只用 #2b2b2b、#2f6fde、#d64545、#2f9e6e、#e08a1e、#7a4fd6；文字用普通 Unicode（ω₀、x²、√2），严禁脚本、外链、image、foreignObject。\n" +
		"- chart：{\"t\":\"chart\",\"kind\":\"line|bar|scatter|pie|area\",\"title\":\"…\",\"xLabel\":\"…\",\"yLabel\":\"…\",\"series\":[{\"name\":\"…\",\"points\":[[x,y]…]}]} 或 data:[{label,value}]；用于真实测量/计数数据，数字必须准确。\n" +
		"- plot：{\"t\":\"plot\",\"fns\":[{\"y\":\"x^2\"}],\"x\":[-3,3],\"y\":[-1,9],\"params\":[{\"name\":\"a\",\"value\":1,\"min\":-2,\"max\":2,\"step\":0.1,\"label\":\"…\"}]}；参数最多 4 个且带滑块；支持 points/lines/shade/tangents/equal；可用 sin/cos/tan/asin/acos/atan/exp/ln/log10/sqrt/abs/min/max/floor/ceil/round/pow/if/piecewise 和常数 pi、e；函数调用必须带括号，如 sin(2*x)，变量名只能用 x 或参数名。\n" +
		"- anim：{\"t\":\"anim\",\"html\":\"<!doctype html>…自包含 HTML/JS 动画…\",\"height\":300,\"caption\":\"…\",\"poster\":\"<svg…>\"}；只在“动起来”是重点时用（轨道、波、排序），不超过 8 KB、无网络资源、自动循环播放；poster 为可选静态 SVG 帧。\n" +
		"- 每张图后配 caption；图要一眼看懂，不要把公式说明塞进 svg 文字（那里不能渲染 LaTeX）。\n" +
		"- 几何、向量、矩阵变换、函数、概率必须主动画图；每讲至少 2–3 步含 svg/chart/plot，至少一张图要带可操作参数（plot params）或动态动画。\n" +
		"- 差错兜底：坏图不要阻塞整讲，系统会把无法渲染的图保留为带 caption 的占位并继续讲解。\n"
}
