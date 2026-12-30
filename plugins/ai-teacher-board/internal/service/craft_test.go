package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/practice"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

type craftTestHost struct {
	t       *testing.T
	calls   *[]chatHostCall
	replies []string
	errs    []error
}

func (h *craftTestHost) install(service *Service) {
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		encoded, err := json.Marshal(request.Params)
		if err != nil {
			h.t.Fatalf("encode host params: %v", err)
		}
		*h.calls = append(*h.calls, chatHostCall{Capability: request.Capability, Method: request.Method, Params: encoded})
		index := len(*h.calls) - 1
		if index < len(h.errs) && h.errs[index] != nil {
			return nil, h.errs[index]
		}
		if index >= len(h.replies) {
			h.t.Fatalf("unexpected model call %d", index)
		}
		if index < len(h.errs) && h.errs[index] != nil {
			return nil, h.errs[index]
		}
		data, err := json.Marshal(map[string]any{"text": h.replies[index], "model": "test-model", "streamed": true})
		if err != nil {
			h.t.Fatal(err)
		}
		return data, nil
	}
}

func decodeHostParams[T any](t *testing.T, call chatHostCall) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(call.Params, &value); err != nil {
		t.Fatalf("decode model params: %v", err)
	}
	return value
}

const testQuestionsJSON = `{"questions":[{"prompt":"你学习线性代数最主要的用途是什么？","topic":"purpose","multi":false,"options":[{"label":"机器学习","detail":"想读通矩阵分解与优化"},{"label":"考试","detail":"想系统复习计算与证明"}]},{"prompt":"你目前对特征值了解多少？","topic":"level","multi":false,"options":[{"label":"完全没学过","detail":"只知道矩阵乘法"},{"label":"见过公式","detail":"不会解释几何意义"}]},{"prompt":"你希望怎样学？","topic":"style","multi":true,"options":[{"label":"按几何直觉学","detail":"先看图再推公式"},{"label":"按例题学","detail":"先做再总结"}]}]}`

const testBlueprintJSON = `{"title":"线性代数：从正交投影到特征值与 SVD","subtitle":"把几何直觉与矩阵计算连起来","emoji":"🧮","summary":"从学习者的机器学习目标出发，先建立向量与投影直觉，再理解正交变换和谱分解。","level":"intermediate","units":[{"title":"向量空间与正交投影","summary":"从几何角度理解向量组合与投影。","objectives":["解释正交投影的几何含义"],"lectures":[{"title":"从向量到子空间","summary":"先建立直觉","lessons":[{"title":"内积与正交投影","summary":"从影子理解正交分解。","objectives":["会算投影系数并解释方程"],"concepts":["内积","正交投影"],"estMinutes":18,"depth":"intuition"},{"title":"Gram–Schmidt 正交化","summary":"用投影把向量基底变成正交基底。","objectives":["能完成三步正交化"],"concepts":["正交基","正交投影"],"estMinutes":20,"depth":"derivation"}]}]},{"title":"特征值、对角化与 SVD","summary":"连接矩阵对角化与数据压缩。","objectives":["解释特征向量的不变性"],"lectures":[{"title":"谱分解与应用","lessons":[{"title":"特征值与特征向量","summary":"理解方向不变的向量。","objectives":["求 2×2 矩阵特征值"],"concepts":["特征值","特征向量"],"estMinutes":22,"depth":"definition"}]}]}],"projects":[{"title":"用 SVD 压缩一张图片","kind":"code","brief":"用矩阵低秩近似压缩图片并比较误差与大小。","skills":["SVD","低秩近似"],"unitIndex":1,"milestones":[{"title":"构造矩阵","detail":"载入灰度图"},{"title":"分解与比较","detail":"比较不同秩"},{"title":"解释误差","detail":"说明 Frobenius 范数"}],"rubric":[{"criterion":"分解正确","points":40,"detail":"正确计算截断 SVD"},{"criterion":"误差分析","points":35,"detail":"有定量指标"},{"criterion":"表达清晰","points":25,"detail":"有图表与总结"}]}]}`

