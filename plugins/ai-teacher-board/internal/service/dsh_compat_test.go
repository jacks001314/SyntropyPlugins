package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/exam"
	"testing"
	"time"
)

func callDSH(t *testing.T, service *Service, endpoint string, payload map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"endpoint": endpoint, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Handle(context.Background(), "teacher.dsh", raw)
	if err != nil {
		t.Fatalf("dsh %s handle: %v", endpoint, err)
	}
	encoded, _ := json.Marshal(value)
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("decode dsh %s: %v", endpoint, err)
	}
	return out
}

func dshValue(t *testing.T, service *Service, endpoint string, payload map[string]any) any {
	t.Helper()
	out := callDSH(t, service, endpoint, payload)
	if out["ok"] != true {
		t.Fatalf("dsh %s failed: %v", endpoint, out["error"])
	}
	return out["value"]
}

func dshObject(t *testing.T, service *Service, endpoint string, payload map[string]any) map[string]any {
	t.Helper()
	return dshMap(dshValue(t, service, endpoint, payload))
}

func TestDSHIDsRoundTrip(t *testing.T) {
	for _, id := range []string{"crs-0123456789abcdef", "les-abcdef1234567890", "exm-0123456789abcdef", "ppr-0123456789abcdef"} {
		converted := dshID("course", id)
		if !dshAllowedID.MatchString(converted) {
			t.Fatalf("dshID(%q) = %q does not match DSH pattern", id, converted)
		}
	}
	if got := dshID("course", "crs_abcdef"); got != "crs_abcdef" {
		t.Fatalf("DSH id should be kept untouched, got %q", got)
	}
}

func TestDSHSettingsNeverStoreKeys(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	settings := dshObject(t, service, "settings/get", map[string]any{})
	if settings["voiceEngine"] != "browser" || settings["ttsProvider"] != "openai" {
		t.Fatalf("unexpected default settings: %#v", settings)
	}
	if fields := dshMap(settings["fields"]); fields == nil || dshMap(fields["tts"]) != nil {
		// fields is a map of provider → array; check it is non-empty.
		if len(dshMap(settings["fields"])) == 0 {
			t.Fatalf("fields missing: %#v", settings["fields"])
		}
	}
	saved := dshObject(t, service, "settings/save", map[string]any{"settings": map[string]any{
		"voiceEngine": "browser", "textSize": "large", "boardTheme": "dark", "voiceRate": 1.25,
	}})
	if saved["textSize"] != "large" || saved["boardTheme"] != "dark" {
		t.Fatalf("settings/save did not persist: %#v", saved)
	}
	result := callDSH(t, service, "settings/set-key", map[string]any{"provider": "openai", "key": "sk-should-never-be-stored"})
	if result["ok"] == true {
		t.Fatalf("settings/set-key must not succeed in this build: %#v", result)
	}
	state, err := service.getDSHState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(state)
	if strings.Contains(string(encoded), "sk-should-never-be-stored") {
		t.Fatalf("secret key leaked into compat state: %s", encoded)
	}
	if keys := dshMap(saved["keys"]); keys == nil || dshBool(keys, "openai") {
		t.Fatalf("keys must report false when no key is stored: %#v", saved["keys"])
	}
}

