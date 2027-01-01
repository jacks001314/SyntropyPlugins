package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

type assessmentHostCall struct {
	Capability string
	Method     string
	Params     map[string]any
}

func installAssessmentHost(t *testing.T, service *Service, reply func(call assessmentHostCall) (json.RawMessage, error)) *[]assessmentHostCall {
	t.Helper()
	calls := &[]assessmentHostCall{}
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		var params map[string]any
		if err := json.Unmarshal(mustRaw(request.Params), &params); err != nil {
			t.Fatalf("decode agent params: %v", err)
		}
		call := assessmentHostCall{Capability: request.Capability, Method: request.Method, Params: params}
		*calls = append(*calls, call)
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"正在处理"}`)})
		emit(pluginruntime.HostEvent{Event: "done", Seq: 2, Done: true})
		if fixed := repairReplyFor(call.Params); fixed != "" {
			return mustRaw(map[string]any{"text": fixed, "model": "repair"}), nil
		}
		return reply(call)
	}
	return calls
}

func createTestAssessment(t *testing.T, service *Service, payload map[string]any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(payload)
	result, err := service.Handle(context.Background(), "teacher.assessment_create", raw)
	if err != nil {
		t.Fatalf("assessment_create: %v", err)
	}
	return dshMap(dshMap(result)["exam"])
}

func buildTestDOCX(t *testing.T, text string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	body := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`
	if _, err := entry.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAssessmentCRUDAndStudentViewHidesAnswers(t *testing.T) {
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "线性代数小测", "durationMinutes": 45, "passScore": 6,
		"instructions": "写出步骤",
		"items": []map[string]any{
			{"kind": "choice", "prompt": "2+2=?", "options": []string{"3", "4"}, "answer": 1, "points": 3, "explanation": "因为 2+2=4"},
			{"kind": "number", "prompt": "3*3=?", "answer": "9", "points": 2, "unit": "个"},
			{"kind": "blank", "prompt": "水的化学式", "answer": "H2O", "points": 2},
			{"kind": "short", "prompt": "解释特征值", "answer": "方向不变的向量", "rubric": []string{"方向", "比例"}, "points": 3},
		},
	})
	id := dshString(exam, "id")
	if dshInt(exam, "totalPoints") != 10 && dshFloat(exam, "totalPoints") != 10 {
		t.Fatalf("totalPoints = %v", exam["totalPoints"])
	}
	if len(dshSlice(exam["items"])) != 4 {
		t.Fatalf("items = %#v", exam["items"])
	}

	list := callValue[struct {
		Exams []map[string]any `json:"exams"`
	}](t, service, "teacher.assessment_list", map[string]any{})
	if len(list.Exams) != 1 || list.Exams[0]["title"] != "线性代数小测" {
		t.Fatalf("assessment_list = %#v", list)
	}

	view := callValue[struct {
		Exam    map[string]any `json:"exam"`
		Attempt map[string]any `json:"attempt"`
	}](t, service, "teacher.assessment_get", map[string]any{"examId": dshID("exam", id)})
	if view.Exam == nil || len(view.Exam["items"].([]any)) != 4 {
		t.Fatalf("assessment_get exam = %#v", view.Exam)
	}
	encoded := string(mustRaw(view.Exam))
	for _, secret := range []string{"因为 2+2=4", "方向不变的向量", "direction"} {
		if strings.Contains(encoded, secret) {
			t.Fatalf("student view leaked answer/rubric %q: %s", secret, encoded)
		}
	}
	first := dshMap(view.Exam["items"].([]any)[0])
	if dshString(first, "answer") != "" || dshMap(first)["explanation"] != nil {
		t.Fatalf("student view item leaked: %#v", first)
	}

	// Persisted private copy still has normalized answers.
	stored, err := service.store.GetAssessment(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Items[0].Answer != "B" || stored.Items[1].Answer != float64(9) || len(stored.Items[3].Rubric) != 2 {
		t.Fatalf("normalized stored answers = %#v", stored.Items)
	}

	// Validation: deadline must be after start.
	bad := map[string]any{"title": "bad", "startAt": "2026-12-31T10:00:00Z", "deadlineAt": "2026-12-31T09:00:00Z"}
	if _, err := service.Handle(context.Background(), "teacher.assessment_create", mustRaw(bad)); err == nil {
		t.Fatal("deadline before start was accepted")
	}

	// Update + delete.
	updated := callValue[struct {
		Exam map[string]any `json:"exam"`
	}](t, service, "teacher.assessment_update", map[string]any{"examId": id, "title": "改名", "durationMinutes": 30})
	if updated.Exam["title"] != "改名" || dshInt(updated.Exam, "durationMinutes") != 30 {
		t.Fatalf("update = %#v", updated.Exam)
	}
	mustSucceed(t, service, "teacher.assessment_delete", map[string]any{"examId": id})
	again := callValue[struct {
		Exams []map[string]any `json:"exams"`
	}](t, service, "teacher.assessment_list", map[string]any{})
	if len(again.Exams) != 0 {
		t.Fatalf("delete left exams: %#v", again)
	}
}