const testLessonJSON = `{"steps":[{"id":"step-1","title":"问题导入","say":"如果把一个对象投影到平面上，影子比原来的对象短了还是长了？","ops":[{"type":"title","text":"投影到底在做什么"},{"type":"p","text":"测量投影后长度变化 $\\|Pv\\| \\le \\|v\\|$"}],"conceptIds":["cpt-001"]},{"id":"step-2","title":"几何直觉","say":"先看平面上一条和基向量平行、另一条与它垂直的分解。","ops":[{"type":"p","text":"把向量拆成沿直线与垂直直线的分量"},{"type":"note","text":"投影保留在子空间中的那一部分"}],"conceptIds":["cpt-002"]},{"id":"step-3","title":"给出定义","say":"投影系数就是内积除以基向量自己的内积。","ops":[{"type":"math","tex":"P_u(v)=\\frac{\\langle v,u\\rangle}{\\langle u,u\\rangle}u","text":"投影公式"}],"conceptIds":["cpt-002"]},{"id":"step-4","title":"算一道例题","say":"取 v=(3,4)，u=(1,0)，内积是 3，所以投影是 (3,0)。","ops":[{"type":"p","text":"$u=(1,0)$，$v=(3,4)$，$P_u(v)=(3,0)$"},{"type":"list","items":["先算内积 $3$","再除以 $u$ 与自身的内积 $1$"]}],"conceptIds":["cpt-002"]},{"id":"step-5","title":"检查你的理解","say":"换一个方向，做同一条公式会不会得到不同答案？","ops":[{"type":"p","text":"先独立计算，再提交你的判断。"}],"check":{"kind":"choice","prompt":"$v=(3,4)$ 在 $u=(1,0)$ 上的正交投影是什么？","options":["$(3,0)$","$(0,4)$","$(3,4)$","$(1,0)$"],"answer":0,"hints":["代入投影公式计算内积"],"explanation":"内积为 3，投影为 3u=(3,0)。","conceptIds":["cpt-002"],"difficulty":1},"conceptIds":["cpt-002"]},{"id":"step-6","title":"推广到多维","say":"Gram–Schmidt 每次挖掉已经选好的方向。","ops":[{"type":"p","text":"减去在新正交方向上的投影，剩下的是垂直分量。"}],"check":{"kind":"number","prompt":"若 $u=(2,0)$，它自身的平方长度是多少？","answer":4,"hints":["把坐标平方相加"],"explanation":"$2^2+0^2=4$。","conceptIds":["cpt-002"],"difficulty":1},"conceptIds":["cpt-002"]},{"id":"step-7","title":"常见误区","say":"投影不等于把坐标分量都乘零。","ops":[{"type":"note","text":"投影保持沿子空间的方向，而不是把某些坐标粗暴删掉。"}],"conceptIds":["cpt-002"]},{"id":"step-8","title":"写过程并总结","say":"请写出计算投影的步骤，并说明每个符号的意义。","ops":[{"type":"p","text":"本题用简答评价过程与解释。"}],"check":{"kind":"work","prompt":"说明求任意向量在直线 $u$ 上正交投影的两个步骤，并解释为什么分母不能为零。","answer":"先算内积并除以 u 与自身的内积，再乘 u；u 非零时分母才非零。","hints":["先写出系数","再说明分母"],"rubric":["写出投影系数的内积之比","说明非零基向量的条件","用沿 u 与垂直分量解释"],"explanation":"投影系数为内积之比，乘回 u 便得到投影。","conceptIds":["cpt-002"],"difficulty":2},"conceptIds":["cpt-002"]},{"id":"step-9","title":"收尾","say":"下一步我们会用同样的几何眼光看正交基。","ops":[{"type":"note","text":"记住：先投影，再减去投影。"}],"conceptIds":["cpt-002"]}]}`

const testPracticeJSON = `{"items":[{"kind":"choice","prompt":"关于内积 $(u,v)$ 的几何意义，哪一项最准确？","options":["它度量 v 在 u 方向上的投影系数乘以 u 的长度的平方","它只与坐标下标有关，与角度无关","非零向量与自身内积一定为零","内积对所有向量都是负数"],"answer":0,"hints":["想想夹角与余弦"],"explanation":"内积反映方向夹角与投影；自内积为正。","difficulty":1,"conceptIds":["cpt-001"]},{"kind":"number","prompt":"$v=(3,4)$ 在 $u=(1,0)$ 上的正交投影的第一个坐标是多少？","answer":3,"tolerance":0.001,"hints":["使用投影公式"],"explanation":"投影为 (3,0)。","difficulty":1,"conceptIds":["cpt-001"]},{"kind":"blank","prompt":"若 $u$ 与 $v$ 正交，则它们的内积为多少？","answer":["0","zero"],"hints":["90°的余弦"],"explanation":"正交向量内积为零。","difficulty":1,"conceptIds":["cpt-001"]},{"kind":"short","prompt":"为什么正交投影可以看作一种最佳近似？","answer":"在所有沿 u 的向量中，正交投影与 v 的差向量和 u 垂直。","hints":["平方误差怎样最小"],"rubric":["指出误差向量与子空间正交","联系最小二乘或最佳近似"],"explanation":"正交投影最小化误差的平方长度。","difficulty":2,"conceptIds":["cpt-001"]},{"kind":"work","prompt":"计算 $v=(2,1)$ 在 $u=(1,1)$ 上的投影，并写出完整过程。","answer":"系数为 <v,u>/<u,u>=3/2，投影为 (3/2,3/2)。","hints":["先算两个内积"],"rubric":["求出系数","乘回 u","化简结果"],"explanation":"系数 3/2，投影向量 (3/2,3/2)。","difficulty":2,"conceptIds":["cpt-001"]}]}`

