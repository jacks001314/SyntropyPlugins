package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai_teacher_board/internal/exam"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

// The exam page transcribes an uploaded PDF with pdf.js and posts the layout
// plus cropped figures. The agent must then read that layout (not the old
// lossy Go extraction), reference the cropped originals through media.path,
// and the report must return that path (0.6.0 dropped it, so figures never
// showed during the exam or in grading).
func TestAssessmentPdfLayoutAssetsAndPrompts(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	created := createTestAssessment(t, service, map[string]any{"title": "版面还原"})
	id := dshString(created, "id")
	pdf := syntheticPDF(t, 2, 10)
	uploaded := uploadAsChunksWithMode(t, service, "期中数学.pdf", pdf, "assessment", dshID("exam", id))
	file := dshMap(uploaded["file"])
	if dshString(file, "kind") != "pdf" || dshString(file, "extracted") != "" {
		t.Fatalf("pdf upload must not expose a lossy extracted text: %#v", file)
	}
	stored := dshString(file, "stored")

	// The raw PDF is still preserved and can be read back in parts for the
	// browser transcription (existing exams from older versions rely on this).
	part1 := dshObject(t, service, "assessment/file-part", map[string]any{"examId": id, "stored": stored, "from": 0, "to": 1024})
	head, err := dshDecodeBase64(dshString(part1, "data"))
	if err != nil || len(head) != 1024 || !strings.HasPrefix(string(head), "%PDF-") {
		t.Fatalf("file-part head = %d bytes err=%v", len(head), err)
	}
	total := int(dshInt64(part1, "total"))
	if total != len(pdf) {
		t.Fatalf("file-part total = %d want %d", total, len(pdf))
	}
	tail := dshObject(t, service, "assessment/file-part", map[string]any{"examId": id, "stored": stored, "from": total - 16, "to": total})
	tailBytes, _ := dshDecodeBase64(dshString(tail, "data"))
	if !strings.HasSuffix(string(tailBytes), "%%EOF\n") {
		t.Fatalf("file-part tail = %q", tailBytes)
	}
	for _, bad := range []map[string]any{
		{"examId": id, "stored": "../teacher.db"},
		{"examId": id, "stored": "不存在.pdf"},
		{"examId": "asm-nope", "stored": stored},
	} {
		dshExpectFailure(t, service, "assessment/file-part", bad)
	}

	// Before a layout exists the agent must get a clear refusal, never the
	// mutilated old extraction.
	before, err := service.Handle(ctx, "teacher.dsh", mustRaw(map[string]any{"endpoint": "assessment/generate", "payload": map[string]any{"examId": id}}))
	if err != nil {
		t.Fatalf("generate transport: %v", err)
	}
	if ok, _ := dshMap(before)["ok"].(bool); ok {
		t.Fatalf("pdf without layout must not generate: %#v", before)
	}
	if _, err := service.Handle(ctx, "teacher.exam_workdir_read", mustRaw(map[string]any{"examId": id, "path": stored})); err == nil || !strings.Contains(err.Error(), "版面还原") {
		t.Fatalf("reading PDF without layout err = %v", err)
	}

	// Figures + layout saved by the page.
	for name, body := range map[string]string{"fig-p2-1.jpg": "jpeg-original-1", "fig-p5-3.jpg": "jpeg-original-2"} {
		saved := dshObject(t, service, "assessment/save-asset", map[string]any{"examId": id, "name": name, "base64": base64.StdEncoding.EncodeToString([]byte(body))})
		if dshString(saved, "path") != "assets/"+name {
			t.Fatalf("save-asset = %#v", saved)
		}
	}
	for _, badName := range []string{"../x.jpg", "sub/x.jpg", "x.exe", "x.svg", ".hidden.jpg", "a b.jpg"} {
		dshExpectFailure(t, service, "assessment/save-asset", map[string]any{"examId": id, "name": badName, "base64": "aGk="})
	}
	layout := "# PDF 版面转写\n\n===== 第 2 页 =====\n6. 因式分解正确的是（ ）\nA. x^{2} + 2xy − y^{2} = ( x − y)^{2}\nD. AD=\\frac{1}{2} BC\n[原卷图 assets/fig-p2-1.jpg]\n"
	saved := dshObject(t, service, "assessment/save-layout", map[string]any{"examId": id, "stored": stored, "text": layout})
	if dshString(saved, "layout") != stored+".layout.md" {
		t.Fatalf("save-layout = %#v", saved)
	}
	asset := dshObject(t, service, "assessment/asset", map[string]any{"examId": id, "name": "assets/fig-p2-1.jpg"})
	if data, _ := dshDecodeBase64(dshString(asset, "data")); string(data) != "jpeg-original-1" || dshString(asset, "mime") != "image/jpeg" {
		t.Fatalf("asset = %#v", asset)
	}
	dshExpectFailure(t, service, "assessment/asset", map[string]any{"examId": id, "name": "../teacher.db"})

	// Workdir read of the PDF path returns the layout, and manifest names it.
	read := callValue[struct {
		Text   string `json:"text"`
		Path   string `json:"path"`
		Layout bool   `json:"layout"`
	}](t, service, "teacher.exam_workdir_read", map[string]any{"examId": id, "path": stored})
	if !read.Layout || read.Path != stored+".layout.md" || !strings.Contains(read.Text, "x^{2} + 2xy") || !strings.Contains(read.Text, "[原卷图 assets/fig-p2-1.jpg]") {
		t.Fatalf("layout read = %#v", read)
	}
	if strings.Contains(read.Text, "Page 1 line 1") {
		t.Fatalf("layout read returned the old Go extraction: %s", read.Text)
	}
	manifest, _ := os.ReadFile(filepath.Join(service.store.AssessmentWorkDir(id), "manifest.md"))
	if !strings.Contains(string(manifest), stored+".layout.md") || !strings.Contains(string(manifest), "media") {
		t.Fatalf("manifest missing layout/media guidance: %s", manifest)
	}

	// Prompt (tool path) names the layout file, forbids placeholders and asks
	// for original figures via media.
	var runPrompt, runSystem string
	calls := installAssessmentHost(t, service, func(call assessmentHostCall) (json.RawMessage, error) {
		if call.Method != "run" {
			return nil, nil
		}
		runSystem, _ = call.Params["system"].(string)
		messages, _ := call.Params["messages"].([]any)
		runPrompt = dshString(dshMap(messages[0]), "content")
		return mustRaw(map[string]any{"text": `{"items":[{"kind":"choice","prompt":"下列各式因式分解正确的是（ ）","options":["$x^2+2xy-y^2=(x-y)^2$","$(3m+1)(n-2)+2(n-2)=(3m+3)(n-2)$","$x^2-3x+2=(x+1)(x-3)$","$x^2-9=(x+3)(x-3)$"],"answer":"D","points":3,"media":[{"path":"assets/fig-p2-1.jpg","alt":"原卷图"},{"path":"assets/fig-p5-3.jpg","alt":"别的页"},{"path":"../../teacher.db","alt":"bad"}]}],"feedback":""}`, "model": "m"}), nil
	})
	generated, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if status := dshString(dshMap(dshMap(generated)["job"]), "status"); status != "completed" {
		t.Fatalf("generate job = %#v", generated)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %#v", *calls)
	}
	for _, required := range []string{stored + ".layout.md", "全部原题", "media", "assets/fig-", "禁止", "无法还原", "\\frac"} {
		if !strings.Contains(runPrompt, required) {
			t.Fatalf("generate prompt missing %q:\n%s", required, runPrompt)
		}
	}
	for _, required := range []string{"*.layout.md", "media", "x^{2}", "禁止占位", "参考答案"} {
		if !strings.Contains(runSystem, required) {
			t.Fatalf("generate system prompt missing %q", required)
		}
	}
	storedExam, _ := service.store.GetAssessment(ctx, id)
	if len(storedExam.Items) != 1 || len(storedExam.Items[0].Options) != 4 {
		t.Fatalf("stored items = %#v", storedExam.Items)
	}
	media := storedExam.Items[0].Media
	if len(media) != 1 || media[0].Path != "assets/fig-p2-1.jpg" || media[0].Alt != "原卷图" {
		t.Fatalf("media not bound to saved original figures: %#v", media)
	}
	// Student-facing view keeps media.path (the page fetches it through assessment/asset).
	public, _ := service.Handle(ctx, "teacher.assessment_get", mustRaw(map[string]any{"examId": id}))
	if !strings.Contains(string(mustRaw(public)), `"path":"assets/fig-p2-1.jpg"`) {
		t.Fatalf("student view dropped media.path: %s", mustRaw(public))
	}

	// Report keeps media.path too (previously only url/alt/caption were kept,
	// so figures vanished on the sitting/report screens).
	if _, err := service.Handle(ctx, "teacher.assessment_start", mustRaw(map[string]any{"examId": id})); err != nil {
		t.Fatalf("start: %v", err)
	}
	attempt := exam.AssessmentAttempt{
		ID: "att-test", ExamID: id, Status: "graded", Answers: map[string]any{"q-1": "D"},
		Grades: map[string]exam.AssessmentGrade{"q-1": {ItemID: "q-1", Points: 3, Max: 3, GradedBy: "agent"}},
		Score:  3, MaxScore: 3,
	}
	report := assessmentReport(storedExam, attempt)
	results := dshSlice(report["results"])
	item := dshMap(dshMap(results[0])["item"])
	if mapped := dshSlice(item["media"]); len(mapped) != 1 || dshString(dshMap(mapped[0]), "path") != "assets/fig-p2-1.jpg" {
		t.Fatalf("report dropped media.path: %#v", item["media"])
	}
	dshReport := dshAssessmentReportView(map[string]any{"results": results})
	mappedResults := dshSlice(dshMap(dshReport)["results"])
	if mapped := dshSlice(dshMap(dshMap(mappedResults[0])["item"])["media"]); len(mapped) != 1 || dshString(dshMap(mapped[0]), "path") != "assets/fig-p2-1.jpg" {
		t.Fatalf("DSH report mapping dropped media.path: %#v", mapped)
	}

	// The no-tool fallback embeds the same layout, not the old extraction.
	var chatPrompt, chatSystem string
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Method == "run" {
			return nil, errString(grantDeniedMessage)
		}
		var params map[string]any
		if err := json.Unmarshal(mustRaw(request.Params), &params); err != nil {
			t.Fatalf("decode host params: %v", err)
		}
		chatSystem, _ = params["system"].(string)
		messages, _ := params["messages"].([]any)
		chatPrompt = dshString(dshMap(messages[0]), "content")
		return mustRaw(map[string]any{"text": `{"items":[{"kind":"choice","prompt":"因式分解正确的是（ ）","options":["$a$","$b$","$c$","$d$"],"answer":"A","points":3,"media":[{"path":"assets/fig-p2-1.jpg"}]}],"feedback":""}`, "model": "chat"}), nil
	}
	_, _ = service.Handle(ctx, "teacher.assessment_reset", mustRaw(map[string]any{"examId": id}))
	if _, err := service.Handle(ctx, "teacher.assessment_generate", mustRaw(map[string]any{"examId": id})); err != nil {
		t.Fatalf("fallback generate: %v", err)
	}
	if !strings.Contains(chatPrompt, stored+".layout.md") || !strings.Contains(chatPrompt, "x^{2} + 2xy") || !strings.Contains(chatPrompt, "[原卷图 assets/fig-p2-1.jpg]") || strings.Contains(chatPrompt, "Page 1 line 1") {
		t.Fatalf("fallback prompt did not embed layout:\n%s", chatPrompt)
	}
	for _, required := range []string{"media", "原卷图", "无法还原", "版面转写记号"} {
		if !strings.Contains(chatSystem, required) {
			t.Fatalf("fallback system missing %q", required)
		}
	}
}

type testError string

func (e testError) Error() string { return string(e) }
func errString(s string) error    { return testError(s) }

// dshExpectFailure asserts the DSH gateway rejects the call with a typed error.
func dshExpectFailure(t *testing.T, service *Service, endpoint string, payload map[string]any) string {
	t.Helper()
	result, err := service.Handle(context.Background(), "teacher.dsh", mustRaw(map[string]any{"endpoint": endpoint, "payload": payload}))
	if err != nil {
		t.Fatalf("%s returned transport error instead of typed failure: %v", endpoint, err)
	}
	object := dshMap(result)
	if ok, _ := object["ok"].(bool); ok {
		t.Fatalf("%s accepted %#v: %#v", endpoint, payload, object)
	}
	return dshString(dshMap(object["error"]), "message")
}