func dshFloat(object map[string]any, key string) float64 {
	if value, ok := object[key].(float64); ok {
		return value
	}
	return 0
}

func TestAssessmentUploadMaterialWorkdirAndPathGuard(t *testing.T) {
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "资料出题"})
	id := dshString(exam, "id")

	// Text file through the chunked upload path (mode=assessment).
	job := uploadAsChunksWithMode(t, service, "线性代数讲义.txt", []byte("矩阵的特征值满足 Av = λv。"), "assessment", dshID("exam", id))
	file := dshMap(job["file"])
	if dshString(file, "extracted") != "线性代数讲义.txt.txt" {
		t.Fatalf("upload result = %#v", job)
	}

	// DOCX upload extracts word/document.xml text.
	docxJob := uploadAsChunksWithMode(t, service, "练习题.docx", buildTestDOCX(t, "练习题：求矩阵的特征值"), "assessment", dshID("exam", id))
	docxFile := dshMap(docxJob["file"])
	if dshString(docxFile, "kind") != "docx" {
		t.Fatalf("docx upload = %#v", docxFile)
	}

	workDir := service.store.AssessmentWorkDir(id)
	extracted, err := os.ReadFile(filepath.Join(workDir, dshString(docxFile, "extracted")))
	if err != nil || !strings.Contains(string(extracted), "求矩阵的特征值") {
		t.Fatalf("docx extracted text = %q err=%v", string(extracted), err)
	}
	if _, err := os.Stat(filepath.Join(workDir, "manifest.md")); err != nil {
		t.Fatalf("manifest missing: %v", err)
	}

	// Agent tool lists and reads the workdir; path traversal is refused.
	list := callValue[struct {
		Files []map[string]any `json:"files"`
	}](t, service, "teacher.exam_workdir_list", map[string]any{"examId": id})
	if len(list.Files) < 5 {
		t.Fatalf("workdir files = %#v", list.Files)
	}
	read := callValue[struct {
		Text string `json:"text"`
	}](t, service, "teacher.exam_workdir_read", map[string]any{"examId": id, "path": "线性代数讲义.txt.txt"})
	if !strings.Contains(read.Text, "特征值") {
		t.Fatalf("read text = %#v", read)
	}
	for _, badPath := range []string{"../teacher.db", "..\\teacher.db", "/etc/passwd", "sub/../../teacher.db"} {
		if _, err := service.Handle(context.Background(), "teacher.exam_workdir_read", mustRaw(map[string]any{"examId": id, "path": badPath})); err == nil {
			t.Fatalf("path traversal accepted: %q", badPath)
		}
	}

	// The assessment now records files and the manifest mentions them.
	stored, _ := service.store.GetAssessment(context.Background(), id)
	if len(stored.Files) != 2 {
		t.Fatalf("stored files = %#v", stored.Files)
	}
	manifest, _ := os.ReadFile(filepath.Join(workDir, "manifest.md"))
	if !strings.Contains(string(manifest), "线性代数讲义.txt") || !strings.Contains(string(manifest), "练习题.docx") {
		t.Fatalf("manifest = %s", manifest)
	}
}

func uploadAsChunksWithMode(t *testing.T, service *Service, name string, data []byte, mode, materialID string) map[string]any {
	t.Helper()
	begin := dshObject(t, service, "upload/begin", map[string]any{"name": name, "size": len(data), "mode": mode, "materialId": materialID})
	uploadID := dshString(begin, "uploadId")
	count := dshInt(begin, "chunkCount")
	chunkBytes := dshInt(begin, "chunkBytes")
	for index := 0; index < count; index++ {
		start := index * chunkBytes
		end := start + chunkBytes
		if end > len(data) {
			end = len(data)
		}
		dshObject(t, service, "upload/chunk", map[string]any{"uploadId": uploadID, "index": index, "base64": base64.StdEncoding.EncodeToString(data[start:end])})
	}
	return dshObject(t, service, "upload/commit", map[string]any{"uploadId": uploadID})
}