func TestDSHProfilePlanAndReview(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	profile := dshObject(t, service, "profile/save", map[string]any{
		"name": "小明", "background": "大一", "goals": []string{"学好线代"},
		"preferences": map[string]any{"style": "visual", "pace": "normal"},
	})
	if profile["version"] != float64(2) || profile["name"] != "小明" {
		t.Fatalf("unexpected profile: %#v", profile)
	}
	kept := dshObject(t, service, "profile/keep", map[string]any{"field": "strengths", "entry": "计算细心"})
	if !strings.Contains(string(mustRaw(kept["strengths"])), "计算细心") {
		t.Fatalf("profile/keep did not add entry: %#v", kept)
	}

	plan := dshObject(t, service, "plan/get", map[string]any{"today": "2026-12-01"})
	planObject := dshMap(plan["plan"])
	if planObject["start"] != "2026-12-01" {
		t.Fatalf("plan start = %v", planObject["start"])
	}
	if len(dshSlice(plan["calendar"])) == 0 {
		t.Fatalf("plan calendar empty: %#v", plan)
	}
	added := dshObject(t, service, "plan/add-exam", map[string]any{"title": "期末", "day": "2026-12-20"})
	exams := dshSlice(added["exams"])
	if len(exams) != 1 {
		t.Fatalf("plan/add-exam exams = %#v", added["exams"])
	}
	examID := dshString(dshMap(exams[0]), "id")
	if !dshAllowedID.MatchString(examID) {
		t.Fatalf("exam id %q not DSH-shaped", examID)
	}
	removed := dshObject(t, service, "plan/remove-exam", map[string]any{"id": examID})
	if len(dshSlice(removed["exams"])) != 0 {
		t.Fatalf("plan/remove-exam left exams: %#v", removed["exams"])
	}
	checked := dshObject(t, service, "plan/settings", map[string]any{"weeklyMinutes": 600, "studyDays": []int{1, 3, 5}})
	if dshInt(dshMap(checked["settings"]), "weeklyMinutes") != 600 {
		t.Fatalf("plan/settings weeklyMinutes = %#v", checked["settings"])
	}
	exported := dshObject(t, service, "plan/calendar-export", map[string]any{"today": "2026-12-01", "time": "19:30", "weeks": 4})
	if !strings.HasPrefix(dshString(exported, "id"), "cal_") {
		t.Fatalf("calendar export id = %v", exported["id"])
	}
	review := dshObject(t, service, "review/session", map[string]any{"today": "2026-12-01"})
	if _, has := review["items"]; !has {
		t.Fatalf("review/session missing items: %#v", review)
	}
	anki := dshObject(t, service, "export/anki", map[string]any{"courseId": "", "cards": true, "missed": "none"})
	if _, has := anki["decks"]; !has {
		t.Fatalf("export/anki missing decks: %#v", anki)
	}
}

func newDSHCourse(t *testing.T, service *Service) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{
		"idempotencyKey": "dsh-course",
		"course": map[string]any{
			"title": "线性代数", "goal": "掌握向量空间", "status": "ready",
			"units": []any{map[string]any{
				"title": "向量空间", "lectures": []any{map[string]any{
					"title":   "线性组合",
					"lessons": []any{map[string]any{"title": "张成空间", "summary": "理解 span"}},
				}},
			}},
			"projects": []any{map[string]any{
				"id": "prj-1", "title": "用 SVD 压缩图片", "kind": "code", "brief": "压缩并对比误差",
				"milestones": []any{map[string]any{"id": "m1", "title": "构造矩阵"}},
				"rubric":     []any{map[string]any{"id": "r1", "criterion": "分解正确", "points": 60}},
			}},
		},
	})
	result, err := service.Handle(context.Background(), "teacher.course_create", raw)
	if err != nil {
		t.Fatalf("course_create: %v", err)
	}
	object := dshMap(result)
	return dshString(object, "id")
}

