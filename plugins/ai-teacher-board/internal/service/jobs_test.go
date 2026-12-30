package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const testSkeletonJSON = `{"title":"线性代数系统课","subtitle":"从向量空间到特征值","emoji":"🧮","summary":"按完整学科体系建立线性代数的先修路线与真实应用。","level":"intermediate","units":[{"title":"向量空间与线性组合","summary":"建立向量空间、基与维度的直觉。","objectives":["解释线性组合与张成空间"],"points":["向量空间","线性组合","基与维数"],"lessons":2},{"title":"特征值与对角化","summary":"理解方向不变的向量与谱分解。","objectives":["求特征值并解释几何意义"],"points":["特征值","特征向量","对角化"],"lessons":2}],"projects":[{"title":"用低秩分解压缩图像","kind":"practice","brief":"把课程知识用于一个真实矩阵问题。","skills":["矩阵分解","误差分析"],"unitIndex":1,"milestones":[{"title":"构造矩阵","detail":"准备数据"}],"rubric":[{"criterion":"方法正确","points":100,"detail":"步骤完整"}]}]}`

const testUnitOneJSON = `{"lectures":[{"title":"向量与子空间","summary":"从几何出发理解空间。","lessons":[{"title":"什么是向量空间","summary":"用封闭性理解空间。","objectives":["判断集合是否构成向量空间"],"concepts":["向量空间"],"estMinutes":18,"depth":"intuition"},{"title":"线性组合与张成","summary":"用系数组合生成空间。","objectives":["写出张成空间"],"concepts":["线性组合"],"estMinutes":18,"depth":"application"}]}]}`

const testUnitTwoJSON = `{"lectures":[{"title":"特征值与特征向量","summary":"理解不改变方向的线性变换。","lessons":[{"title":"特征值的定义","summary":"从不变方向引出特征值。","objectives":["解释特征向量"],"concepts":["特征值","特征向量"],"estMinutes":20,"depth":"definition"},{"title":"对角化应用","summary":"把复杂变换变成坐标缩放。","objectives":["完成二阶矩阵对角化"],"concepts":["对角化"],"estMinutes":20,"depth":"derivation"}]}]}`

func TestCraftStartCreatesDurableQuestionJob(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{testQuestionsJSON}}
	host.install(service)

	start := callOK(t, service, "teacher.craft_start", map[string]any{
		"goal": "帮我学习线性代数的课程", "mode": "course", "webResearch": true, "idempotencyKey": "jobs-question-1",
	})
	if start["ok"] != true || len(start["questions"].([]any)) != 3 {
		t.Fatalf("craft_start result = %#v", start)
	}
	courseID := start["course"].(map[string]any)["id"].(string)
	jobMap := start["job"].(map[string]any)
	jobID := jobMap["id"].(string)
	if jobID == "" || jobMap["status"] != "completed" || jobMap["kind"] != "questions" {
		t.Fatalf("question job = %#v", jobMap)
	}
	listed := callValue[struct {
		Jobs []storage.CraftJob `json:"jobs"`
	}](t, service, "teacher.job_list", map[string]any{"courseId": courseID})
	if len(listed.Jobs) != 1 || listed.Jobs[0].ID != jobID || listed.Jobs[0].CourseID != courseID {
		t.Fatalf("job_list = %#v", listed.Jobs)
	}
	fetched := callValue[struct {
		Job storage.CraftJob `json:"job"`
	}](t, service, "teacher.job_get", map[string]any{"jobId": jobID})
	if fetched.Job.Status != "completed" || fetched.Job.Result == nil {
		t.Fatalf("job_get = %#v", fetched.Job)
	}
	if len(*calls) != 1 || (*calls)[0].Capability != "agent" || (*calls)[0].Method != "chat" {
		t.Fatalf("craft_start host calls = %#v", *calls)
	}
}