const testGeneratedItemsJSON = `{"items":[
 {"kind":"choice","prompt":"矩阵 $A$ 的特征值满足哪个方程？","options":["$Av=0$","$Av=\\lambda v$","$A^T=A$","$A^2=I$"],"answer":"B","points":5,"explanation":"按定义 $Av=\\lambda v$ 且 $v\\ne0$。","difficulty":2},
 {"kind":"number","prompt":"表格中给出 $A=\\begin{pmatrix}2&0\\\\0&3\\end{pmatrix}$，特征值之和是多少？","answer":5,"points":5,"tolerance":0.01,"rubric":["对角线上元素之和"],"explanation":"迹为 5。"},
 {"kind":"work","prompt":"求矩阵特征值并写出过程。","answer":"解特征方程后得 λ=2,3。","rubric":["写出特征方程","求解","结论"],"points":10,"explanation":"略。"}
]}`

func TestAssessmentGenerateUsesAgentRunAndCallbackTool(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "智能体测验", "courseId": ""})
	id := dshString(exam, "id")
	// Attach a source file so the prompt mentions it.
	if _, err := service.Handle(ctx, "teacher.assessment_answer", mustRaw(map[string]any{"examId": id})); err == nil {
		// no attempt yet; ignored
	}
	_, _ = service.Handle(ctx, "teacher.assessment_update", mustRaw(map[string]any{"examId": id, "instructions": "从讲义出题"}))
	docx := buildTestDOCX(t, "讲义正文：特征值")
	uploadAsChunksWithMode(t, service, "讲义.docx", docx, "assessment", id)

	calls := installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		if call.Capability != "agent" || call.Method != "run" {
			t.Fatalf("expected agent.run, got %s.%s", call.Capability, call.Method)
		}
		system, _ := call.Params["system"].(string)
		if !strings.Contains(system, "call_v2_plugin") || !strings.Contains(system, "teacher.exam_submit_items") {
			t.Fatalf("system prompt lacks tool instructions: %s", system)
		}
		messages, _ := call.Params["messages"].([]any)
		user := dshMap(messages[0])
		content := dshString(user, "content")
		if !strings.Contains(content, "智能体测验") || !strings.Contains(content, "讲义.docx") || !strings.Contains(content, "teacher.exam_submit_items") {
			t.Fatalf("user prompt = %s", content)
		}
		// Simulate the model calling the plugin tool through call_v2_plugin.
		var items struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal([]byte(testGeneratedItemsJSON), &items); err != nil {
			t.Fatal(err)
		}
		submitRaw := mustRaw(map[string]any{"examId": id, "items": items.Items, "source": "course"})
		result, err := service.Handle(ctx, "teacher.exam_submit_items", submitRaw)
		if err != nil {
			return nil, err
		}
		if ok, _ := dshMap(result)["ok"].(bool); !ok {
			return nil, errors.New("exam_submit_items failed")
		}
		return json.RawMessage(`{"text":"已写入 3 道题","model":"test-run","streamed":true}`), nil
	})

	raw, _ := json.Marshal(map[string]any{"examId": id, "count": 3, "focus": "特征值"})
	value, err := service.Handle(ctx, "teacher.assessment_generate", raw)
	if err != nil {
		t.Fatalf("assessment_generate: %v", err)
	}
	object := dshMap(value)
	job := dshMap(object["job"])
	if job == nil || job["status"] != "completed" {
		t.Fatalf("generate job = %#v", object)
	}
	if len(*calls) != 2 || (*calls)[0].Method != "run" || (*calls)[1].Method != "chat" {
		t.Fatalf("agent.run + reference repair calls = %d (%s, %s)", len(*calls), (*calls)[0].Method, (*calls)[len(*calls)-1].Method)
	}
	if repair := repairReplyFor((*calls)[1].Params); repair == "" {
		t.Fatalf("second call is not the reference repair request")
	}
	stored, err := service.store.GetAssessment(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Items) != 3 || stored.TotalPoints != 20 || stored.Status != "ready" || stored.Source != "course" {
		t.Fatalf("stored exam after generate = %+v", stored)
	}
	if stored.Items[1].Kind != "number" || stored.Items[1].Answer != float64(5) {
		t.Fatalf("numeric answer normalized = %#v", stored.Items[1])
	}
	if !strings.Contains(stored.Items[0].Prompt, "$A$") || stored.Items[0].Explanation == "" {
		t.Fatalf("rich prompt/explanation lost: %#v", stored.Items[0])
	}
	// Public detail hides generated answers.
	public, _ := service.Handle(ctx, "teacher.assessment_get", mustRaw(map[string]any{"examId": id}))
	if strings.Contains(string(mustRaw(public)), "特征方程") {
		t.Fatalf("public exam leaked explanation: %s", mustRaw(public))
	}
	// Workdir backup exists for the agent.
	if _, err := os.Stat(filepath.Join(service.store.AssessmentWorkDir(id), "assessment.json")); err != nil {
		t.Fatalf("assessment.json backup missing: %v", err)
	}
}