func TestDSHCourseLessonProjectFlow(t *testing.T) {
	service, _ := newTestService(t)
	goCourse := newDSHCourse(t, service)

	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	if len(list) != 1 {
		t.Fatalf("course/list = %#v", list)
	}
	courseID := dshString(dshMap(list[0]), "id")
	if !dshAllowedID.MatchString(courseID) {
		t.Fatalf("course id %q not DSH-shaped", courseID)
	}
	detail := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	courseObject := dshMap(detail["course"])
	units := dshSlice(courseObject["units"])
	if len(units) != 1 {
		t.Fatalf("course/get units = %#v", units)
	}
	lesson := dshMap(dshMap(units[0])["lectures"].([]any)[0])
	lessonEntry := dshMap(dshSlice(lesson["lessons"])[0])
	lessonID := dshString(lessonEntry, "id")

	lessonDetail := dshObject(t, service, "lesson/get", map[string]any{"courseId": courseID, "lessonId": lessonID})
	if dshString(dshMap(lessonDetail["lesson"]), "title") == "" {
		t.Fatalf("lesson/get missing lesson: %#v", lessonDetail)
	}
	position := dshObject(t, service, "lesson/position", map[string]any{"courseId": courseID, "lessonId": lessonID, "stepIndex": 2})
	if position["ok"] != true {
		t.Fatalf("lesson/position: %#v", position)
	}
	completed := dshObject(t, service, "lesson/complete", map[string]any{"courseId": courseID, "lessonId": lessonID})
	if _, has := completed["recommendation"]; !has {
		t.Fatalf("lesson/complete: %#v", completed)
	}

	project := dshObject(t, service, "project/get", map[string]any{"courseId": courseID, "projectId": dshID("project", "prj-1")})
	if dshString(dshMap(project["project"]), "title") == "" {
		t.Fatalf("project/get: %#v", project)
	}
	submitted := dshObject(t, service, "project/submit", map[string]any{
		"courseId": courseID, "projectId": dshID("project", "prj-1"), "notes": "完成分解与约束分析",
	})
	job := dshMap(submitted["job"])
	if job == nil || job["status"] != "done" {
		t.Fatalf("project/submit job = %#v", submitted)
	}
	result := dshMap(job["result"])
	sub := dshMap(result["submission"])
	if dshString(sub, "notes") == "" || dshMap(sub["review"]) == nil {
		t.Fatalf("project/submit result = %#v", result)
	}
	projectAfter := dshObject(t, service, "project/get", map[string]any{"courseId": courseID, "projectId": dshID("project", "prj-1")})
	if len(dshSlice(projectAfter["submissions"])) != 1 {
		t.Fatalf("project/get submissions after submit = %#v", projectAfter["submissions"])
	}
	_ = goCourse
}

func TestDSHExamAndPaperFlow(t *testing.T) {
	service, _ := newTestService(t)
	courseID := newDSHCourse(t, service)
	service.now = func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }

	added := dshObject(t, service, "plan/add-exam", map[string]any{"title": "线代期末", "day": "2026-12-20", "courseId": courseID})
	exams := dshSlice(added["exams"])
	if len(exams) != 1 {
		t.Fatalf("plan/add-exam = %#v", added)
	}
	examID := dshString(dshMap(exams[0]), "id")
	view := dshObject(t, service, "exam/get", map[string]any{"examId": examID})
	if dshString(dshMap(view["exam"]), "title") != "线代期末" {
		t.Fatalf("exam/get = %#v", view)
	}
	if view["structure"] != nil {
		t.Fatalf("exam/get should start without a structure")
	}
	structureJob := dshObject(t, service, "exam/structure", map[string]any{"examId": examID})
	if dshString(dshMap(structureJob["job"]), "status") != "done" {
		t.Fatalf("exam/structure job = %#v", structureJob)
	}
	viewAfter := dshObject(t, service, "exam/get", map[string]any{"examId": examID})
	if dshMap(viewAfter["structure"]) == nil {
		t.Fatalf("exam/structure did not persist: %#v", viewAfter)
	}

	// Create a mock paper directly in storage, as generation requires the host model.
	goExamID, _ := service.resolveExamID(context.Background(), examID)
	goPaper, err := service.store.CreatePaper(context.Background(), exam.Paper{
		ExamID: goExamID, CourseID: serviceCourseID(t, service, courseID), Title: "模拟卷一", RequestedMinutes: 30,
		Items: []exam.Item{
			{ID: "q-1", Kind: "choice", Prompt: "二维向量是？", Options: []string{"1", "(1,2)", "x", "空集"}, Answer: float64(1), Points: 50},
			{ID: "q-2", Kind: "number", Prompt: "2+2", Answer: float64(4), Points: 50},
		},
	}, service.now())
	if err != nil {
		t.Fatal(err)
	}
	paperView := dshObject(t, service, "paper/get", map[string]any{"examId": examID, "paperId": dshID("paper", goPaper.ID)})
	paperObject := dshMap(paperView["paper"])
	if dshString(paperObject, "id") == "" || len(dshSlice(paperObject["sections"])) != 1 {
		t.Fatalf("paper/get = %#v", paperView)
	}
	// Start a sitting.
	saved := dshObject(t, service, "paper/save", map[string]any{
		"examId": examID, "paperId": dshString(paperObject, "id"), "mode": "screen", "clockMs": 0, "answers": map[string]any{},
	})
	if dshMap(saved["attempt"]) == nil {
		t.Fatalf("paper/save = %#v", saved)
	}
	dshObject(t, service, "paper/save", map[string]any{
		"examId": examID, "paperId": dshString(paperObject, "id"), "mode": "screen", "clockMs": 1000,
		"answers": map[string]any{"q1": map[string]any{"response": "b", "flagged": false}, "q2": map[string]any{"response": "4"}},
	})
	handed := dshObject(t, service, "paper/hand-in", map[string]any{"examId": examID, "paperId": dshString(paperObject, "id")})
	job := dshMap(handed["job"])
	result := dshMap(job["result"])
	attempt := dshMap(result["attempt"])
	if attempt == nil || dshMap(attempt["grades"]) == nil {
		t.Fatalf("paper/hand-in result = %#v", handed)
	}
	score := dshMap(attempt["score"])
	if score["points"] != float64(100) {
		t.Fatalf("paper/hand-in score = %#v", score)
	}
	again := dshObject(t, service, "paper/get", map[string]any{"examId": examID, "paperId": dshString(paperObject, "id")})
	if dshMap(again["attempt"]) == nil {
		t.Fatalf("paper/get after hand-in lost attempt: %#v", again)
	}

	// exam/for-course
	ahead := dshObject(t, service, "exam/for-course", map[string]any{"courseId": courseID, "today": "2026-12-01"})
	if len(dshSlice(ahead["exams"])) != 1 {
		t.Fatalf("exam/for-course = %#v", ahead)
	}
}