const testCardsJSON = `{"cards":[{"front":"正交投影的系数如何计算？","back":"用 v 与 u 的内积除以 u 与自身的内积。","conceptIds":["cpt-001"]},{"front":"$v=(3,4)$ 在 $u=(1,0)$ 上的投影是什么？","back":"$(3,0)$，因为内积为 3。","conceptIds":["cpt-001"]}]}`

const testSheetJSON = `{"title":"向量与投影速查表","sections":[{"heading":"核心公式","items":["投影系数 $\\frac{\\langle v,u\\rangle}{\\langle u,u\\rangle}$","正交条件 $\\langle u,v\\rangle=0$"]},{"heading":"易错点","items":["分母是 u 与自身的内积","投影后方向与 u 平行"]}]}`

func callRawJSON(t *testing.T, service *Service, method string, params any) []byte {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Handle(context.Background(), method, raw)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func callOK(t *testing.T, service *Service, method string, params any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Handle(context.Background(), method, raw)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCraftIntakeBlueprintLessonPracticeAndAdaptiveFlow(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{
		testQuestionsJSON, testBlueprintJSON, testLessonJSON,
		testPracticeJSON, testCardsJSON, testSheetJSON, testBlueprintJSON,
	}}
	host.install(service)

	// 1. Intake first checks the learning goal and produces targeted choices.
	startRaw := callRawJSON(t, service, "teacher.craft_start", map[string]any{"goal": "帮我学习线性代数的课程", "mode": "course", "idempotencyKey": "la-intake-1"})
	var started struct {
		Course    map[string]any   `json:"course"`
		Questions []map[string]any `json:"questions"`
	}
	if err := json.Unmarshal(startRaw, &started); err != nil {
		t.Fatal(err)
	}
	if started.Course["id"] == "" || len(started.Questions) != 3 {
		t.Fatalf("intake did not produce targeted questions: %s", startRaw)
	}
	courseID := started.Course["id"].(string)
	q := decodeHostParams[struct {
		System   string `json:"system"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[0])
	if len(q.Messages) != 2 || q.Messages[0].Role != "system" || q.Messages[1].Role != "user" || !strings.Contains(q.Messages[1].Content, "线性代数") || !strings.Contains(q.Messages[0].Content, "只返回合法 JSON") {
		t.Fatalf("weak intake request: %+v", q)
	}
	if (*calls)[0].Capability != "agent" || (*calls)[0].Method != "chat" || strings.Contains(string((*calls)[0].Params), "maxOutputTokens") || strings.Contains(string((*calls)[0].Params), "reasoningEffort") {
		t.Fatalf("intake did not use unconstrained agent.chat: %s", (*calls)[0].Params)
	}
	// Repeat start with same key must reuse the draft instead of charging another intake question call.
	callOK(t, service, "teacher.craft_start", map[string]any{"goal": "帮我学习线性代数的课程", "mode": "course", "idempotencyKey": "la-intake-1"})
	if len(*calls) != 1 {
		t.Fatalf("idempotent intake called model again: %d", len(*calls))
	}

	// 2. Blueprint gets the actual chosen options, a large budget, and a strict schema.
	var options []any
	for _, question := range started.Questions {
		for _, option := range question["options"].([]any) {
			options = append(options, option.(map[string]any)["id"])
			break
		}
	}
	answers := map[string]any{
		"q1": map[string]any{"choice": []any{options[0]}},
		"q2": map[string]any{"choice": []any{options[1]}},
		"q3": map[string]any{"choice": []any{options[2]}, "other": "最好结合代码"},
	}
	bp := callOK(t, service, "teacher.craft_blueprint", map[string]any{"courseId": courseID, "answers": answers, "size": "standard", "timeline": "balanced", "weeklyMinutes": 180})
	if bp["ok"] != true {
		t.Fatalf("blueprint failed: %#v", bp)
	}
	bpPrompt := decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[1])
	if (*calls)[1].Capability != "agent" || (*calls)[1].Method != "chat" || strings.Contains(string((*calls)[1].Params), "reasoningEffort") {
		t.Fatalf("blueprint did not use unconstrained agent.chat: %s", (*calls)[1].Params)
	}
	if !strings.Contains(bpPrompt.Messages[1].Content, "最好结合代码") || !strings.Contains(bpPrompt.Messages[1].Content, "机器学习") || !strings.Contains(bpPrompt.Messages[1].Content, "1 个贴合") || !strings.Contains(bpPrompt.Messages[1].Content, "rubric") {
		t.Fatalf("blueprint prompt ignored interview: %s", bpPrompt.Messages[1].Content)
	}
	courseViewRaw := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if courseViewRaw.Status != "blueprint" || courseViewRaw.TotalLessons != 3 || len(courseViewRaw.Projects) != 1 || courseViewRaw.NextLessonTitle != "" {
		t.Fatalf("unexpected draft blueprint: %#v", courseViewRaw)
	}
	if courseViewRaw.Projects[0].UnitTitle == "" || len(courseViewRaw.Projects[0].Milestones) != 3 || len(courseViewRaw.Projects[0].Rubric) != 3 {
		t.Fatalf("project detail missing: %#v", courseViewRaw.Projects[0])
	}

	// 3. A confirmed blueprint remains outline-only until the learner opens a lesson.
	confirmed := confirmTestCourse(t, service, courseViewRaw)
	if confirmed.Status != "ready" || confirmed.NextLessonTitle != "内积与正交投影" || confirmed.NextLessonReady {
		t.Fatalf("confirmed course not ready for on-demand prep: %#v", confirmed)
	}
	if len(*calls) != 2 {
		t.Fatalf("confirm should not generate lessons: calls=%d", len(*calls))
	}
	firstOutline := confirmed.Units[0].Lectures[0].Lessons[0]

	// 4. Lesson generation gets the whole learning context and streams strict content.
	lessonRaw := callRawJSON(t, service, "teacher.lesson_generate", map[string]any{"courseId": courseID, "outlineLessonId": firstOutline.ID, "idempotencyKey": "lesson-1"})
	var generated map[string]any
	if err := json.Unmarshal(lessonRaw, &generated); err != nil {
		t.Fatal(err)
	}
	if generated["ok"] != nil || generated["id"] == "" {
		t.Fatalf("lesson generation did not return a lesson: %s", lessonRaw)
	}
	lessonID := generated["id"].(string)
	lessonPrompt := decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[2])
	if (*calls)[2].Capability != "agent" || (*calls)[2].Method != "chat" || !strings.Contains(lessonPrompt.Messages[1].Content, "访谈") || !strings.Contains(lessonPrompt.Messages[1].Content, "Gram–Schmidt") || !strings.Contains(lessonPrompt.Messages[1].Content, "8 个教学步骤") {
		t.Fatalf("lesson prompt missing adaptive context: %s", lessonPrompt.Messages[1].Content)
	}
	callOK(t, service, "teacher.lesson_generate", map[string]any{"courseId": courseID, "outlineLessonId": firstOutline.ID, "idempotencyKey": "lesson-1"})
	if len(*calls) != 3 {
		t.Fatalf("idempotent lesson generation called model again: %d", len(*calls))
	}
	afterLesson := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if afterLesson.NextLessonID != lessonID || !afterLesson.NextLessonReady {
		t.Fatalf("lesson not attached: %#v", afterLesson)
	}
	if _, err := service.Handle(context.Background(), "teacher.session_start", json.RawMessage(`{"lessonId":"`+lessonID+`"}`)); err != nil {
		t.Fatalf("generated lesson can't start: %v", err)
	}

	// 5. Practice is scoped to one concept; two calls for a concept drill do not duplicate model output.
	conceptID := firstOutline.Concepts[0].ID
	label := firstOutline.Concepts[0].Label
	practiceRaw := callRawJSON(t, service, "teacher.practice_generate", map[string]any{"courseId": courseID, "lessonId": lessonID, "mode": "drill", "focus": label, "conceptIds": []string{conceptID}, "count": 5, "idempotencyKey": "drill-1"})
	var practiceRes map[string]any
	_ = json.Unmarshal(practiceRaw, &practiceRes)
	setID, ok := practiceRes["id"].(string)
	if !ok {
		t.Fatalf("practice generation failed: %s", practiceRaw)
	}
	items := practiceRes["items"].([]any)
	if len(items) != 5 {
		t.Fatalf("practice items = %d", len(items))
	}
	if _, leaked := items[0].(map[string]any)["answer"]; leaked {
		t.Fatalf("public practice leaked answer: %#v", items[0])
	}
	promptParams := decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[3])
	if !strings.Contains(promptParams.Messages[1].Content, "只练一个知识点") || !strings.Contains(promptParams.Messages[1].Content, label) || (*calls)[3].Capability != "agent" || (*calls)[3].Method != "chat" {
		t.Fatalf("practice prompt = %s", promptParams.Messages[1].Content)
	}
	againRaw := callRawJSON(t, service, "teacher.practice_generate", map[string]any{"courseId": courseID, "lessonId": lessonID, "mode": "drill", "focus": label, "conceptIds": []string{conceptID}, "count": 5, "idempotencyKey": "drill-1"})
	if !strings.Contains(string(againRaw), setID) {
		t.Fatalf("idempotent practice failed: %s", againRaw)
	}
	if len(*calls) != 4 {
		t.Fatalf("idempotent practice called model again: %d", len(*calls))
	}
	graded := callValue[struct {
		Attempt struct {
			Correct bool `json:"correct"`
		} `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{"setId": setID, "itemId": items[0].(map[string]any)["id"], "answer": 0, "answerKey": "ans-1", "confidence": "sure"})
	if !graded.Attempt.Correct {
		t.Fatalf("graded practice answer not correct: %#v", graded)
	}

	// 6. Unit flashcard generation is durable and public; repeat must be a no-op.
	cardsRaw := callRawJSON(t, service, "teacher.flashcard_generate", map[string]any{"courseId": courseID, "unitId": confirmed.Units[0].ID, "count": 20, "idempotencyKey": "deck-1"})
	var cardsRes map[string]any
	_ = json.Unmarshal(cardsRaw, &cardsRes)
	if cardsRes["count"].(float64) != 2 {
		t.Fatalf("flashcard count = %s", cardsRaw)
	}
	againCards := callRawJSON(t, service, "teacher.flashcard_generate", map[string]any{"courseId": courseID, "unitId": confirmed.Units[0].ID, "count": 20, "idempotencyKey": "deck-1"})
	if !strings.Contains(string(againCards), "cards") {
		t.Fatalf("idempotent flashcards failed: %s", againCards)
	}
	if len(*calls) != 5 {
		t.Fatalf("idempotent flashcards called model again: %d", len(*calls))
	}

	// 7. Cheat sheet is saved on the unit and exposed by course_get.
	sheetRaw := callRawJSON(t, service, "teacher.sheet_create", map[string]any{"courseId": courseID, "unitId": confirmed.Units[0].ID})
	var sheetRes map[string]any
	_ = json.Unmarshal(sheetRaw, &sheetRes)
	if sheetRes["ok"] != true {
		t.Fatalf("sheet creation failed: %s", sheetRaw)
	}
	withSheet := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if len(withSheet.Sheets) != 1 || len(withSheet.Sheets[0].Sections) != 2 {
		t.Fatalf("sheet not persisted: %#v", withSheet.Sheets)
	}

	// 8. Revision is preview -> apply and never silently overwrites.
	revised := callOK(t, service, "teacher.blueprint_revise", map[string]any{"courseId": courseID, "instruction": "加强基础并减少推导"})
	if revised["ok"] != true {
		t.Fatalf("revision proposal failed: %#v", revised)
	}
	if len(*calls) != 7 {
		t.Fatalf("revision model call count = %d", len(*calls))
	}
	var reviseReq struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	reviseReq = decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[6])
	if (*calls)[6].Capability != "agent" || (*calls)[6].Method != "chat" || !strings.Contains(reviseReq.Messages[1].Content, "加强基础并减少推导") || !strings.Contains(reviseReq.Messages[1].Content, "现有课程标题") {
		t.Fatalf("revision prompt did not carry current blueprint and instruction: %#v", reviseReq)
	}
	preApply := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if preApply.Status != "ready" || preApply.TotalLessons != 3 {
		t.Fatalf("revision preview mutated live course: %#v", preApply)
	}
	apply := callOK(t, service, "teacher.blueprint_apply", map[string]any{"courseId": courseID})
	if apply["ok"] != true {
		t.Fatalf("apply revision failed: %#v", apply)
	}
	revisedView := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if revisedView.Status != "blueprint" || revisedView.NextLessonTitle != "" || revisedView.Units[0].Lectures[0].Lessons[0].LessonID != "" {
		t.Fatalf("revision result wrong: %#v", revisedView)
	}
	// The historical lesson remains directly available after the outline change.
	if _, err := service.Handle(context.Background(), "teacher.lesson_get", json.RawMessage(`{"lessonId":"`+lessonID+`"}`)); err != nil {
		t.Fatalf("old lesson lost after revision: %v", err)
	}
}

func confirmTestCourse(t *testing.T, service *Service, view courseView) courseView {
	t.Helper()
	units := make([]map[string]any, 0, len(view.Units))
	for _, unit := range view.Units {
		lectures := make([]map[string]any, 0, len(unit.Lectures))
		for _, lecture := range unit.Lectures {
			lessons := make([]map[string]any, 0, len(lecture.Lessons))
			for _, item := range lecture.Lessons {
				lessons = append(lessons, map[string]any{
					"id": item.ID, "title": item.Title, "summary": item.Summary, "objectives": item.Objectives,
					"concepts": item.Concepts, "estimatedMinutes": item.EstimatedMinutes, "depth": item.Depth, "kind": item.Kind,
				})
			}
			lectures = append(lectures, map[string]any{"id": lecture.ID, "title": lecture.Title, "summary": lecture.Summary, "lessons": lessons})
		}
		units = append(units, map[string]any{"id": unit.ID, "title": unit.Title, "summary": unit.Summary, "objectives": unit.Objectives, "lectures": lectures})
	}
	projects := make([]map[string]any, 0, len(view.Projects))
	for _, project := range view.Projects {
		projects = append(projects, map[string]any{
			"id": project.ID, "title": project.Title, "kind": project.Kind, "brief": project.Brief, "skills": project.Skills,
			"milestones": project.Milestones, "rubric": project.Rubric, "unitId": project.UnitID,
		})
	}
	course := map[string]any{
		"id": view.ID, "title": view.Title, "subtitle": view.Subtitle, "emoji": view.Emoji, "summary": view.Summary, "goal": view.Goal,
		"language": view.Language, "level": view.Level, "status": "ready", "settings": view.Settings, "units": units, "projects": projects,
		"intake": view.Intake, "materials": view.Materials, "sheets": view.Sheets,
	}
	raw := callRawJSON(t, service, "teacher.course_update", map[string]any{"course": course})
	var confirmed courseView
	if err := json.Unmarshal(raw, &confirmed); err != nil {
		t.Fatal(err)
	}
	return confirmed
}

func TestGenerateJSONRepairsOnceAndSurfacesInvalidOutput(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{`这不是 JSON`, `{"questions":[{"prompt":"你现在的数学基础如何？","topic":"level","multi":false,"options":[{"label":"零基础","detail":"从直觉开始"},{"label":"学过","detail":"想深入"}]}]}`}}
	host.install(service)
	result := callOK(t, service, "teacher.craft_start", map[string]any{"goal": "帮我学习线性代数", "mode": "course"})
	if len(result["questions"].([]any)) != 1 || len(*calls) != 2 {
		t.Fatalf("repair did not fix intake: %#v calls=%d", result, len(*calls))
	}
	second := decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[1])
	if !strings.Contains(second.Messages[1].Content, "<previous_reply>") || !strings.Contains(second.Messages[1].Content, "上一次输出未通过校验") {
		t.Fatalf("repair prompt didn't include previous output/problem: %s", second.Messages[1].Content)
	}

	// A syntactically valid but structurally empty blueprint is invalid and should be returned as a soft failure,
	// never saved over the course. The second response is also invalid, which exhausts the single repair budget.
	service2, _ := newTestService(t)
	calls2 := &[]chatHostCall{}
	host2 := &craftTestHost{t: t, calls: calls2, replies: []string{testQuestionsJSON, `{"title":"空课","units":[]}`, `{"title":"还是空课","units":[]}`}}
	host2.install(service2)
	started := callOK(t, service2, "teacher.craft_start", map[string]any{"goal": "线性代数", "mode": "course"})
	courseID := started["course"].(map[string]any)["id"].(string)
	failed := callOK(t, service2, "teacher.craft_blueprint", map[string]any{"courseId": courseID, "size": "standard"})
	if failed["ok"] != false || !strings.Contains(failed["error"].(string), "unusable blueprint") {
		t.Fatalf("bad blueprint not surfaced: %#v", failed)
	}
	if len(*calls2) != 3 {
		t.Fatalf("expected one repair and no more: %d", len(*calls2))
	}
	after := callValue[courseView](t, service2, "teacher.course_get", map[string]any{"courseId": courseID})
	if after.Status != "intake" || after.TotalLessons != 0 {
		t.Fatalf("invalid blueprint was persisted: %#v", after)
	}

	// Transient model errors are surfaced as a soft failure while the draft remains in storage.
	service3, _ := newTestService(t)
	calls3 := &[]chatHostCall{}
	host3 := &craftTestHost{t: t, calls: calls3, replies: []string{testQuestionsJSON}, errs: []error{errors.New("provider temporarily unavailable")}}
	host3.install(service3)
	failedStart, err := service3.Handle(context.Background(), "teacher.craft_start", json.RawMessage(`{"goal":"线性代数","mode":"course"}`))
	if err != nil {
		t.Fatalf("craft_start returned hard error for model failure: %v", err)
	}
	encodedStart, _ := json.Marshal(failedStart)
	if !strings.Contains(string(encodedStart), "temporarily unavailable") || !strings.Contains(string(encodedStart), `"ok":false`) {
		t.Fatalf("model error swallowed: %s", encodedStart)
	}
}