func TestAssessmentGenerateFallbackJSONAndFailureKeepsItems(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{"title": "回退"})
	id := dshString(exam, "id")
	installAssessmentHost(t, service, func(assessmentHostCall) (json.RawMessage, error) {
		return mustRaw(map[string]any{"text": "```json\n" + testGeneratedItemsJSON + "\n```", "model": "demo"}), nil
	})
	if _, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id})); err != nil {
		t.Fatalf("fallback generate: %v", err)
	}
	stored, _ := service.store.GetAssessment(ctx, id)
	if len(stored.Items) != 3 {
		t.Fatalf("fallback items = %d", len(stored.Items))
	}

	// A later agent failure leaves existing items intact and reports failure.
	service2, _ := newTestService(t)
	exam2 := createTestAssessment(t, service2, map[string]any{"title": "失败保留", "items": []map[string]any{
		{"kind": "short", "prompt": "旧题", "answer": "旧答案", "points": 5},
	}})
	id2 := dshString(exam2, "id")
	installAssessmentHost(t, service2, func(assessmentHostCall) (json.RawMessage, error) {
		return nil, errors.New("model unavailable")
	})
	value, err := service2.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id2}))
	if err != nil {
		t.Fatalf("generate transport error: %v", err)
	}
	if ok, _ := dshMap(value)["ok"].(bool); ok {
		t.Fatalf("failed generate reported ok: %#v", value)
	}
	after, _ := service2.store.GetAssessment(ctx, id2)
	if len(after.Items) != 1 || after.Items[0].Prompt != "旧题" {
		t.Fatalf("failed generate lost existing items: %#v", after.Items)
	}
}