func TestCraftStartModelFailureKeepsDraftAndFailedJob(t *testing.T) {
	service, _ := newTestService(t)
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Capability != "agent" || request.Method != "chat" {
			t.Fatalf("unexpected host capability %s.%s", request.Capability, request.Method)
		}
		return nil, errors.New("provider temporarily unavailable")
	}
	value, err := service.Handle(context.Background(), "teacher.craft_start", json.RawMessage(`{"goal":"线性代数","mode":"course","idempotencyKey":"failed-start"}`))
	if err != nil {
		t.Fatalf("craft_start hard error: %v", err)
	}
	encoded, _ := json.Marshal(value)
	var result map[string]any
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if result["ok"] != false || !strings.Contains(result["error"].(string), "temporarily unavailable") {
		t.Fatalf("failed start result = %s", encoded)
	}
	course := result["course"].(map[string]any)
	job := result["job"].(map[string]any)
	courseID := course["id"].(string)
	if courseID == "" || job["id"] == "" || job["status"] != "failed" {
		t.Fatalf("draft or failed job missing: %s", encoded)
	}
	stored := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if stored.Status != "intake" || stored.Goal != "线性代数" {
		t.Fatalf("draft was lost: %#v", stored)
	}
	fetched := callValue[struct {
		Job storage.CraftJob `json:"job"`
	}](t, service, "teacher.job_get", map[string]any{"jobId": job["id"].(string)})
	if fetched.Job.Status != "failed" || !strings.Contains(fetched.Job.Error, "temporarily unavailable") {
		t.Fatalf("failed job was not persisted: %#v", fetched.Job)
	}
}

func TestSystemCourseBuildsSkeletonThenExpandsOneUnitPerCall(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{testQuestionsJSON, testSkeletonJSON, testUnitOneJSON, testUnitTwoJSON}}
	host.install(service)

	started := callOK(t, service, "teacher.craft_start", map[string]any{"goal": "系统学习线性代数", "mode": "course"})
	courseID := started["course"].(map[string]any)["id"].(string)

	skeletonResult := callOK(t, service, "teacher.craft_blueprint", map[string]any{"courseId": courseID, "size": "system", "timeline": "balanced"})
	if skeletonResult["ok"] != true {
		t.Fatalf("skeleton blueprint failed: %#v", skeletonResult)
	}
	skeletonView := skeletonResult["course"].(map[string]any)
	if skeletonView["status"] != "skeleton" {
		t.Fatalf("system course should stop at skeleton: %#v", skeletonView)
	}
	if len(skeletonView["skeleton"].([]any)) != 2 || len(skeletonView["units"].([]any)) != 0 {
		t.Fatalf("skeleton stage expanded units prematurely: %#v", skeletonView)
	}
	if len(*calls) != 2 {
		t.Fatalf("skeleton stage should make one questions + one skeleton model call, got %d", len(*calls))
	}
	skeletonCall := decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[1])
	if !strings.Contains(skeletonCall.Messages[1].Content, "完整骨架") || !strings.Contains(skeletonCall.Messages[0].Content, "资深课程设计师") {
		t.Fatalf("skeleton prompt missing design instructions: %s", skeletonCall.Messages[0].Content)
	}
	if strings.Contains(string((*calls)[1].Params), "maxOutputTokens") || strings.Contains(string((*calls)[1].Params), "reasoningEffort") {
		t.Fatalf("skeleton used constrained model params: %s", (*calls)[1].Params)
	}

	first := callOK(t, service, "teacher.craft_expand", map[string]any{"courseId": courseID})
	if first["ok"] != true || first["done"].(float64) != 1 || first["total"].(float64) != 2 || first["remaining"].(float64) != 1 || first["complete"] != false {
		t.Fatalf("first expand result = %#v", first)
	}
	firstView := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if firstView.Status != "skeleton" || len(firstView.Units) != 1 || firstView.Skeleton[0].Title != "向量空间与线性组合" {
		t.Fatalf("first expanded unit not persisted alone: %#v", firstView)
	}
	if len(firstView.Units[0].Lectures[0].Lessons[0].Concepts) == 0 || firstView.Units[0].Lectures[0].Lessons[0].Concepts[0].ID == "" {
		t.Fatalf("expanded unit concepts missing stable ids: %#v", firstView.Units[0])
	}
	if len(*calls) != 3 {
		t.Fatalf("first expand should make exactly one model call, got %d total", len(*calls))
	}
	firstUnitPrompt := decodeHostParams[struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[2])
	if !strings.Contains(firstUnitPrompt.Messages[1].Content, "本次只展开第 1 个单元") || !strings.Contains(firstUnitPrompt.Messages[1].Content, "向量空间与线性组合") {
		t.Fatalf("unit expand prompt wrong: %s", firstUnitPrompt.Messages[1].Content)
	}

	second := callOK(t, service, "teacher.craft_expand", map[string]any{"courseId": courseID})
	if second["ok"] != true || second["done"].(float64) != 2 || second["remaining"].(float64) != 0 || second["complete"] != true {
		t.Fatalf("second expand result = %#v", second)
	}
	finalView := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if finalView.Status != "blueprint" || len(finalView.Units) != 2 || finalView.TotalLessons != 4 {
		t.Fatalf("system course did not finish as blueprint: %#v", finalView)
	}
	if len(*calls) != 4 {
		t.Fatalf("second expand should make one model call, got %d total", len(*calls))
	}
}

