package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const grantDeniedMessage = "plugin agent run requires an Agent grant and plugin gateway"

func TestAssessmentUploadedPapersKeepEveryQuestionAndIgnoreCount(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "上传试卷不出数量"})
	id := dshString(exam, "id")
	uploadAsChunksWithMode(t, service, "期中试卷.txt", []byte("1. 第一题 2+2=?\n2. 第二题 3+3=?\n3. 第三题 4+4=?"), "assessment", id)

	calls := installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		if call.Method == "run" {
			system, _ := call.Params["system"].(string)
			messages, _ := call.Params["messages"].([]any)
			content := dshString(dshMap(messages[0]), "content")
			for _, forbidden := range []string{"出 10 道题", "出 1 道题", "请为考试《上传试卷不出数量》（examId: " + id + "）出"} {
				if strings.Contains(content, forbidden) {
					t.Fatalf("uploaded-paper prompt still asks for a fixed count: %q\n%s", forbidden, content)
				}
			}
			if strings.Contains(content, "重点范围：") {
				t.Fatalf("uploaded-paper prompt still applies a focus filter: %s", content)
			}
			for _, required := range []string{"全部原题", "不新增题", "不删题", "不合并", "不拆分", "题目顺序", "参考答案", "题量说明：没有“出题数量”参数"} {
				if !strings.Contains(content, required) {
					t.Fatalf("uploaded-paper prompt lacks %q:\n%s", required, content)
				}
			}
			if !strings.Contains(system, "上传资料") || !strings.Contains(system, "全部") {
				t.Fatalf("system prompt must prefer full source transcription: %s", system)
			}
			return mustRaw(map[string]any{"text": "```json\n" + testGeneratedItemsJSON + "\n```", "model": "doc-run"}), nil
		}
		if fixed := repairReplyFor(call.Params); fixed != "" {
			return mustRaw(map[string]any{"text": fixed, "model": "repair"}), nil
		}
		return nil, errors.New("unexpected host call")
	})

	// A stale client or direct API caller sends count/focus/options; with
	// uploads present they must all be ignored.
	value, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{
		"examId": id, "count": 1, "focus": "只看第一章", "kinds": []string{"choice"},
		"options": map[string]any{"count": 2, "focus": "只看第一章"},
	}))
	if err != nil {
		t.Fatalf("assessment_generate: %v", err)
	}
	if status := dshString(dshMap(dshMap(value)["job"]), "status"); status != "completed" {
		t.Fatalf("generate job = %#v", value)
	}
	if len(*calls) != 2 || (*calls)[0].Method != "run" || repairReplyFor((*calls)[1].Params) == "" {
		t.Fatalf("expected agent.run authoring followed by one reference-repair chat, got %d calls", len(*calls))
	}
	payload := (*calls)[0].Params
	requestJSON := string(mustRaw(payload))
	if strings.Contains(requestJSON, `"count"`) {
		t.Fatalf("count leaked into uploaded-paper prompt/options: %s", requestJSON)
	}
	stored, _ := service.store.GetAssessment(ctx, id)
	if len(stored.Items) != 3 || stored.TotalPoints != 20 {
		t.Fatalf("uploaded-paper generation did not keep all returned items: %d items, %.2f points", len(stored.Items), stored.TotalPoints)
	}

	// DSH gateway must strip the same fields for older frontends.
	dshCalls := installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		if call.Method != "run" {
			return nil, errors.New("unexpected host call")
		}
		if strings.Contains(string(mustRaw(call.Params)), `"count"`) {
			t.Fatalf("dsh assessment/generate forwarded count for uploaded paper: %s", mustRaw(call.Params))
		}
		return mustRaw(map[string]any{"text": testGeneratedItemsJSON, "model": "doc-run"}), nil
	})
	_, _ = service.Handle(ctx, "teacher.assessment_reset", mustRaw(map[string]any{"examId": id}))
	first := dshObject(t, service, "assessment/generate", map[string]any{"examId": dshID("exam", id), "count": 7, "focus": "x"})
	if job := dshMap(first["job"]); job != nil && dshString(job, "status") == "failed" {
		t.Fatalf("dsh uploaded generate failed: %#v", job)
	}
	if len(*dshCalls) < 1 {
		t.Fatalf("dsh generate did not reach the host")
	}
}