func TestAssessmentAttemptTimerSubmitGradingAndIdempotency(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { clock = clock.Add(time.Second); return clock }

	exam := createTestAssessment(t, service, map[string]any{
		"title": "计时测验", "durationMinutes": 30, "passScore": 12,
		"items": []map[string]any{
			{"kind": "choice", "prompt": "1+1=?", "options": []string{"1", "2"}, "answer": "B", "points": 5},
			{"kind": "number", "prompt": "2*3=?", "answer": 6, "points": 5},
			{"kind": "work", "prompt": "证明题", "answer": "写出关键步骤", "rubric": []string{"步骤完整"}, "points": 10},
		},
	})
	id := dshString(exam, "id")

	started := callValue[struct {
		Attempt map[string]any `json:"attempt"`
	}](t, service, "teacher.assessment_start", map[string]any{"examId": id})
	deadlineText := dshString(started.Attempt, "deadlineAt")
	if deadlineText == "" {
		t.Fatalf("start attempt = %#v", started.Attempt)
	}
	deadline, err := time.Parse(time.RFC3339, deadlineText)
	if err != nil {
		t.Fatal(err)
	}
	if deadline.Sub(clock) > 31*time.Minute || deadline.Sub(clock) < 28*time.Minute {
		t.Fatalf("deadline = %v (now %v)", deadline, clock)
	}

	// Resume keeps the same attempt and saved answers.
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "B"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-2", "answer": "6"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-3", "answer": "设特征方程..."})
	resumed := callValue[struct {
		Attempt map[string]any `json:"attempt"`
	}](t, service, "teacher.assessment_start", map[string]any{"examId": id})
	answers := dshMap(resumed.Attempt["answers"])
	if len(answers) != 3 || dshString(answers, "q-2") != "6" {
		t.Fatalf("resumed answers = %#v", answers)
	}

	calls := installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		contextValue, err := service.Handle(ctx, "teacher.exam_grading_context", mustRaw(map[string]any{"examId": id}))
		if err != nil {
			return nil, err
		}
		contextObj := dshMap(contextValue)
		if len(dshSlice(dshMap(contextObj["exam"])["items"])) != 3 {
			t.Fatalf("grading context items wrong: %#v", contextObj)
		}
		if len(dshMap(dshMap(contextObj["attempt"])["answers"])) != 3 {
			t.Fatalf("grading context answers wrong: %#v", contextObj)
		}
		system, _ := call.Params["system"].(string)
		if !strings.Contains(system, "teacher.exam_submit_grades") {
			t.Fatalf("grading system prompt = %s", system)
		}
		messages, _ := call.Params["messages"].([]any)
		prompt := dshString(dshMap(messages[0]), "content")
		if !strings.Contains(prompt, "计时测验") || !strings.Contains(prompt, "teacher.exam_submit_grades") {
			t.Fatalf("grading prompt = %s", prompt)
		}
		grades := []map[string]any{
			{"itemId": "q-1", "points": 5, "feedback": "正确"},
			{"itemId": "q-2", "points": 5, "feedback": "正确"},
			{"itemId": "q-3", "points": 8, "feedback": "步骤基本完整，结论略简。", "reference": "关键步骤", "keyPoints": []string{"步骤完整"}},
		}
		_, err = service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": id, "grades": grades, "feedback": "整体不错"}))
		if err != nil {
			return nil, err
		}
		return json.RawMessage(`{"text":"判卷完成","model":"grader","streamed":true}`), nil
	})

	value, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("assessment_submit: %v", err)
	}
	object := dshMap(value)
	job := dshMap(object["job"])
	if job == nil || job["status"] != "completed" {
		t.Fatalf("submit job = %#v", object)
	}
	stored, _ := service.store.GetAssessmentAttempt(ctx, id)
	if stored.Status != "graded" || stored.Score != 18 || stored.MaxScore != 20 || stored.GradedBy != "agent" {
		t.Fatalf("graded attempt = %+v", stored)
	}
	if stored.Grades["q-3"].Points != 8 || !stored.Grades["q-3"].Partial || stored.Grades["q-1"].Correct != true {
		t.Fatalf("grades = %#v", stored.Grades)
	}
	detail := callValue[struct {
		Exam   map[string]any `json:"exam"`
		Report map[string]any `json:"report"`
	}](t, service, "teacher.assessment_get", map[string]any{"examId": id})
	if detail.Report == nil || dshFloat(detail.Report, "score") != 18 || detail.Report["passed"] != true {
		t.Fatalf("report = %#v", detail.Report)
	}
	if len(dshSlice(detail.Report["results"])) != 3 || !strings.Contains(string(mustRaw(detail.Exam)), "写出关键步骤") {
		t.Fatalf("post-submit exam should reveal answers: %s", mustRaw(detail.Exam))
	}

	// Submitting again returns the stored report without calling the agent again.
	before := len(*calls)
	again, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatal(err)
	}
	if dshMap(dshMap(again)["attempt"])["status"] != "graded" || len(*calls) != before {
		t.Fatalf("second submit = %#v calls=%d->%d", again, before, len(*calls))
	}

	// Answering after submission is refused; submitted exam cannot be edited.
	if _, err := service.Handle(ctx, "teacher.assessment_answer", mustRaw(map[string]any{"examId": id, "itemId": "q-1", "answer": "A"})); err == nil {
		t.Fatal("answer after submit was accepted")
	}
	if _, err := service.Handle(ctx, "teacher.assessment_update", mustRaw(map[string]any{"examId": id, "title": "改不得"})); err == nil {
		t.Fatal("editing a submitted exam was accepted")
	}

	// Regrade resets and runs again through agent.run.
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		*calls = append(*calls, assessmentHostCall{Capability: request.Capability, Method: request.Method})
		grades := []map[string]any{
			{"itemId": "q-1", "points": 5}, {"itemId": "q-2", "points": 5}, {"itemId": "q-3", "points": 10},
		}
		_, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": id, "grades": grades}))
		if err != nil {
			return nil, err
		}
		return json.RawMessage(`{"text":"重判完成"}`), nil
	}
	if _, err := service.Handle(ctx, "teacher.assessment_regrade", mustRaw(map[string]any{"examId": id})); err != nil {
		t.Fatalf("regrade: %v", err)
	}
	stored, _ = service.store.GetAssessmentAttempt(ctx, id)
	if stored.Score != 20 || stored.Status != "graded" {
		t.Fatalf("regraded attempt = %+v", stored)
	}
}