func TestDecodeModelStepsDowngradesBrokenFigure(t *testing.T) {
	raw := json.RawMessage(`{"steps":[{"title":"几何直觉","say":"先看图示，再听解释。","ops":[{"t":"p","text":"保持这一行"},{"t":"svg","caption":"投影示意","svg":"<svg><script>alert(1)</script></svg>"}]}]}`)
	steps, err := decodeModelSteps(raw)
	if err != nil {
		t.Fatalf("decodeModelSteps: %v", err)
	}
	if len(steps) != 1 || len(steps[0].Ops) != 2 {
		t.Fatalf("unexpected steps: %#v", steps)
	}
	if steps[0].Ops[0].Type != "p" || steps[0].Ops[1].Type != "missing" || steps[0].Ops[1].Of != "svg" || steps[0].Ops[1].Caption != "投影示意" {
		t.Fatalf("broken svg was not downgraded in place: %#v", steps[0].Ops)
	}
}

func TestExtractJSONObjectIgnoresDuplicateCompleteReply(t *testing.T) {
	first := `{"steps":[{"id":"step-1","title":"重复回复","say":"先看第一步。","ops":[{"t":"p","text":"内容"}]}]}`
	repaired, err := extractJSONObject(first + "\n" + first)
	if err != nil {
		t.Fatalf("duplicate reply rejected: %v", err)
	}
	var parsed struct {
		Steps []struct {
			Title string `json:"title"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(repaired, &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Steps) != 1 || parsed.Steps[0].Title != "重复回复" {
		t.Fatalf("unexpected first object: %s", repaired)
	}
	if _, err := extractJSONObject(`{"steps":[{"id":"step-1"`); err == nil {
		t.Fatal("truncated JSON was accepted")
	}
}

func TestDecodeModelStepsPromotesCheckOpsToStepHeight(t *testing.T) {
	raw := json.RawMessage(`{"steps":[{"id":"step-1","title":"随堂检查","say":"请选择正确答案。","ops":[{"t":"p","text":"先把系数分开。"},{"t":"check","kind":"choice","question":"2u+v 的坐标是？","options":["(3,5)","(3,-1)","(5,5)","(5,-1)"],"answer":0,"hints":["先缩放"],"explanation":"2u=(4,2)，再加 v。","conceptIds":["cpt-001"],"difficulty":"easy"},{"t":"check","kind":"number","prompt":"第二分量是多少？","answer":7,"hints":["逐分量相减"],"explanation":"答案是 7。"}]}]}`)
	steps, err := decodeModelSteps(raw)
	if err != nil {
		t.Fatalf("decodeModelSteps: %v", err)
	}
	if len(steps) != 1 {
		t.Fatalf("unexpected steps: %#v", steps)
	}
	// Both check ops were removed from the board and the first promoted.
	for _, op := range steps[0].Ops {
		if op.Type == "check" || op.Type == "note" {
			t.Fatalf("check op leaked into board ops: %#v", steps[0].Ops)
		}
	}
	check := steps[0].Check
	if check == nil {
		t.Fatal("check op was not promoted")
	}
	if check.Kind != "choice" || check.Prompt != "2u+v 的坐标是？" || len(check.Options) != 4 || len(check.Hints) != 1 || check.Difficulty != 1 {
		t.Fatalf("promoted check = %#v", check)
	}
	if answer, ok := check.Answer.(int); !ok || answer != 0 {
		t.Fatalf("choice answer = %#v (%T), want 0", check.Answer, check.Answer)
	}
}

func TestPracticeGenerateMapsModelInventedConceptIDs(t *testing.T) {
	value := courseForPracticeTest()
	request := practiceGenerateRequest{CourseID: value.ID, LessonID: "les-1", Count: 2}
	raw := json.RawMessage(`{"items":[{"kind":"choice","prompt":"2u+v?","options":["a","b","c","d"],"answer":0,"conceptIds":["cpt-linear-combination"]},{"kind":"number","prompt":"第二分量?","answer":7,"conceptIds":["cpt-001"]}]}`)
	set, err := constructPractice(value, request, "练习", []string{"cpt-001", "cpt-002"}, raw)
	if err != nil {
		t.Fatalf("constructPractice rejected invented concept id: %v", err)
	}
	if len(set.Items) != 2 || len(set.Items[0].ConceptIDs) == 0 || set.Items[0].ConceptIDs[0] != "cpt-001" {
		t.Fatalf("invented concept id was not mapped: %#v", set.Items[0].ConceptIDs)
	}
}

func TestPracticeAnswerOnOutlineOnlySetDoesNotFailForeignKey(t *testing.T) {
	service, _ := newTestService(t)
	// Course with one outline lesson that has no persisted lesson yet.
	createdCourse := callValue[courseView](t, service, "teacher.course_create", map[string]any{
		"idempotencyKey": "outline-practice-course",
		"course": map[string]any{
			"title": "大纲练习测试", "goal": "验证未备课时练习可作答", "status": "ready",
			"units": []map[string]any{{"title": "单元一", "lectures": []map[string]any{{"title": "讲一", "lessons": []map[string]any{{"title": "线性组合"}}}}}},
		},
	})
	set := callValue[practice.PublicSet](t, service, "teacher.practice_create", map[string]any{
		"idempotencyKey": "outline-only-practice",
		"practice":       practice.Set{CourseID: createdCourse.ID, LessonID: createdCourse.Units[0].Lectures[0].Lessons[0].ID, Title: "大纲练习", Items: []practice.Item{{ID: "n1", Kind: "number", Prompt: "2+2?", Answer: 4}}},
	})
	// Wrong answer previously failed with FOREIGN KEY constraint failed when
	// writing a mistake for an outline id that is not a lessons row.
	res := callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{"setId": set.ID, "itemId": "n1", "answer": 5, "answerKey": "outline-answer-1", "confidence": "unsure"})
	if res.Attempt.Correct || res.Attempt.NeedsReview {
		t.Fatalf("unexpected grading: %#v", res.Attempt)
	}
	// Safe answer as well.
	right := callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{"setId": set.ID, "itemId": "n1", "answer": 4, "answerKey": "outline-answer-2", "confidence": "sure"})
	if !right.Attempt.Correct {
		t.Fatalf("correct answer not graded: %#v", right.Attempt)
	}
}

func TestPracticeAnswerLinksGeneratedOutlineSetToPersistedLesson(t *testing.T) {
	service, _ := newTestService(t)
	createdCourse := callValue[courseView](t, service, "teacher.course_create", map[string]any{
		"idempotencyKey": "linked-practice-course",
		"course": map[string]any{
			"title": "已备课练习测试", "goal": "验证练习证据归属真实讲次", "status": "ready",
			"units": []map[string]any{{"title": "单元一", "lectures": []map[string]any{{"title": "讲一", "lessons": []map[string]any{{"title": "概率基础"}}}}}},
		},
	})
	courseValue := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": createdCourse.ID})
	outline := courseValue.Units[0].Lectures[0].Lessons[0]
	created := callValue[lesson.Lesson](t, service, "teacher.lesson_create", map[string]any{
		"idempotencyKey": "linked-lesson",
		"lesson":         lesson.Lesson{Title: outline.Title, CourseID: createdCourse.ID, OutlineLessonID: outline.ID, Steps: []lesson.Step{{ID: "s1", Say: "内容", Ops: []lesson.Op{{Type: "p", Text: "内容"}}}}},
	})
	set := callValue[practice.PublicSet](t, service, "teacher.practice_create", map[string]any{
		"idempotencyKey": "linked-practice",
		"practice":       practice.Set{CourseID: createdCourse.ID, LessonID: outline.ID, Title: "链接练习", Items: []practice.Item{{ID: "n1", Kind: "number", Prompt: "2+2?", Answer: 4}}},
	})
	res := callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{"setId": set.ID, "itemId": "n1", "answer": 5, "answerKey": "linked-answer-1", "confidence": "unsure"})
	if res.Attempt.LessonID != created.ID {
		t.Fatalf("practice evidence lesson id = %q, want persisted %q", res.Attempt.LessonID, created.ID)
	}
	attempts := callValue[struct {
		Attempts []practice.Attempt `json:"attempts"`
	}](t, service, "teacher.practice_attempt_list", map[string]any{"setId": set.ID})
	if len(attempts.Attempts) != 1 {
		t.Fatalf("practice_attempt_list = %#v", attempts.Attempts)
	}
}

func courseForPracticeTest() course.Course {
	return course.Course{
		ID: "course-practice", Title: "线性代数", Goal: "理解线性组合", Level: "beginner", Status: "ready",
		Units: []course.Unit{{
			ID: "unt-1", Title: "向量空间",
			Lectures: []course.Lecture{{ID: "lec-1", Title: "线性组合", Lessons: []course.OutlineLesson{{
				ID: "ol-1", LessonID: "les-1", Title: "线性组合",
				Concepts: []course.Concept{{ID: "cpt-001", Label: "线性组合"}, {ID: "cpt-002", Label: "系数"}},
			}}}},
		}},
	}
}