func serviceCourseID(t *testing.T, service *Service, dshCourse string) string {
	t.Helper()
	goID, err := service.resolveCourseID(context.Background(), dshCourse)
	if err != nil {
		t.Fatal(err)
	}
	return goID
}

func TestDSHDispatchCoversAllFrontendEndpoints(t *testing.T) {
	service, _ := newTestService(t)
	endpoints := []string{
		"course/list", "course/get", "course/start", "course/intake", "course/save-blueprint",
		"course/confirm", "course/revise", "course/proposal-apply", "course/proposal-discard",
		"course/skeleton-save", "course/skeleton-revise", "course/expand", "course/rework-lesson", "course/bridge-lesson", "course/toc-lesson", "course/toc-fill", "course/add-materials",
		"course/toc", "course/toc-skip", "course/update", "course/remove", "course/export",
		"course/import", "course/card-session", "course/card-review", "course/card-take-back",
		"lesson/get", "lesson/prepare", "lesson/ask", "lesson/reexplain", "lesson/challenge",
		"lesson/correct", "lesson/grade", "lesson/record", "lesson/complete", "lesson/position",
		"lesson/start-anyway", "lesson/handout", "lesson/practice",
		"unit/sheet", "unit/sheet-layout", "unit/quiz", "unit/cards", "concept/drill",
		"material/upload", "material/url", "material/list", "material/search", "material/get",
		"material/rename", "material/remove", "material/remove-many", "material/usage",
		"material/move", "material/digest", "material/books", "material/locate", "material/places",
		"material/place-text", "material/attach-original", "material/drop-original",
		"folder/list", "folder/create", "folder/rename", "folder/remove",
		"studio/sheet", "studio/notes", "studio/cards", "studio/quiz",
		"items/list", "items/get", "items/remove", "items/sheet-layout", "items/card-review",
		"items/card-take-back", "assist/ask", "short/make",
		"picture/upload", "picture/discard", "picture/get", "picture/keep",
		"profile/get", "profile/save", "profile/clear", "profile/forget", "profile/keep",
		"plan/get", "plan/check", "plan/uncheck", "plan/settings", "plan/add-exam",
		"plan/remove-exam", "plan/calendar-export", "review/session",
		"settings/get", "settings/save", "settings/set-key", "settings/clear-key",
		"models/list", "plugin/version", "plugin/update", "tts/speak", "speech/status",
		"speech/transcribe", "export/anki", "samples/list", "samples/import",
		"exam/get", "exam/requirements", "exam/structure", "exam/save-structure", "exam/revise",
		"exam/proposal-apply", "exam/proposal-discard", "exam/paper", "exam/mistake-round",
		"exam/mistake-answer", "exam/for-course",
		"paper/get", "paper/save", "paper/hand-in", "paper/regrade", "paper/delete",
		"project/get", "project/open", "project/submit",
		"assessment/list", "assessment/get", "assessment/create", "assessment/update", "assessment/delete",
		"assessment/generate", "assessment/start", "assessment/answer", "assessment/submit",
		"assessment/regrade", "assessment/reset",
		"item/take-back", "item/challenge", "item/explain", "quote/explain",
	}
	for _, endpoint := range endpoints {
		raw, _ := json.Marshal(map[string]any{"endpoint": endpoint, "payload": map[string]any{}})
		value, err := service.Handle(context.Background(), "teacher.dsh", raw)
		if err != nil {
			t.Fatalf("%s returned transport error: %v", endpoint, err)
		}
		encoded := string(mustRaw(value))
		if strings.Contains(encoded, `"code":"aha-tutor/unsupported"`) && endpoint != "settings/set-key" && endpoint != "tts/speak" && endpoint != "speech/transcribe" && endpoint != "samples/import" {
			t.Fatalf("%s reported unsupported: %s", endpoint, encoded)
		}
	}
}