func TestAssessmentGradingFailureKeepsAnswersAndCanRetry(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "失败重试", "durationMinutes": 10,
		"items": []map[string]any{
			{"kind": "short", "prompt": "简答", "answer": "参考", "rubric": []string{"要点"}, "points": 10},
			{"kind": "choice", "prompt": "选择", "options": []string{"a", "b"}, "answer": "A", "points": 10},
		},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "我的简答"})

	installAssessmentHost(t, service, func(assessmentHostCall) (json.RawMessage, error) {
		return nil, errors.New("upstream model timeout")
	})
	value, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("submit transport error: %v", err)
	}
	if ok, _ := dshMap(dshMap(value)["job"])["status"].(string); ok == "completed" {
		t.Fatalf("failed grading reported completed job: %#v", value)
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	if attempt.Status != "grading_failed" || attempt.Error == "" || dshString(attempt.Answers, "q-1") != "我的简答" {
		t.Fatalf("failed attempt = %+v", attempt)
	}
	if attempt.GradedBy != "auto" || attempt.Grades["q-2"].Points != 0 || attempt.Grades["q-2"].NeedsReview {
		t.Fatalf("unanswered objective item must keep its deterministic zero grade: %+v", attempt.Grades)
	}
	if attempt.Grades["q-1"].Points != 0 || !attempt.Grades["q-1"].NeedsReview || attempt.GradedBy != "auto" {
		t.Fatalf("subjective grade should be pending review: %+v", attempt.Grades)
	}

	// Retry: the grader returns partial JSON; skipped items get zeros flagged for review.
	installAssessmentHost(t, service, func(assessmentHostCall) (json.RawMessage, error) {
		return json.RawMessage(`{"text":"{\"grades\":[{\"itemId\":\"q-1\",\"points\":7,\"feedback\":\"要点基本答到\"}],\"feedback\":\"部分评分\"}"}`), nil
	})
	if _, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id})); err != nil {
		t.Fatalf("retry submit: %v", err)
	}
	attempt, _ = service.store.GetAssessmentAttempt(ctx, id)
	if attempt.Status != "graded" || attempt.Score != 7 || !attempt.Grades["q-2"].NeedsReview || attempt.Grades["q-1"].Points != 7 {
		t.Fatalf("retry attempt = %+v", attempt)
	}
}

func TestAssessmentAgentFailureWithoutGradesIsRetryableNotFakeGraded(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "空回复失败", "durationMinutes": 10,
		"items": []map[string]any{
			{"kind": "choice", "prompt": "选择", "options": []string{"a", "b"}, "answer": "A", "points": 10},
			{"kind": "short", "prompt": "简答", "answer": "参考", "rubric": []string{"要点"}, "points": 10},
		},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "A"})
	installAssessmentHost(t, service, func(assessmentHostCall) (json.RawMessage, error) {
		return json.RawMessage(`{"text":"我没法判卷","model":"demo"}`), nil
	})
	value, err := service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("submit transport error: %v", err)
	}
	if status := dshString(dshMap(dshMap(value)["job"]), "status"); status == "completed" {
		t.Fatalf("missing agent grades was reported completed: %#v", value)
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	if attempt.Status != "grading_failed" || attempt.Error == "" {
		t.Fatalf("missing grades attempt = %+v", attempt)
	}
	if dshString(dshMap(attempt.Answers), "q-1") != "A" {
		t.Fatalf("answers lost after grading failure: %+v", attempt.Answers)
	}
	if attempt.Grades["q-1"].Points != 10 || !attempt.Grades["q-1"].Correct || attempt.Grades["q-1"].GradedBy != "auto" {
		t.Fatalf("objective pre-grade lost: %+v", attempt.Grades)
	}
	if attempt.Grades["q-2"].NeedsReview != true || attempt.Grades["q-2"].Points != 0 || attempt.GradedBy != "auto" || attempt.Score != 10 {
		t.Fatalf("subjective fallback must be pending review with objective-only score: %+v score=%v", attempt.Grades, attempt.Score)
	}
	storedExam, _ := service.store.GetAssessment(ctx, id)
	report := assessmentReport(storedExam, attempt)
	if report["degraded"] != true || report["passed"] != false || dshString(report, "notice") == "" {
		t.Fatalf("degraded report shape = %#v", report)
	}
}