func TestAssessmentUploadedPaperIsNotCappedAtCourseAuthoringLimit(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "超长上传试卷"})
	id := dshString(exam, "id")
	uploadAsChunksWithMode(t, service, "大卷.txt", []byte("1. 第一题\n2. 第二题"), "assessment", id)

	// 130 questions: beyond the 120-question limit used for course-only
	// authoring, but an uploaded paper must keep every original question.
	var b strings.Builder
	b.WriteString(`{"items":[`)
	for index := 0; index < 130; index++ {
		if index > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"kind":"choice","prompt":"第 %d 题","options":["A项","B项"],"answer":"A","points":2}`, index+1)
	}
	b.WriteString(`],"feedback":"共 130 题"}`)
	generated := b.String()

	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Method == "run" {
			return nil, errors.New(grantDeniedMessage)
		}
		emit(pluginruntime.HostEvent{Event: "done", Done: true})
		return mustRaw(map[string]any{"text": generated, "model": "chat-long"}), nil
	}

	value, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("assessment_generate: %v", err)
	}
	job := dshMap(dshMap(value)["job"])
	if dshString(job, "status") != "completed" {
		t.Fatalf("long uploaded paper job = %#v (value %#v)", job, value)
	}
	stored, err := service.store.GetAssessment(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Items) != 130 || stored.TotalPoints != 260 || stored.Status != "ready" {
		t.Fatalf("uploaded paper was capped or truncated: %d items, %.2f points, status %q", len(stored.Items), stored.TotalPoints, stored.Status)
	}
	if stored.Items[129].Number != 130 || stored.Items[129].Prompt != "第 130 题" {
		t.Fatalf("last uploaded question changed: %+v", stored.Items[129])
	}

	// Course-only authoring keeps its 120-question limit.
	service2, _ := newTestService(t)
	exam2 := createTestAssessment(t, service2, map[string]any{"title": "课程上限"})
	id2 := dshString(exam2, "id")
	service2.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		emit(pluginruntime.HostEvent{Event: "done", Done: true})
		return mustRaw(map[string]any{"text": generated, "model": "chat-long"}), nil
	}
	value2, err := service2.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id2}))
	if err != nil {
		t.Fatalf("course generate transport: %v", err)
	}
	if status := dshString(dshMap(dshMap(value2)["job"]), "status"); status == "completed" {
		t.Fatalf("course-only generation accepted 130 items past its 120 limit: %#v", value2)
	}
}

func TestAssessmentParseHandlesReal29QuestionTranscript(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "real_model_29.json"))
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := parseAssessmentGeneratedText(string(raw))
	if err != nil {
		t.Fatalf("parse real 29-question transcript: %v", err)
	}
	if len(items) != 29 {
		t.Fatalf("items = %d, want 29", len(items))
	}
	counts := map[string]int{}
	for _, item := range items {
		counts[item.Kind]++
		if item.Points <= 0 || item.Prompt == "" || item.Answer == nil {
			t.Fatalf("item %s incomplete: %+v", item.ID, item)
		}
	}
	if counts["choice"] != 10 || counts["blank"] != 8 || counts["work"] != 11 {
		t.Fatalf("kind distribution = %#v, want 10 choice / 8 blank / 11 work", counts)
	}
	if items[0].Options[2] != "中" || len(items[0].Options) != 4 {
		t.Fatalf("real choice options = %#v", items[0].Options)
	}
	if answers, ok := items[10].Answer.([]string); !ok || len(answers) != 1 || answers[0] != "15" {
		t.Fatalf("real fill-in answer = %#v", items[10].Answer)
	}
}

// Real output captured from the no-tool fallback on a 29-page teacher-edition
// PDF: the model used "type" with Chinese school labels instead of "kind",
// returned rubric as a plain string, omitted ids, and gave fill-in answers as
// strings ("15").
const assessmentRealModel29JSON = `{"items":[
{"number":1,"type":"选择题","prompt":"下列汉字是轴对称图形的是（    ）","options":["A. 实","B. 验","C. 中","D. 学"],"answer":"C","rubric":"选C得3分，其他选项不得分。","explanation":"中沿竖直中线折叠后两侧可以重合。","points":3},
{"number":11,"type":"填空题","prompt":"等腰三角形的两边长分别为3和6，则这个等腰三角形的周长为______。","options":[],"answer":"15","rubric":"填15得2分。","explanation":"三边为3，6，6。","points":2},
{"number":19,"type":"解答题","prompt":"计算：(-2a²)³÷(4a⁴)。","options":[],"answer":"－2a²","rubric":"积的乘方得2分；完成除法得2分。","explanation":"－8a⁶÷(4a⁴)＝－2a²。","points":4},
{"number":26,"type":"作图题","prompt":"在图中作出点P关于直线l的对称点。","options":[],"answer":"略","rubric":"作图正确得9分。","explanation":"略。","points":9},
{"number":28,"type":"探究题","prompt":"探究题：写出你的发现。","options":[],"answer":"见解析","rubric":"第一问4分；第二问4分。","explanation":"略。","points":8}
],"feedback":"共5题"}`

// (numbered question count in the fixture is 5, matching the 5 objects above)

func TestAssessmentParseHandlesSecondRealTranscriptWithNovelKinds(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "real_model_29_v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := parseAssessmentGeneratedText(string(raw))
	if err != nil {
		t.Fatalf("second real transcript must not fail on novel labels: %v", err)
	}
	if len(items) != 29 {
		t.Fatalf("items = %d, want 29 (every question preserved)", len(items))
	}
	counts := map[string]int{}
	for _, item := range items {
		counts[item.Kind]++
	}
	if counts["choice"] != 10 || counts["blank"] != 8 || counts["work"] != 11 {
		t.Fatalf("kind distribution = %#v, want 10 choice / 8 blank / 11 work", counts)
	}
	// The question the model labelled "作图与综合题" must survive as a written
	// response worth its original 7 points.
	found := false
	for _, item := range items {
		if item.Number == 22 {
			found = true
			if item.Kind != "work" || item.Points != 7 || item.Prompt == "" || item.Answer == nil {
				t.Fatalf("q-22 = %+v", item)
			}
			if len(item.Rubric) == 0 {
				t.Fatalf("q-22 rubric lost: %+v", item)
			}
		}
	}
	if !found {
		t.Fatal("question 22 missing from real transcript")
	}
}

func TestAssessmentParseAcceptRealModelFieldVariants(t *testing.T) {
	items, feedback, err := parseAssessmentGeneratedText(assessmentRealModel29JSON)
	if err != nil {
		t.Fatalf("parse real-model JSON: %v", err)
	}
	if feedback != "共5题" {
		t.Fatalf("feedback = %q", feedback)
	}
	if len(items) != 5 {
		t.Fatalf("items = %d, want 5", len(items))
	}
	wantKinds := []string{"choice", "blank", "work", "work", "work"}
	for index, want := range wantKinds {
		if items[index].Kind != want {
			t.Fatalf("item %d kind = %q, want %q", index+1, items[index].Kind, want)
		}
	}
	if items[0].Answer != "C" || len(items[0].Options) != 4 || items[0].Points != 3 {
		t.Fatalf("choice item = %#v", items[0])
	}
	// "A. 实" loses its label prefix because the UI draws its own letter badge.
	if items[0].Options[0] != "实" || items[0].Options[2] != "中" {
		t.Fatalf("option prefixes not stripped: %#v", items[0].Options)
	}
	if answers, ok := items[1].Answer.([]string); !ok || len(answers) != 1 || answers[0] != "15" {
		t.Fatalf("fill-in answer = %#v, want []string{\"15\"}", items[1].Answer)
	}
	if len(items[2].Rubric) != 1 || items[2].Rubric[0] != "积的乘方得2分；完成除法得2分。" {
		t.Fatalf("rubric string not converted: %#v", items[2].Rubric)
	}
	if items[2].Answer != "－2a²" || items[2].Points != 4 {
		t.Fatalf("work item = %#v", items[2])
	}
	// ids follow source order even when the model omitted them
	for index, item := range items {
		if item.ID == "" || item.Number != index+1 {
			t.Fatalf("item %d id/number = %q/%d", index+1, item.ID, item.Number)
		}
	}
}

func TestAssessmentParseCanonicalJSONStillWorks(t *testing.T) {
	items, _, err := parseAssessmentGeneratedText(testGeneratedItemsJSON)
	if err != nil {
		t.Fatalf("parse canonical JSON: %v", err)
	}
	if len(items) != 3 || items[0].Kind != "choice" || items[1].Answer != float64(5) {
		t.Fatalf("canonical JSON changed: %#v", items)
	}
}

func TestAssessmentKindAliases(t *testing.T) {
	cases := map[string]string{
		"choice": "choice", "single": "choice", "选择题": "choice", "单选题": "choice",
		"multi": "multi", "多选题": "multi", "不定项选择题": "multi",
		"blank": "blank", "填空题": "blank",
		"number": "number", "数值题": "number",
		"short": "short", "简答题": "short",
		"work": "work", "解答题": "work", "探究题": "work", "计算题": "work", "证明题": "work", "作图题": "work", "综合探究题": "work", "作图与综合题": "work", "single_choice": "choice", "fill_blank": "blank", "calculation": "work",
		"order": "order", "排序题": "order",
		"unknown-label": "",
	}
	for label, want := range cases {
		if got := assessmentKindFromLabel(label); got != want {
			t.Fatalf("assessmentKindFromLabel(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestAssessmentCourseOnlyGenerateKeepsQuestionCount(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "课程出题"})
	id := dshString(exam, "id")
	installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		messages, _ := call.Params["messages"].([]any)
		content := dshString(dshMap(messages[0]), "content")
		if !strings.Contains(content, "出 4 道题") || !strings.Contains(content, "重点范围：第二章") {
			t.Fatalf("course-only prompt lost its count/focus: %s", content)
		}
		if strings.Contains(content, "没有“出题数量”参数") {
			t.Fatalf("course-only prompt wrongly used document rules: %s", content)
		}
		return mustRaw(map[string]any{"text": testGeneratedItemsJSON, "model": "course-run"}), nil
	})
	if _, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id, "count": 4, "focus": "第二章"})); err != nil {
		t.Fatalf("course-only generate: %v", err)
	}
	stored, _ := service.store.GetAssessment(ctx, id)
	if len(stored.Items) != 3 {
		t.Fatalf("course-only generate saved %d items", len(stored.Items))
	}
}

func TestAssessmentGenerateFallsBackToAgentChatWithoutGrant(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "桌面端资料出题"})
	id := dshString(exam, "id")
	uploadAsChunksWithMode(t, service, "讲义.txt", []byte("特征值定义：Av=λv，v≠0。\n矩阵的迹等于特征值之和。"), "assessment", id)
	uploadAsChunksWithMode(t, service, "习题.txt", []byte("1. 求矩阵 [[2,0],[0,3]] 的特征值。"), "assessment", id)

	var calls []assessmentHostCall
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		var params map[string]any
		if err := json.Unmarshal(mustRaw(request.Params), &params); err != nil {
			t.Fatalf("decode params: %v", err)
		}
		call := assessmentHostCall{Capability: request.Capability, Method: request.Method, Params: params}
		calls = append(calls, call)
		if fixed := repairReplyFor(call.Params); fixed != "" {
			return mustRaw(map[string]any{"text": fixed, "model": "repair"}), nil
		}
		switch call.Method {
		case "run":
			return nil, errors.New(grantDeniedMessage)
		case "chat":
			// Streamed deltas arrive before the final payload.
			emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"working"}`)})
			emit(pluginruntime.HostEvent{Event: "done", Seq: 2, Done: true})
			return mustRaw(map[string]any{"text": "```json\n" + testGeneratedItemsJSON + "\n```", "model": "chat-fallback", "streamed": true}), nil
		}
		return nil, errors.New("unexpected host method " + call.Method)
	}

	value, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id, "count": 1}))
	if err != nil {
		t.Fatalf("generate transport error: %v", err)
	}
	job := dshMap(dshMap(value)["job"])
	if dshString(job, "status") != "completed" {
		t.Fatalf("fallback job = %#v (value %#v)", job, value)
	}
	if len(calls) != 3 || calls[0].Method != "run" || calls[1].Capability != "agent" || calls[1].Method != "chat" || repairReplyFor(calls[2].Params) == "" {
		t.Fatalf("call sequence = %d calls (want run, authoring chat, reference-repair chat)", len(calls))
	}
	system, _ := calls[1].Params["system"].(string)
	if !strings.Contains(system, "无工具单轮模式") || !strings.Contains(system, "不要调用工具") || strings.Contains(system, "必须调用 call_v2_plugin") {
		t.Fatalf("fallback system prompt must disable tool expectations: %s", system)
	}
	if strings.Contains(string(mustRaw(calls[1].Params)), `"role":"system"`) {
		t.Fatalf("fallback duplicated the system prompt inside messages: %s", mustRaw(calls[1].Params))
	}
	if _, isString := calls[1].Params["system"].(string); !isString {
		t.Fatalf("fallback system prompt must use the top-level system field: %#v", calls[1].Params)
	}
	messages, _ := calls[1].Params["messages"].([]any)
	if len(messages) != 1 || dshString(dshMap(messages[0]), "role") != "user" {
		t.Fatalf("fallback messages must be a single user turn, got %#v", messages)
	}
	prompt := dshString(dshMap(messages[0]), "content")
	for _, required := range []string{
		"特征值定义：Av=λv", "矩阵的迹等于特征值之和", "求矩阵 [[2,0],[0,3]] 的特征值",
		"讲义.txt", "习题.txt", "全部原题", "只返回 JSON",
	} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("fallback prompt missing %q:\n%s", required, prompt)
		}
	}
	if strings.Contains(prompt, "call_v2_plugin") && !strings.Contains(prompt, "忽略 agent.md") {
		t.Fatalf("fallback prompt still asks for tools: %s", prompt)
	}
	stored, _ := service.store.GetAssessment(ctx, id)
	if stored.Status != "ready" || len(stored.Items) != 3 || stored.Items[0].Kind != "choice" || stored.Items[1].Answer != float64(5) {
		t.Fatalf("fallback stored exam = %+v", stored)
	}
	if !strings.Contains(stored.Items[0].Prompt, "$A$") {
		t.Fatalf("fallback lost rich math prompt: %q", stored.Items[0].Prompt)
	}
}