// A small host model double for the DSH crafting flows added after the first
// port: skeleton revisions, lesson rework and bridge, and textbook TOC fill.
func installDSHHost(t *testing.T, service *Service, replies []string) *[]chatHostCall {
	t.Helper()
	calls := []chatHostCall{}
	host := &craftTestHost{t: t, calls: &calls, replies: replies}
	host.install(service)
	return &calls
}

func TestDSHSkeletonReviseAndTOCFill(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	raw, marshalErr := json.Marshal(map[string]any{
		"idempotencyKey": "dsh-system",
		"course": map[string]any{
			"title": "系统学习线代", "goal": "系统掌握线代", "status": "skeleton",
			"skeleton": []any{
				map[string]any{"title": "向量与空间", "summary": "基础", "lessons": 3},
				map[string]any{"title": "特征值与 SVD", "summary": "应用", "lessons": 2},
			},
			"settings": map[string]any{"size": "system", "weeklyMinutes": 180},
			"projects": []any{map[string]any{"title": "综合项目", "kind": "practice", "brief": "综合应用"}},
		},
	})
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if _, err := service.Handle(ctx, "teacher.course_create", raw); err != nil {
		t.Fatalf("course_create: %v", err)
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	if len(list) != 1 {
		t.Fatalf("course/list = %#v", list)
	}
	courseID := dshString(dshMap(list[0]), "id")
	detail := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	courseMap := dshMap(detail["course"])
	if courseMap["status"] != "skeleton" || len(dshSlice(dshMap(courseMap["skeleton"])["units"])) != 2 {
		t.Fatalf("system course not exposed as skeleton: %#v", courseMap)
	}
	units := dshSlice(dshMap(courseMap["skeleton"])["units"])
	changed := cloneAnyMap(dshMap(units[0]))
	changed["title"] = "向量空间基础"
	changed["lessons"] = 4
	saved := dshObject(t, service, "course/skeleton-save", map[string]any{
		"courseId": courseID, "skeleton": map[string]any{
			"title": "系统学习线代", "units": []any{changed, units[1]},
		},
	})
	if dshString(dshMap(saved["course"]), "status") != "skeleton" {
		t.Fatalf("skeleton-save = %#v", saved)
	}
	// Revise the skeleton; the proposal must expose title/lessons so the
	// skeleton diff is non-empty and previewed before applying.
	installDSHHost(t, service, []string{
		`{"title":"系统学习线代（精简）","units":[{"title":"向量空间基础","summary":"基础","lectures":[{"title":"向量","lessons":[{"title":"线性组合","summary":"a","concepts":["线性组合"],"estMinutes":18}]}]},{"title":"特征值与 SVD","summary":"应用","lectures":[{"title":"谱分解","lessons":[{"title":"特征值","summary":"b","concepts":["特征值"],"estMinutes":20},{"title":"SVD","summary":"c","concepts":["SVD"],"estMinutes":20}]}]}],"projects":[{"title":"综合项目","kind":"practice","brief":"综合应用","unitIndex":1}]}`,
	})
	revised := dshObject(t, service, "course/skeleton-revise", map[string]any{
		"courseId": courseID, "instruction": "把向量单元讲数改为 4",
		"skeleton": map[string]any{"title": "系统学习线代", "units": []any{changed, units[1]}},
	})
	if dshString(dshMap(revised["job"]), "status") != "done" {
		t.Fatalf("skeleton-revise job = %#v", revised)
	}
	afterRevise := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	proposal := dshMap(afterRevise["proposal"])
	if proposal == nil {
		t.Fatalf("course/get missing proposal: %#v", afterRevise)
	}
	if proposal["instruction"] != "把向量单元讲数改为 4" {
		t.Fatalf("proposal instruction = %v", proposal["instruction"])
	}
	proposalSkeleton := dshMap(proposal["skeleton"])
	proposalUnits := dshSlice(proposalSkeleton["units"])
	if len(proposalUnits) != 2 || dshInt(dshMap(proposalUnits[0]), "lessons") == 0 {
		t.Fatalf("skeleton proposal units = %#v", proposalUnits)
	}
	if dshString(dshMap(proposalUnits[0]), "title") == dshString(dshMap(units[0]), "title") {
		t.Fatalf("skeleton proposal did not carry the revised title: %#v", proposalUnits[0])
	}
	applied := dshObject(t, service, "course/proposal-apply", map[string]any{"courseId": courseID})
	if applied["ok"] != true {
		t.Fatalf("proposal-apply = %#v", applied)
	}
	afterApply := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	if afterApply["proposal"] != nil {
		t.Fatalf("proposal survived apply: %#v", afterApply["proposal"])
	}
	afterCourse := dshMap(afterApply["course"])
	if afterCourse["status"] != "ready" {
		// Go apply resets a revised skeleton to blueprint; either way the
		// revision must now be the live outline.
		if afterCourse["status"] != "blueprint" {
			t.Fatalf("proposal-apply status = %v", afterCourse["status"])
		}
	}
	if len(dshSlice(afterCourse["units"])) == 0 {
		t.Fatalf("applied skeleton produced no outline units: %#v", afterCourse)
	}
}

func cloneAnyMap(source map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range source {
		out[key] = value
	}
	return out
}

func TestDSHCourseReworkBridgeAndTOCFill(t *testing.T) {
	service, _ := newTestService(t)
	calls := installDSHHost(t, service, []string{
		`{"lessons":[{"title":"张成空间（上）","summary":"定义","objectives":["理解张成"],"concepts":["张成"],"estMinutes":15},{"title":"张成空间（下）","summary":"例子","objectives":["举例"],"concepts":["生成集"],"estMinutes":15}]}`,
		`{"title":"先修补：线性组合","summary":"补基础","objectives":["会算线性组合"],"concepts":["线性组合"],"estMinutes":12,"depth":"intuition"}`,
		`{"title":"张成空间与基","summary":"从教材写一讲","objectives":["理解基"],"concepts":["基"],"estMinutes":18,"depth":"definition"}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
		`{"lessons":[{"title":"线性无关","summary":"独立性","objectives":["判断独立性"],"concepts":["线性无关"],"estMinutes":18}]}`,
	})
	_ = calls
	goCourse := newDSHCourse(t, service)
	courseID := dshID("course", goCourse)
	detail := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	courseMap := dshMap(detail["course"])
	units := dshSlice(courseMap["units"])
	unitMap := dshMap(units[0])
	lectureMap := dshMap(dshSlice(unitMap["lectures"])[0])
	lessonMap := dshMap(dshSlice(lectureMap["lessons"])[0])
	lessonID := dshString(lessonMap, "id")

	rework := dshObject(t, service, "course/rework-lesson", map[string]any{
		"courseId": courseID, "lesson": lessonMap, "unitTitle": dshString(unitMap, "title"),
		"lectureTitle": dshString(lectureMap, "title"), "mode": "split",
	})
	reworked := dshSlice(rework["lessons"])
	if len(reworked) != 2 || dshString(dshMap(reworked[0]), "title") == "" {
		t.Fatalf("rework-lesson = %#v", rework)
	}
	bridge := dshObject(t, service, "course/bridge-lesson", map[string]any{
		"courseId": courseID, "lessonId": lessonID, "idea": "线性组合",
	})
	if dshString(dshMap(bridge["lesson"]), "title") == "" {
		t.Fatalf("bridge-lesson = %#v", bridge)
	}

	// Upload a text material with headings; its outline must have chunk
	// ranges so the frontend can compare coverage.
	materialJob := dshObject(t, service, "material/upload", map[string]any{
		"name": "线代讲义.txt", "base64": base64.StdEncoding.EncodeToString([]byte("# 第一章 向量空间\n向量空间由向量组成。\n\n# 第二章 线性变换\n线性变换保持线性结构。")),
	})
	material := dshMap(dshMap(materialJob["job"])["result"])
	if inner := dshMap(material["material"]); inner != nil {
		material = inner
	}
	materialID := dshString(material, "id")
	toc := dshObject(t, service, "course/toc", map[string]any{"courseId": courseID})
	_ = toc
	// The course has no attached material yet: attach it via course/update
	// (materials are part of the course blueprint).
	rawCourse := dshObject(t, service, "course/update", map[string]any{"courseId": courseID, "title": "线性代数"})
	_ = rawCourse
	// Attach the material directly through the host so the TOC path has an
	// outline to work from.
	goID := serviceCourseID(t, service, courseID)
	raw, err := service.store.GetCourse(context.Background(), goID)
	if err != nil {
		t.Fatal(err)
	}
	raw.Materials = []course.Material{{ID: serviceCourseIDMaterial(t, service, materialID), Title: "线代讲义", Kind: "text", Summary: "讲义"}}
	if err := raw.Normalize(); err != nil {
		t.Fatal(err)
	}
	if _, err := service.store.UpdateCourse(context.Background(), raw, service.now()); err != nil {
		t.Fatal(err)
	}
	toc = dshObject(t, service, "course/toc", map[string]any{"courseId": courseID})
	materials := dshSlice(toc["materials"])
	if len(materials) != 1 {
		t.Fatalf("course/toc materials = %#v", toc)
	}
	outline := dshMap(dshMap(materials[0])["outline"])
	entries := dshSlice(outline["entries"])
	if len(entries) != 2 || dshInt(dshMap(entries[0]), "first") < 1 || dshInt(dshMap(entries[0]), "last") < dshInt(dshMap(entries[0]), "first") {
		t.Fatalf("material outline entries = %#v", entries)
	}
	tocLesson := dshObject(t, service, "course/toc-lesson", map[string]any{"courseId": courseID, "materialId": materialID, "n": 1})
	if dshString(dshMap(tocLesson["lesson"]), "title") == "" {
		t.Fatalf("toc-lesson = %#v", tocLesson)
	}
	fill := dshObject(t, service, "course/toc-fill", map[string]any{
		"courseId": courseID, "sections": []any{map[string]any{"materialId": materialID, "n": 1}, map[string]any{"materialId": materialID, "n": 2}},
	})
	if dshString(dshMap(fill["job"]), "status") != "done" {
		t.Fatalf("toc-fill job = %#v", fill)
	}
	after := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	afterUnits := dshSlice(dshMap(after["course"])["units"])
	lessonCount := 0
	for _, unit := range afterUnits {
		for _, lecture := range dshSlice(dshMap(unit)["lectures"]) {
			lessonCount += len(dshSlice(dshMap(lecture)["lessons"]))
		}
	}
	if lessonCount < 3 {
		t.Fatalf("toc-fill did not add lessons (have %d): %#v", lessonCount, afterUnits)
	}
}

func serviceCourseIDMaterial(t *testing.T, service *Service, materialDSHID string) string {
	t.Helper()
	goID, err := service.resolveMaterialID(context.Background(), materialDSHID)
	if err != nil {
		t.Fatal(err)
	}
	return goID
}