func TestAssessmentDSHRoutesRoundTripJobShape(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	created := dshObject(t, service, "assessment/create", map[string]any{
		"title": "DSH 形状测试", "durationMinutes": 25,
		"items": []map[string]any{{"kind": "choice", "prompt": "2+2?", "options": []string{"3", "4"}, "answer": "B", "points": 5}},
	})
	examID := dshString(dshMap(created["exam"]), "id")
	if !strings.HasPrefix(examID, "exm_") {
		t.Fatalf("assessment/create id = %q", examID)
	}
	list := dshObject(t, service, "assessment/list", map[string]any{})
	if len(dshSlice(list["exams"])) != 1 {
		t.Fatalf("assessment/list = %#v", list)
	}
	started := dshObject(t, service, "assessment/start", map[string]any{"examId": examID})
	if dshString(dshMap(started["attempt"]), "status") != "in_progress" {
		t.Fatalf("assessment/start = %#v", started)
	}
	dshObject(t, service, "assessment/answer", map[string]any{"examId": examID, "itemId": "q-1", "answer": "B"})
	installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		if call.Method != "run" {
			return nil, errors.New("expected agent.run")
		}
		_, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": examID, "grades": []map[string]any{{"itemId": "q-1", "points": 5}}}))
		if err != nil {
			return nil, err
		}
		return json.RawMessage(`{"text":"判卷完成","model":"demo"}`), nil
	})
	submitted := dshObject(t, service, "assessment/submit", map[string]any{"examId": examID})
	job := dshMap(submitted["job"])
	if dshString(job, "status") != "done" {
		t.Fatalf("assessment/submit job = %#v", submitted)
	}
	result := dshMap(job["result"])
	attempt := dshMap(result["attempt"])
	if dshString(attempt, "status") != "graded" || dshFloat(attempt, "score") != 5 || dshString(dshMap(result["exam"]), "id") != examID {
		t.Fatalf("assessment/submit result = %#v", result)
	}
	// A refresh follows job/get and must get the same result shape.
	got := dshObject(t, service, "job/get", map[string]any{"id": dshString(job, "id")})
	if dshString(got, "status") != "done" || dshFloat(dshMap(dshMap(got["result"])["attempt"]), "score") != 5 {
		t.Fatalf("job/get assessment result = %#v", got)
	}
}

func TestAssessmentGradingCallbackRequiresMatchingAttempt(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "attempt guard", "items": []map[string]any{{"kind": "choice", "prompt": "q", "options": []string{"a", "b"}, "answer": "A", "points": 5}},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "A"})
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	_, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": id, "attemptId": "att-wrong", "grades": []map[string]any{{"itemId": "q-1", "points": 5}}}))
	if err == nil {
		t.Fatal("grades for mismatched attempt were accepted")
	}
	mustSucceed(t, service, "teacher.exam_submit_grades", map[string]any{"examId": id, "attemptId": attempt.ID, "grades": []map[string]any{{"itemId": "q-1", "points": 5}}})
	stored, _ := service.store.GetAssessmentAttempt(ctx, id)
	if stored.Status != "graded" || stored.Score != 5 {
		t.Fatalf("graded attempt = %+v", stored)
	}
}