func TestStandardCourseSkeletonIsSizeAwareAndKeepsAnswers(t *testing.T) {
	service, _ := newTestService(t)
	oversized := `{"title":"线性代数标准课","subtitle":"从投影到特征值","emoji":"🧮","summary":"为机器学习打基础。","level":"intermediate","units":[` +
		`{"title":"单位一","summary":"s","objectives":["o"],"points":["p"],"lessons":10},` +
		`{"title":"单位二","summary":"s","objectives":["o"],"points":["p"],"lessons":10},` +
		`{"title":"单位三","summary":"s","objectives":["o"],"points":["p"],"lessons":10},` +
		`{"title":"单位四","summary":"s","objectives":["o"],"points":["p"],"lessons":10},` +
		`{"title":"单位五","summary":"s","objectives":["o"],"points":["p"],"lessons":10},` +
		`{"title":"单位六","summary":"s","objectives":["o"],"points":["p"],"lessons":10},` +
		`{"title":"单位七","summary":"s","objectives":["o"],"points":["p"],"lessons":10}` +
		`],"projects":[]}`
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{testQuestionsJSON, oversized}}
	host.install(service)

	started := callOK(t, service, "teacher.craft_start", map[string]any{"goal": "帮我学习线性代数的课程", "mode": "course"})
	courseID := started["course"].(map[string]any)["id"].(string)
	stored, err := service.store.GetCourse(context.Background(), courseID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Intake == nil || len(stored.Intake.Questions) == 0 {
		t.Fatalf("craft_start did not persist intake questions")
	}
	questionID := stored.Intake.Questions[0].ID
	answerOption := stored.Intake.Questions[0].Options[0].ID
	answers := map[string]any{questionID: map[string]any{"choice": []string{answerOption}}}
	result := callOK(t, service, "teacher.craft_skeleton", map[string]any{"courseId": courseID, "size": "standard", "answers": answers, "weeklyMinutes": 180})
	if result["ok"] != true {
		t.Fatalf("craft_skeleton = %#v", result)
	}
	updated, err := service.store.GetCourse(context.Background(), courseID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "skeleton" || updated.Settings.Size != "standard" || updated.Scope == "system" {
		t.Fatalf("standard skeleton metadata = status %q size %q scope %q", updated.Status, updated.Settings.Size, updated.Scope)
	}
	if len(updated.Skeleton) > 6 {
		t.Fatalf("standard skeleton units = %d, want <= 6", len(updated.Skeleton))
	}
	total := 0
	for _, unit := range updated.Skeleton {
		if unit.Lessons > 5 {
			t.Fatalf("standard unit %q has %d lessons, want <= 5", unit.Title, unit.Lessons)
		}
		total += unit.Lessons
	}
	if total > 20 || total == 0 {
		t.Fatalf("standard skeleton lessons = %d, want 1..20", total)
	}
	if updated.Intake == nil || len(updated.Intake.Answers) == 0 {
		t.Fatalf("answers were not persisted before skeleton generation")
	}
	promptCall := decodeHostParams[struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[1])
	if !strings.Contains(promptCall.Messages[1].Content, "标准课") || !strings.Contains(promptCall.Messages[1].Content, "10–20") {
		t.Fatalf("standard skeleton prompt lacks size target: %s", promptCall.Messages[1].Content)
	}
}

func TestSystemCourseResumeContinuesFromNextUnfinishedUnit(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{testSkeletonJSON, testUnitOneJSON, testUnitTwoJSON}}
	host.install(service)

	// Create an intake draft directly without interview questions.
	created := callValue[struct {
		Course courseView `json:"course"`
	}](t, service, "teacher.craft_start", map[string]any{"goal": "线性代数", "mode": "course", "skipQuestions": true})
	courseID := created.Course.ID
	sk := callOK(t, service, "teacher.craft_skeleton", map[string]any{"courseId": courseID, "size": "system"})
	if sk["ok"] != true || len(sk["skeleton"].([]any)) != 2 {
		t.Fatalf("craft_skeleton = %#v", sk)
	}
	skeletonJobID := sk["job"].(map[string]any)["id"].(string)
	if sk["nextAction"] != "expand" {
		t.Fatalf("skeleton next action = %#v", sk)
	}
	// Simulate an interrupted skeleton job (the skeleton itself was already
	// persisted before the app request died). Resume must not regenerate it.
	jobRow, err := service.store.GetJob(context.Background(), skeletonJobID)
	if err != nil {
		t.Fatal(err)
	}
	jobRow.Status = "interrupted"
	jobRow.Phase = "interrupted"
	jobRow.FinishedAt = time.Time{}
	if _, err := service.store.UpdateJob(context.Background(), jobRow, service.now()); err != nil {
		t.Fatal(err)
	}
	resumed := callOK(t, service, "teacher.job_resume", map[string]any{"jobId": skeletonJobID})
	if resumed["ok"] != true || resumed["nextAction"] != "expand" || len(resumed["skeleton"].([]any)) != 2 {
		t.Fatalf("resume skeleton = %#v", resumed)
	}
	// Only the initial skeleton model call should have happened so far.
	modelCallsBeforeExpand := len(*calls)

	first := callOK(t, service, "teacher.craft_expand", map[string]any{"courseId": courseID})
	if first["done"].(float64) != 1 {
		t.Fatalf("first expand = %#v", first)
	}
	// A stale expand request carrying unitIndex 0 must move to the next
	// unfinished unit instead of regenerating unit 1 or expanding everything.
	second := callOK(t, service, "teacher.craft_expand", map[string]any{"courseId": courseID, "unitIndex": 0})
	if second["done"].(float64) != 2 || second["complete"] != true {
		t.Fatalf("stale unitIndex expand = %#v", second)
	}
	if len(*calls) != modelCallsBeforeExpand+2 {
		t.Fatalf("expand model calls = %d, want %d", len(*calls), modelCallsBeforeExpand+2)
	}
}