func TestAssessmentGenerateFallbackDoesNotRetryCancellationOrModelError(t *testing.T) {
	ctx := context.Background()
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, errors.New("upstream model timeout")} {
		service, _ := newTestService(t)
		exam := createTestAssessment(t, service, map[string]any{"title": "不回退"})
		id := dshString(exam, "id")
		var methods []string
		service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
			methods = append(methods, request.Method)
			return nil, cause
		}
		value, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id}))
		if err != nil {
			t.Fatalf("generate transport error: %v", err)
		}
		if ok, _ := dshMap(value)["ok"].(bool); ok {
			t.Fatalf("error %v was reported as success: %#v", cause, value)
		}
		if len(methods) != 1 || methods[0] != "run" {
			t.Fatalf("error %v retried as %v; only grant/gateway errors may fall back", cause, methods)
		}
	}
}

func TestAssessmentGradingFallsBackToAgentChatWithoutGrant(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "桌面端回退判卷", "durationMinutes": 30,
		"items": []map[string]any{
			{"kind": "choice", "prompt": "1+1=?", "options": []string{"1", "2"}, "answer": "B", "points": 5},
			{"kind": "work", "prompt": "证明：偶数加偶数仍是偶数。", "answer": "设 2m、2n，求和 2(m+n)", "rubric": []string{"设元", "化简", "结论"}, "points": 10},
		},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "B"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-2", "answer": "设偶数为 2m 和 2n，和为 2(m+n)，仍是偶数。"})

	var calls []assessmentHostCall
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		var params map[string]any
		if err := json.Unmarshal(mustRaw(request.Params), &params); err != nil {
			t.Fatalf("decode params: %v", err)
		}
		call := assessmentHostCall{Capability: request.Capability, Method: request.Method, Params: params}
		calls = append(calls, call)
		if call.Method == "run" {
			return nil, errors.New(grantDeniedMessage)
		}
		if call.Method != "chat" {
			return nil, errors.New("unexpected method " + call.Method)
		}
		emit(pluginruntime.HostEvent{Event: "done", Done: true})
		return mustRaw(map[string]any{
			"text":  `{"grades":[{"itemId":"q-1","points":5,"feedback":"正确","reference":"B"},{"itemId":"q-2","points":8,"feedback":"思路完整，结论规范。","reference":"2(m+n)","keyPoints":["设元","化简","结论"]}],"feedback":"整体很好"}`,
			"model": "chat-grader",
		}), nil
	}

	value, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if status := dshString(dshMap(dshMap(value)["job"]), "status"); status != "completed" {
		t.Fatalf("grading job = %#v (value %#v)", status, value)
	}
	if len(calls) != 2 || calls[0].Method != "run" || calls[1].Method != "chat" {
		t.Fatalf("grading calls = %#v", calls)
	}
	system, _ := calls[1].Params["system"].(string)
	if !strings.Contains(system, "无工具单轮模式") || !strings.Contains(system, "不要调用工具") {
		t.Fatalf("grading fallback system = %s", system)
	}
	messages, _ := calls[1].Params["messages"].([]any)
	if len(messages) != 1 || dshString(dshMap(messages[0]), "role") != "user" {
		t.Fatalf("grading fallback messages must be a single user turn, got %#v", messages)
	}
	prompt := dshString(dshMap(messages[0]), "content")
	for _, required := range []string{"桌面端回退判卷", "证明：偶数加偶数仍是偶数", "设 2m、2n", "2(m+n)，仍是偶数", "objectiveSuggestions", "只输出"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("grading fallback prompt missing %q:\n%s", required, prompt)
		}
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	if attempt.Status != "graded" || attempt.Score != 13 || attempt.GradedBy != "agent" || attempt.Feedback != "整体很好" {
		t.Fatalf("fallback graded attempt = %+v", attempt)
	}
	if attempt.Grades["q-2"].Points != 8 || attempt.Grades["q-2"].Feedback == "" || attempt.Grades["q-1"].Points != 5 {
		t.Fatalf("fallback grades = %#v", attempt.Grades)
	}
}