func TestAssessmentExpiredAttemptAutoSubmitsAndDSHShapes(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	exam := createTestAssessment(t, service, map[string]any{
		"title": "过期自动交卷", "durationMinutes": 5,
		"items": []map[string]any{{"kind": "choice", "prompt": "q", "options": []string{"a", "b"}, "answer": "A", "points": 5}},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	clock = clock.Add(20 * time.Minute)
	installAssessmentHost(t, service, func(assessmentHostCall) (json.RawMessage, error) {
		_, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": id, "grades": []map[string]any{{"itemId": "q-1", "points": 5}}}))
		if err != nil {
			return nil, err
		}
		return json.RawMessage(`{"text":"ok"}`), nil
	})
	value := dshValue(t, service, "assessment/start", map[string]any{"examId": id})
	attemptAfter := dshMap(dshMap(value)["attempt"])
	if attemptAfter["status"] != "graded" {
		t.Fatalf("expired start did not auto-submit: %#v", value)
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	if !attempt.AutoSubmitted || attempt.Status != "graded" {
		t.Fatalf("auto submitted attempt = %+v", attempt)
	}
	// DSH list returns DSH ids.
	listResult := dshValue(t, service, "assessment/list", map[string]any{})
	list := dshSlice(listResult)
	if len(list) == 0 {
		list = dshSlice(dshMap(listResult)["exams"])
	}
	if len(list) != 1 || !strings.HasPrefix(dshString(dshMap(list[0]), "id"), "exm_") {
		t.Fatalf("dsh assessment list = %#v", listResult)
	}
}

func TestAssessmentObjectiveEdgeCasesAndGradeDedup(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	exam := createTestAssessment(t, service, map[string]any{
		"title": "客观题边界", "durationMinutes": 10,
		"items": []map[string]any{
			{"kind": "blank", "prompt": "水的化学式", "answer": []string{"H2O"}, "points": 4},
			{"kind": "blank", "prompt": "氧的元素符号", "answer": []string{"O"}, "points": 4},
			{"kind": "choice", "prompt": "选择", "options": []string{"甲", "乙"}, "answer": "A", "points": 5},
			{"kind": "multi", "prompt": "多选", "options": []string{"甲", "乙", "丙"}, "answer": []string{"A", "C"}, "points": 6},
			{"kind": "order", "prompt": "排序", "options": []string{"甲", "乙", "丙"}, "answer": []string{"A", "C", "B"}, "points": 7},
			{"kind": "number", "prompt": "数值", "answer": 3.14, "tolerance": 0.01, "points": 9},
		},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-1", "answer": "错误答案"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-2", "answer": "o"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-3", "answer": "B"})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-4", "answer": []string{"A"}})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-5", "answer": []string{"A", "C", "B"}})
	mustSucceed(t, service, "teacher.assessment_answer", map[string]any{"examId": id, "itemId": "q-6", "answer": "3.15"})

	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	value, _ := service.store.GetAssessment(ctx, id)
	grades := assessmentObjectiveGrades(value, attempt)
	if grades["q-1"] != 0 {
		t.Fatalf("wrong blank answer was accepted: %v", grades["q-1"])
	}
	if grades["q-2"] != 4 {
		t.Fatalf("case-insensitive blank answer = %v", grades["q-2"])
	}
	if grades["q-3"] != 0 {
		t.Fatalf("wrong choice scored: %v", grades["q-3"])
	}
	if grades["q-4"] != 3 {
		t.Fatalf("incomplete multi should get deterministic partial credit: %v", grades["q-4"])
	}
	if grades["q-5"] != 7 {
		t.Fatalf("correct ordering = %v", grades["q-5"])
	}
	if grades["q-6"] != 9 {
		t.Fatalf("within tolerance number = %v", grades["q-6"])
	}

	// Duplicate itemIds in one grading payload must not double count.
	duplicate := []map[string]any{
		{"itemId": "q-1", "points": 4},
		{"itemId": "q-1", "points": 2, "feedback": "revised"},
		{"itemId": "q-2", "points": 4},
		{"itemId": "q-5", "points": 7},
	}
	_, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": id, "attemptId": attempt.ID, "grades": duplicate, "feedback": "ok"}))
	if err != nil {
		t.Fatalf("submit grades: %v", err)
	}
	graded, _ := service.store.GetAssessmentAttempt(ctx, id)
	if graded.Score != 13 || graded.Grades["q-1"].Points != 2 || graded.Grades["q-1"].Feedback != "revised" {
		t.Fatalf("duplicate grade handling = score %v grades %#v", graded.Score, graded.Grades)
	}
}

func TestAssessmentCannotMutateWhileSittingAndExpiredAnswerAutoGrades(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	exam := createTestAssessment(t, service, map[string]any{
		"title": "作答中保护", "durationMinutes": 5,
		"items": []map[string]any{{"kind": "choice", "prompt": "q", "options": []string{"a", "b"}, "answer": "A", "points": 5}},
	})
	id := dshString(exam, "id")
	mustSucceed(t, service, "teacher.assessment_start", map[string]any{"examId": id})

	if _, err := service.Handle(ctx, "teacher.assessment_update", mustRaw(map[string]any{"examId": id, "title": "改不了"})); err == nil {
		t.Fatal("in-progress exam was editable")
	}
	if _, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id, "count": 1})); err == nil {
		t.Fatal("in-progress exam was regenerable")
	}
	if _, err := service.Handle(ctx, "teacher.exam_submit_items", mustRaw(map[string]any{"examId": id, "items": []map[string]any{{"kind": "short", "prompt": "x", "answer": "y", "points": 1}}})); err == nil {
		t.Fatal("in-progress exam items were overwritable")
	}

	clock = clock.Add(10 * time.Minute)
	installAssessmentHost(t, service, func(assessmentHostCall) (json.RawMessage, error) {
		_, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(map[string]any{"examId": id, "grades": []map[string]any{{"itemId": "q-1", "points": 0}}}))
		if err != nil {
			return nil, err
		}
		return json.RawMessage(`{"text":"ok"}`), nil
	})
	if _, err := service.Handle(ctx, "teacher.assessment_answer", mustRaw(map[string]any{"examId": id, "itemId": "q-1", "answer": "A"})); err == nil {
		t.Fatal("expired answer was accepted")
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	if !attempt.AutoSubmitted || attempt.Status != "graded" || attempt.Score != 0 {
		// No answer was persisted before the deadline; the auto-grade must still run.
		t.Fatalf("expired answer did not auto-submit and grade: %+v", attempt)
	}
}