func TestTransportInterruptionKeepsQuestionJobResumable(t *testing.T) {
	service, _ := newTestService(t)
	started := make(chan struct{})
	calls := 0
	service.hostCaller = func(ctx context.Context, request pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		calls++
		if calls == 1 {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return json.Marshal(map[string]any{"text": testQuestionsJSON, "streamed": true})
	}
	requestCtx, cancel := context.WithCancel(context.Background())
	done := make(chan map[string]any, 1)
	go func() {
		raw, err := service.Handle(requestCtx, "teacher.craft_start", json.RawMessage(`{"goal":"线性代数","mode":"course","idempotencyKey":"transport-drop"}`))
		if err != nil {
			done <- map[string]any{"hardError": err.Error()}
			return
		}
		encoded, _ := json.Marshal(raw)
		var result map[string]any
		_ = json.Unmarshal(encoded, &result)
		done <- result
	}()
	<-started
	cancel()
	result := <-done
	if result["hardError"] != nil || result["ok"] != false {
		t.Fatalf("interrupted craft_start = %#v", result)
	}
	failedJob, _ := result["job"].(map[string]any)
	if failedJob["status"] != "interrupted" {
		t.Fatalf("transport interruption status = %#v, want interrupted", failedJob)
	}
	jobID := failedJob["id"].(string)
	courseID := result["course"].(map[string]any)["id"].(string)

	resumed := callOK(t, service, "teacher.job_resume", map[string]any{"jobId": jobID})
	if resumed["ok"] != true || len(resumed["questions"].([]any)) != 3 {
		t.Fatalf("resumed interrupted questions = %#v", resumed)
	}
	if resumedCourse := resumed["course"].(map[string]any); resumedCourse["id"] != courseID {
		t.Fatalf("resume changed the course: %#v", resumedCourse)
	}
	if calls != 2 {
		t.Fatalf("resume model calls = %d, want 2", calls)
	}
}

func TestJobCancelStopsRunningAgentCallAndResumeUsesNextRequest(t *testing.T) {
	service, _ := newTestService(t)
	startedCall := make(chan struct{})
	release := make(chan struct{})
	callCount := 0
	customCalls := &[]chatHostCall{}
	service.hostCaller = func(ctx context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		callCount++
		encoded, _ := json.Marshal(request.Params)
		*customCalls = append(*customCalls, chatHostCall{Capability: request.Capability, Method: request.Method, Params: encoded})
		if callCount == 1 {
			emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"第一段问题"}`)})
			close(startedCall)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-release:
				return nil, context.Canceled
			}
		}
		return json.Marshal(map[string]any{"text": testQuestionsJSON, "streamed": true})
	}

	done := make(chan map[string]any, 1)
	go func() {
		raw, err := service.Handle(context.Background(), "teacher.craft_start", json.RawMessage(`{"goal":"线性代数","mode":"course","idempotencyKey":"cancel-job"}`))
		if err != nil {
			done <- map[string]any{"hardError": err.Error()}
			return
		}
		encoded, _ := json.Marshal(raw)
		var result map[string]any
		_ = json.Unmarshal(encoded, &result)
		done <- result
	}()
	<-startedCall

	// Give the job tracker a moment to persist its running row, then find it
	// through the public job_list API (as the UI does).
	var running storage.CraftJob
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		listed := callValue[struct {
			Jobs []storage.CraftJob `json:"jobs"`
		}](t, service, "teacher.job_list", map[string]any{})
		for _, job := range listed.Jobs {
			if job.Status == "running" && job.Kind == "questions" {
				running = job
				break
			}
		}
		if running.ID != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if running.ID == "" {
		close(release)
		t.Fatal("running question job not found")
	}
	canceled := callOK(t, service, "teacher.job_cancel", map[string]any{"jobId": running.ID})
	if canceled["ok"] != true || canceled["canceling"] != true {
		t.Fatalf("job_cancel = %#v", canceled)
	}
	close(release)
	result := <-done
	if result["hardError"] != nil || result["ok"] != false {
		t.Fatalf("canceled craft_start = %#v", result)
	}
	failedJob, _ := result["job"].(map[string]any)
	if failedJob["status"] != "canceled" {
		t.Fatalf("canceled job status = %#v", failedJob)
	}
	// The draft survives cancellation and the persisted partial text is kept.
	course := result["course"].(map[string]any)
	courseID := course["id"].(string)
	stored := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if stored.ID != courseID || stored.Status != "intake" {
		t.Fatalf("draft lost after cancel: %#v", stored)
	}
	persisted := callValue[struct {
		Job storage.CraftJob `json:"job"`
	}](t, service, "teacher.job_get", map[string]any{"jobId": running.ID})
	if persisted.Job.Partial == "" || !strings.Contains(persisted.Job.Partial, "第一段问题") {
		t.Fatalf("canceled job lost partial output: %#v", persisted.Job)
	}

	// Resume the canceled question job in a fresh request; the fake host now
	// returns a complete question set.
	resumed := callOK(t, service, "teacher.job_resume", map[string]any{"jobId": running.ID})
	if resumed["ok"] != true || len(resumed["questions"].([]any)) != 3 {
		t.Fatalf("resumed question job = %#v", resumed)
	}
	if callCount != 2 {
		t.Fatalf("resume model calls = %d, want 2", callCount)
	}
}

func TestStaleRunningJobBecomesInterruptedAfterRestart(t *testing.T) {
	service, path := newTestService(t)
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	job, err := service.store.CreateJob(context.Background(), storage.CraftJob{
		Kind: "questions", Status: "running", Phase: "questions", Total: 2, Label: "准备入学访谈",
		Request: json.RawMessage(`{"goal":"线性代数","mode":"course"}`),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	// Reopen the same SQLite file to represent a plugin process restart.
	reopenedStore, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopenedStore.Close()
	reopened := New(reopenedStore)
	got := callValue[struct {
		Job storage.CraftJob `json:"job"`
	}](t, reopened, "teacher.job_get", map[string]any{"jobId": job.ID})
	if got.Job.Status != "interrupted" || got.Job.Phase != "interrupted" {
		t.Fatalf("restarted job not interrupted: %#v", got.Job)
	}
	// The interrupted state is persisted so another read does not flip it back.
	direct, err := reopenedStore.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if direct.Status != "interrupted" {
		t.Fatalf("interrupted status not persisted: %#v", direct)
	}
}

func TestStaleQueuedJobBecomesInterruptedAfterRestart(t *testing.T) {
	service, path := newTestService(t)
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	job, err := service.store.CreateJob(context.Background(), storage.CraftJob{
		Kind: "paper", Status: "queued", Phase: "queued", Total: 6, Label: "已排队，正在命制模拟卷",
		Request: json.RawMessage(`{"examId":"exam-1","count":6,"minutes":45}`),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	reopenedStore, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopenedStore.Close()
	reopened := New(reopenedStore)
	listed := callValue[struct {
		Jobs []storage.CraftJob `json:"jobs"`
	}](t, reopened, "teacher.job_list", map[string]any{"limit": 10})
	if len(listed.Jobs) != 1 || listed.Jobs[0].ID != job.ID {
		t.Fatalf("listed jobs = %#v", listed.Jobs)
	}
	got := listed.Jobs[0]
	if got.Status != "interrupted" || got.Phase != "interrupted" || got.Error == "" {
		t.Fatalf("queued job was not reconciled after restart: %#v", got)
	}
	persisted, err := reopenedStore.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "interrupted" {
		t.Fatalf("interrupted status not persisted: %#v", persisted)
	}
}

func TestJobResumeFindsLatestInterruptedJobByCourse(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	host := &craftTestHost{t: t, calls: calls, replies: []string{testQuestionsJSON, testQuestionsJSON}}
	host.install(service)
	started := callOK(t, service, "teacher.craft_start", map[string]any{"goal": "线性代数", "mode": "course"})
	courseID := started["course"].(map[string]any)["id"].(string)
	jobID := started["job"].(map[string]any)["id"].(string)

	row, err := service.store.GetJob(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	row.Status = "interrupted"
	row.Phase = "interrupted"
	row.FinishedAt = time.Time{}
	if _, err := service.store.UpdateJob(context.Background(), row, service.now()); err != nil {
		t.Fatal(err)
	}

	// No interview questions exist yet: clear the draft's intake so the
	// fallback actually resumes through a new model call instead of returning
	// the already-saved questions.
	course, err := service.store.GetCourse(context.Background(), courseID)
	if err != nil {
		t.Fatal(err)
	}
	course.Intake = nil
	if _, err := service.store.UpdateCourse(context.Background(), course, service.now()); err != nil {
		t.Fatal(err)
	}

	resumed := callOK(t, service, "teacher.job_resume", map[string]any{"courseId": courseID, "kind": "questions"})
	if resumed["ok"] != true || len(resumed["questions"].([]any)) != 3 {
		t.Fatalf("course-scoped job_resume = %#v", resumed)
	}
	if len(*calls) != 2 {
		t.Fatalf("course-scoped resume model calls = %d, want 2", len(*calls))
	}
}

func TestStandardCourseUnitExpandRespectsLessonCap(t *testing.T) {
	service, _ := newTestService(t)
	calls := &[]chatHostCall{}
	// Two-unit standard skeleton: unit 1 plans 4 lessons, unit 2 plans 4 lessons.
	skeletonJSON := `{"title":"线性代数标准课","subtitle":"s","summary":"s","level":"intermediate","units":[{"title":"向量空间","summary":"s","lessons":4},{"title":"特征值","summary":"s","lessons":4}],"projects":[]}`
	host := &craftTestHost{t: t, calls: calls, replies: []string{skeletonJSON, oversizedUnitJSON, smallUnitJSON}}
	host.install(service)

	created := callValue[struct {
		Course courseView `json:"course"`
	}](t, service, "teacher.craft_start", map[string]any{"goal": "线性代数", "mode": "course", "skipQuestions": true})
	courseID := created.Course.ID
	sk := callOK(t, service, "teacher.craft_skeleton", map[string]any{"courseId": courseID, "size": "standard"})
	if sk["ok"] != true {
		t.Fatalf("craft_skeleton = %#v", sk)
	}
	first := callOK(t, service, "teacher.craft_expand", map[string]any{"courseId": courseID})
	if first["ok"] != true {
		t.Fatalf("craft_expand = %#v", first)
	}
	// Cap for unit 1: planned 4 + room for depth, capped at the standard
	// per-unit limit of 5 lessons.
	promptCall := decodeHostParams[struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
	}](t, (*calls)[1])
	if !strings.Contains(promptCall.Messages[1].Content, "绝对不能超过 5 讲") {
		t.Fatalf("expand prompt lacks hard lesson cap: %s", promptCall.Messages[1].Content)
	}
	stored, err := service.store.GetCourse(context.Background(), courseID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Units) != 1 || countUnitLessonsTest(stored.Units[0]) != 5 {
		t.Fatalf("oversized reply not capped to 5 lessons: %d", countUnitLessonsTest(stored.Units[0]))
	}
	if got := stored.Units[0].Lectures[0].Lessons[0].Concepts[0].ID; got != "cpt-001" {
		t.Fatalf("first kept lesson should start concept ids at cpt-001, got %q", got)
	}
	lastKeptID := stored.Units[0].Lectures[1].Lessons[1].Concepts[0].ID
	if lastKeptID != "cpt-005" {
		t.Fatalf("last kept lesson concept id = %q, want cpt-005", lastKeptID)
	}
	// The dropped lessons must not have consumed concept ids.
	second := callOK(t, service, "teacher.craft_expand", map[string]any{"courseId": courseID})
	if second["complete"] != true {
		t.Fatalf("second expand = %#v", second)
	}
	final, err := service.store.GetCourse(context.Background(), courseID)
	if err != nil {
		t.Fatal(err)
	}
	if got := final.Units[1].Lectures[0].Lessons[0].Concepts[0].ID; got != "cpt-006" {
		t.Fatalf("concept ids leaked from dropped lessons: next unit starts at %q, want cpt-006", got)
	}
}

// countUnitLessonsTest counts the lessons actually present in one unit.
func countUnitLessonsTest(u course.Unit) int {
	total := 0
	for _, lecture := range u.Lectures {
		total += len(lecture.Lessons)
	}
	return total
}

var oversizedUnitJSON = func() string {
	lectures := make([]map[string]any, 0, 3)
	concept := 1
	for l := 0; l < 3; l++ {
		lessons := make([]map[string]any, 0, 3)
		for i := 0; i < 3; i++ {
			lessons = append(lessons, map[string]any{
				"title": "讲", "summary": "s", "objectives": []string{"o"},
				"concepts": []string{fmt.Sprintf("概念%d", concept)}, "estMinutes": 18, "depth": "intuition",
			})
			concept++
		}
		lectures = append(lectures, map[string]any{"title": "讲座", "summary": "s", "lessons": lessons})
	}
	data, _ := json.Marshal(map[string]any{"lectures": lectures})
	return string(data)
}()

var smallUnitJSON = `{"lectures":[{"title":"特征值","summary":"s","lessons":[{"title":"特征值定义","summary":"s","objectives":["o"],"concepts":["特征值"],"estMinutes":20,"depth":"definition"},{"title":"对角化","summary":"s","objectives":["o"],"concepts":["对角化"],"estMinutes":20,"depth":"derivation"}]}]}`