func TestAssessmentSubmitAfterFailedGradingStartsFreshGradeJob(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "判卷失败后重试", "durationMinutes": 30,
		"items": []map[string]any{
			{"kind": "choice", "prompt": "1+1=?", "options": []string{"1", "2"}, "answer": "B", "points": 5},
			{"kind": "work", "prompt": "证明：奇数加奇数仍是偶数。", "answer": "2m+1+2n+1=2(m+n+1)", "rubric": []string{"设元", "化简"}, "points": 10},
		},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "B"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-2", "answer": "2m+1+2n+1=2(m+n+1)"})

	attemptCount := 0
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Method == "run" {
			return nil, errors.New(grantDeniedMessage)
		}
		attemptCount++
		emit(pluginruntime.HostEvent{Event: "done", Done: true})
		if attemptCount == 1 {
			return nil, errors.New("单轮模型没有返回正文")
		}
		return mustRaw(map[string]any{
			"text":  `{"grades":[{"itemId":"q-1","points":5,"feedback":"正确"},{"itemId":"q-2","points":9,"feedback":"完整，结论可更清楚"}],"feedback":"重试成功"}`,
			"model": "chat-grader",
		}), nil
	}

	// First submission: chat also fails, so the attempt ends grading_failed
	// while the learner's answers and objective pre-grade stay saved.
	first, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("first submit transport: %v", err)
	}
	if status := dshString(dshMap(dshMap(first)["job"]), "status"); status != "failed" {
		t.Fatalf("first grading job should fail, got %q (%#v)", status, first)
	}
	failed, _ := service.store.GetAssessmentAttempt(ctx, id)
	if failed.Status != "grading_failed" || failed.GradedBy != "auto" || failed.Score != 5 || len(failed.Answers) != 2 {
		t.Fatalf("failed attempt must keep answers and objective score: %+v", failed)
	}

	// The page retries by submitting again. It must start a fresh grading job
	// instead of attaching to the finished failed job.
	second, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("second submit transport: %v", err)
	}
	secondJob := dshMap(dshMap(second)["job"])
	if dshString(secondJob, "status") != "completed" {
		t.Fatalf("retry grading job = %#v (value %#v)", secondJob, second)
	}
	if dshString(secondJob, "id") == dshString(dshMap(dshMap(first)["job"]), "id") {
		t.Fatalf("retry attached to the finished failed job: %#v", secondJob)
	}
	if attemptCount != 2 {
		t.Fatalf("chat fallback calls = %d, want 2", attemptCount)
	}
	graded, _ := service.store.GetAssessmentAttempt(ctx, id)
	if graded.Status != "graded" || graded.Score != 14 || graded.GradedBy != "agent" || graded.Feedback != "重试成功" || graded.Error != "" {
		t.Fatalf("retried grading result = %+v", graded)
	}
	if len(graded.Answers) != 2 {
		t.Fatalf("answers lost after retry: %#v", graded.Answers)
	}
}

func TestAssessmentGradingFallbackKeepsAnswersWhenChatAlsoFails(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "回退也失败", "durationMinutes": 30,
		"items": []map[string]any{
			{"kind": "choice", "prompt": "1+1=?", "options": []string{"1", "2"}, "answer": "B", "points": 5},
			{"kind": "short", "prompt": "解释质数", "answer": "只有 1 和本身两个因数", "rubric": []string{"定义"}, "points": 5},
		},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "B"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-2", "answer": "我的解释"})
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Method == "run" {
			return nil, errors.New(grantDeniedMessage)
		}
		return nil, errors.New("单轮模型也没有返回内容")
	}
	value, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("grading transport error: %v", err)
	}
	if ok, _ := dshMap(value)["ok"].(bool); ok {
		t.Fatalf("failed grading reported ok: %#v", value)
	}
	if status := dshString(dshMap(dshMap(value)["job"]), "status"); status != "failed" {
		t.Fatalf("failed grading job status = %q: %#v", status, value)
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	if attempt.Status != "grading_failed" || dshString(attempt.Answers, "q-2") != "我的解释" {
		t.Fatalf("failed fallback attempt = %+v", attempt)
	}
	if attempt.Grades["q-1"].Points != 5 || !attempt.Grades["q-2"].NeedsReview || attempt.GradedBy != "auto" {
		t.Fatalf("failed fallback must keep objective-only score and flag subjective: %#v", attempt.Grades)
	}
	if !strings.Contains(attempt.Error, "无工具") && !strings.Contains(attempt.Error, "单轮模型") {
		t.Fatalf("attempt error should say what failed: %q", attempt.Error)
	}
}

func TestAssessmentGenerateFallbackMaterialTooLargeFailsExplicitly(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "超大资料"})
	id := dshString(exam, "id")
	huge := strings.Repeat("题", assessmentFallbackMaxMaterialBytes/3+10)
	uploadAsChunksWithMode(t, service, "超大.txt", []byte(huge), "assessment", id)
	chatCalled := false
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Method == "run" {
			return nil, errors.New(grantDeniedMessage)
		}
		chatCalled = true
		return mustRaw(map[string]any{"text": testGeneratedItemsJSON}), nil
	}
	value, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("generate transport error: %v", err)
	}
	if ok, _ := dshMap(value)["ok"].(bool); ok {
		t.Fatalf("oversized material was truncated silently: %#v", value)
	}
	if chatCalled {
		t.Fatal("fallback model was called with a truncated upload")
	}
	stored, _ := service.store.GetAssessment(ctx, id)
	if len(stored.Items) != 0 {
		t.Fatalf("oversized fallback saved partial items: %#v", stored.Items)
	}
}
