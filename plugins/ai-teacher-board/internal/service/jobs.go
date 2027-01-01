package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

type jobTrackerContextKey struct{}

func withJobTracker(ctx context.Context, tracker *jobTracker) context.Context {
	if tracker == nil {
		return ctx
	}
	return context.WithValue(ctx, jobTrackerContextKey{}, tracker)
}

func trackerFromContext(ctx context.Context) *jobTracker {
	if ctx == nil {
		return nil
	}
	tracker, _ := ctx.Value(jobTrackerContextKey{}).(*jobTracker)
	return tracker
}

type activeJob struct {
	id           string
	courseID     string
	kind         string
	cancel       context.CancelFunc
	done         chan struct{}
	userCanceled bool
}

type jobTracker struct {
	s        *Service
	job      storage.CraftJob
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	seq      uint64
	partial  strings.Builder
	preview  json.RawMessage
	result   json.RawMessage
	lastSave time.Time
	closed   bool
}

func (s *Service) beginJob(ctx context.Context, kind, courseID string, request any, total int, label string) (context.Context, *jobTracker, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return nil, nil, errors.New("job kind is required")
	}
	s.jobMu.Lock()
	for _, item := range s.activeJobs {
		if item.kind == kind && item.courseID == courseID && (courseID != "" || kind == "questions") {
			s.jobMu.Unlock()
			return nil, nil, fmt.Errorf("a %s job for this course is already running", kind)
		}
	}
	s.jobMu.Unlock()
	requestRaw, err := json.Marshal(request)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	created, err := s.store.CreateJob(ctx, storage.CraftJob{
		CourseID: courseID, Kind: kind, Status: "running", Phase: "starting",
		Total: total, Label: label, RequestID: pluginruntime.RequestIDFromContext(ctx), Request: requestRaw,
	}, now)
	if err != nil {
		return nil, nil, err
	}
	jobCtx, cancel := context.WithCancel(ctx)
	active := &activeJob{id: created.ID, courseID: courseID, kind: kind, cancel: cancel, done: make(chan struct{})}
	s.jobMu.Lock()
	s.activeJobs[created.ID] = active
	s.jobMu.Unlock()
	tracker := &jobTracker{s: s, job: created, ctx: jobCtx, cancel: cancel}
	return withJobTracker(jobCtx, tracker), tracker, nil
}

func (s *Service) resumeJobTracker(ctx context.Context, existing storage.CraftJob, total int, label string) (context.Context, *jobTracker, error) {
	s.jobMu.Lock()
	for _, item := range s.activeJobs {
		if item.kind == existing.Kind && item.courseID == existing.CourseID && item.courseID != "" {
			s.jobMu.Unlock()
			return nil, nil, fmt.Errorf("a %s job for this course is already running", existing.Kind)
		}
	}
	s.jobMu.Unlock()
	if total > 0 {
		existing.Total = total
	}
	if strings.TrimSpace(label) != "" {
		existing.Label = label
	}
	existing.Status = "running"
	existing.Phase = "starting"
	existing.Error = ""
	existing.FinishedAt = time.Time{}
	existing.RequestID = pluginruntime.RequestIDFromContext(ctx)
	existing, err := s.store.UpdateJob(ctx, existing, s.now())
	if err != nil {
		return nil, nil, err
	}
	jobCtx, cancel := context.WithCancel(ctx)
	active := &activeJob{id: existing.ID, courseID: existing.CourseID, kind: existing.Kind, cancel: cancel, done: make(chan struct{})}
	s.jobMu.Lock()
	s.activeJobs[existing.ID] = active
	s.jobMu.Unlock()
	tracker := &jobTracker{s: s, job: existing, ctx: jobCtx, cancel: cancel}
	return withJobTracker(jobCtx, tracker), tracker, nil
}

func (t *jobTracker) closeActive() {
	if t == nil || t.s == nil {
		return
	}
	t.s.jobMu.Lock()
	if active := t.s.activeJobs[t.job.ID]; active != nil {
		delete(t.s.activeJobs, t.job.ID)
		close(active.done)
	}
	t.s.jobMu.Unlock()
	if t.cancel != nil {
		t.cancel()
	}
}

func (t *jobTracker) persistLocked() {
	if t == nil {
		return
	}
	now := t.s.now()
	t.job.Partial = t.partial.String()
	t.job.Preview = append(json.RawMessage(nil), t.preview...)
	t.job.Result = append(json.RawMessage(nil), t.result...)
	t.job.ElapsedMs = now.Sub(t.job.CreatedAt).Milliseconds()
	if t.job.ElapsedMs < 0 {
		t.job.ElapsedMs = 0
	}
	if updated, err := t.s.store.UpdateJob(context.WithoutCancel(t.ctx), t.job, now); err == nil {
		t.job = updated
	}
	t.lastSave = now
}

func (t *jobTracker) emit(event string, data map[string]any) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.seq++
	seq := t.seq
	t.mu.Unlock()
	// The runtime envelope is attached by Emit. Keep the persisted craft job id
	// in the event payload so the UI can correlate progress across a resume.
	payload := map[string]any{"jobId": t.job.ID, "kind": t.job.Kind, "courseId": t.job.CourseID}
	for key, value := range data {
		payload[key] = value
	}
	_ = pluginruntime.Emit(t.ctx, event, seq, payload, false)
}

func (t *jobTracker) statusData() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusDataLocked()
}

func (t *jobTracker) statusDataLocked() map[string]any {
	data := map[string]any{
		"status": t.job.Status, "phase": t.job.Phase, "done": t.job.Done, "total": t.job.Total,
		"label": t.job.Label, "elapsedMs": t.job.ElapsedMs,
	}
	if len(t.preview) > 0 {
		data["preview"] = json.RawMessage(append([]byte(nil), t.preview...))
	}
	if partial := t.partial.String(); partial != "" {
		data["partial"] = tailRunes(partial, 1800)
	}
	return data
}

func (t *jobTracker) setPhase(phase string, done, total int, label string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.job.Phase = phase
	t.job.Done = done
	t.job.Total = total
	if strings.TrimSpace(label) != "" {
		t.job.Label = label
	}
	if total > 0 && done > total {
		t.job.Done = total
	}
	t.persistLocked()
	data := t.statusDataLocked()
	t.mu.Unlock()
	t.emit("job.progress", data)
}

func (t *jobTracker) setPreview(preview any, phase string) {
	if t == nil {
		return
	}
	raw, err := json.Marshal(preview)
	if err != nil {
		return
	}
	t.mu.Lock()
	t.preview = raw
	if strings.TrimSpace(phase) != "" {
		t.job.Phase = phase
	}
	t.persistLocked()
	data := t.statusDataLocked()
	t.mu.Unlock()
	t.emit("job.preview", data)
}

func (t *jobTracker) delta(text string) {
	if t == nil || text == "" {
		return
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.partial.WriteString(text)
	now := t.s.now()
	shouldPersist := t.lastSave.IsZero() || now.Sub(t.lastSave) >= 900*time.Millisecond
	if shouldPersist {
		t.persistLocked()
	}
	partial := tailRunes(t.partial.String(), 1800)
	elapsed := t.job.ElapsedMs
	t.mu.Unlock()
	t.emit("job.delta", map[string]any{"text": text, "partial": partial, "status": "running", "elapsedMs": elapsed})
	// Keep the plugin runtime app event stream alive every few chunks. Desktop
	// preload also listens for these events as consent for long app requests.
	if shouldPersist {
		t.emit("delta", map[string]any{"text": text})
	}
}

func (t *jobTracker) complete(ctx context.Context, result any) storage.CraftJob {
	if t == nil {
		return storage.CraftJob{}
	}
	raw, _ := json.Marshal(result)
	now := t.s.now()
	t.mu.Lock()
	if t.closed {
		job := t.job
		t.mu.Unlock()
		return job
	}
	t.closed = true
	t.result = raw
	t.job.Status = "completed"
	t.job.Phase = "done"
	t.job.Label = "已完成"
	t.job.Error = ""
	t.job.FinishedAt = now
	t.job.Result = raw
	t.persistLocked()
	data := t.statusDataLocked()
	job := t.job
	t.mu.Unlock()
	t.emit("job.done", data)
	t.closeActive()
	return job
}

func (t *jobTracker) fail(ctx context.Context, err error) storage.CraftJob {
	if t == nil {
		return storage.CraftJob{}
	}
	now := t.s.now()
	canceled := errors.Is(err, context.Canceled) || t.ctx.Err() != nil
	message := "已停止生成"
	status := "canceled"
	if canceled && t.s != nil {
		// Only an explicit job_cancel is a learner cancellation. A host request
		// ending (page reload, transport interruption or the app bridge limit)
		// keeps the job resumable instead of pretending the learner stopped it.
		t.s.jobMu.Lock()
		active := t.s.activeJobs[t.job.ID]
		userCanceled := active != nil && active.userCanceled
		t.s.jobMu.Unlock()
		if !userCanceled {
			status = "interrupted"
			message = "生成连接已中断，已保存的进度仍可继续"
		}
	} else if !canceled {
		status = "failed"
		message = "生成失败"
		if err != nil {
			message = err.Error()
		}
	}
	t.mu.Lock()
	if t.closed {
		job := t.job
		t.mu.Unlock()
		return job
	}
	t.closed = true
	t.job.Status = status
	t.job.Phase = status
	switch status {
	case "canceled":
		t.job.Label = "已取消"
	case "interrupted":
		t.job.Label = "连接中断，可继续"
	default:
		t.job.Label = "生成失败"
	}
	t.job.Error = message
	t.job.FinishedAt = now
	t.persistLocked()
	data := t.statusDataLocked()
	data["error"] = t.job.Error
	job := t.job
	t.mu.Unlock()
	t.emit("job.done", data)
	t.closeActive()
	return job
}

// withGenericJob wraps a generation handler in a durable plugin-owned job so
// the UI receives streaming progress and can resume an interrupted request.
func (s *Service) withGenericJob(ctx context.Context, kind, courseID string, request any, total int, label string, run func(context.Context, *jobTracker) (any, error)) (any, error) {
	if trackerFromContext(ctx) != nil {
		return run(ctx, trackerFromContext(ctx))
	}
	jobCtx, tracker, err := s.beginJob(ctx, kind, courseID, request, total, label)
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	tracker.setPhase(kind, 0, total, label)
	result, runErr := run(jobCtx, tracker)
	return s.finishJobResponse(jobCtx, tracker, result, runErr)
}

func tailRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[len(runes)-limit:])
}

// supersedeRecoverableJobs closes older interrupted attempts when a new staged
// request takes over the same work. The replacement job becomes the only
// actionable entry, so refresh never offers to resume a stale attempt.
func (s *Service) supersedeRecoverableJobs(ctx context.Context, courseID, kind, label string) {
	courseID = strings.TrimSpace(courseID)
	if courseID == "" || strings.TrimSpace(kind) == "" {
		return
	}
	items, err := s.store.ListJobs(ctx, courseID, 50)
	if err != nil {
		return
	}
	now := s.now()
	for _, item := range items {
		if item.CourseID != courseID || item.Kind != kind {
			continue
		}
		switch item.Status {
		case "running", "queued", "interrupted", "failed", "canceled":
		default:
			continue
		}
		s.jobMu.Lock()
		_, active := s.activeJobs[item.ID]
		s.jobMu.Unlock()
		if active {
			continue
		}
		item.Status = "superseded"
		item.Phase = "superseded"
		item.Label = label
		item.Error = ""
		item.FinishedAt = now
		_, _ = s.store.UpdateJob(context.WithoutCancel(ctx), item, now)
	}
}

// jobGet returns one durable job. A running or queued row that no longer has
// an active handler (for example after the plugin process restarted) is
// reported as interrupted so the UI can offer resume instead of polling forever.
func (s *Service) jobGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		JobID string `json:"jobId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.JobID = strings.TrimSpace(request.JobID)
	if request.JobID == "" {
		return nil, errors.New("jobId is required")
	}
	job, err := s.store.GetJob(ctx, request.JobID)
	if err != nil {
		return nil, err
	}
	s.reconcileStaleJob(ctx, &job)
	return map[string]any{"job": job}, nil
}

func (s *Service) jobList(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CourseID string `json:"courseId,omitempty"`
		Limit    int    `json:"limit,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	jobs, err := s.store.ListJobs(ctx, strings.TrimSpace(request.CourseID), request.Limit)
	if err != nil {
		return nil, err
	}
	for index := range jobs {
		s.reconcileStaleJob(ctx, &jobs[index])
	}
	return map[string]any{"jobs": jobs}, nil
}

func (s *Service) reconcileStaleJob(ctx context.Context, job *storage.CraftJob) {
	if job == nil || (job.Status != "running" && job.Status != "queued") {
		return
	}
	s.jobMu.Lock()
	_, active := s.activeJobs[job.ID]
	s.jobMu.Unlock()
	if active {
		return
	}
	// The request that owned this job is gone. Keep persisted progress, but
	// explicitly tell the learner it stopped instead of pretending it still runs.
	job.Status = "interrupted"
	job.Phase = "interrupted"
	job.Label = "已中断，可继续"
	job.Error = "生成请求已结束，已完成的内容已保存"
	if updated, err := s.store.UpdateJob(context.WithoutCancel(ctx), *job, s.now()); err == nil {
		*job = updated
	}
}

func (s *Service) jobCancel(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		JobID    string `json:"jobId,omitempty"`
		CourseID string `json:"courseId,omitempty"`
		Kind     string `json:"kind,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.JobID = strings.TrimSpace(request.JobID)
	if request.JobID == "" && strings.TrimSpace(request.CourseID) != "" {
		// The UI may learn about a job only from its in-flight call. Allow
		// cancellation by course + kind so stop works even before the first
		// progress event carries the persisted job id.
		if active := s.activeJobForCourse(strings.TrimSpace(request.CourseID), strings.TrimSpace(request.Kind)); active.ID != "" {
			request.JobID = active.ID
		}
	}
	if request.JobID == "" {
		return nil, errors.New("jobId is required")
	}
	job, err := s.store.GetJob(ctx, request.JobID)
	if err != nil {
		return nil, err
	}
	if job.Status == "completed" || job.Status == "failed" || job.Status == "canceled" {
		return map[string]any{"ok": true, "job": job}, nil
	}
	s.jobMu.Lock()
	active := s.activeJobs[job.ID]
	if active != nil {
		active.userCanceled = true
	}
	s.jobMu.Unlock()
	if active != nil {
		active.cancel()
		if strings.TrimSpace(job.RequestID) != "" {
			if s.hostCaller != nil {
				ctx = pluginruntime.WithHostCaller(ctx, s.hostCaller)
			}
			_, _ = pluginruntime.AgentCancel(ctx, job.RequestID)
		}
		return map[string]any{"ok": true, "canceling": true, "job": job}, nil
	}
	now := s.now()
	job.Status = "canceled"
	job.Phase = "canceled"
	job.Label = "已取消"
	job.Error = "已停止生成"
	job.FinishedAt = now
	updated, err := s.store.UpdateJob(ctx, job, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "job": updated}, nil
}

func (s *Service) activeJobForCourse(courseID, kind string) storage.CraftJob {
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	for _, active := range s.activeJobs {
		if active.courseID != courseID || (kind != "" && active.kind != kind) {
			continue
		}
		if job, err := s.store.GetJob(context.Background(), active.id); err == nil {
			return job
		}
	}
	return storage.CraftJob{}
}

func (s *Service) jobResume(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		JobID    string `json:"jobId,omitempty"`
		CourseID string `json:"courseId,omitempty"`
		Kind     string `json:"kind,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.JobID = strings.TrimSpace(request.JobID)
	if request.JobID == "" {
		if strings.TrimSpace(request.CourseID) != "" {
			return s.resumeLatestInterruptedJob(ctx, raw)
		}
		return nil, errors.New("jobId is required")
	}
	job, err := s.store.GetJob(ctx, request.JobID)
	if err != nil {
		return nil, err
	}
	if job.Status == "completed" || job.Status == "superseded" {
		return map[string]any{"ok": true, "job": job, "complete": true}, nil
	}
	switch job.Kind {
	case "expand":
		return s.resumeExpandJob(ctx, job)
	case "skeleton":
		return s.resumeSkeletonJob(ctx, job)
	case "blueprint":
		return s.resumeBlueprintJob(ctx, job)
	case "questions":
		return s.resumeQuestionsJob(ctx, job)
	case "confirm":
		return s.confirmResume(ctx, job)
	case "lesson", "practice", "flashcards", "sheet", "paper", "revise", "digest", "studio", "short", "assist", "aside", "exam_generate", "exam_grade":
		return s.resumeGenericJob(ctx, job)
	default:
		return nil, fmt.Errorf("job kind %q cannot be resumed", job.Kind)
	}
}

func (s *Service) resumeGenericJob(ctx context.Context, job storage.CraftJob) (any, error) {
	params := append(json.RawMessage(nil), job.Request...)
	if len(params) == 0 {
		return nil, errors.New("job request payload is missing")
	}
	jobCtx, tracker, err := s.resumeJobTracker(ctx, job, job.Total, job.Label)
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	run := func() (any, error) {
		switch job.Kind {
		case "lesson":
			return s.generateLesson(jobCtx, params)
		case "practice":
			return s.generatePractice(jobCtx, params)
		case "flashcards":
			return s.generateFlashcards(jobCtx, params)
		case "sheet":
			return s.saveSheet(jobCtx, params)
		case "paper":
			return s.createPaper(jobCtx, params)
		case "revise":
			return s.proposeBlueprintRevision(jobCtx, params)
		case "digest":
			return s.digestMaterial(jobCtx, params)
		case "studio":
			return s.generateStudio(jobCtx, params)
		case "short":
			return s.generateShort(jobCtx, params)
		case "assist":
			return s.generateAssist(jobCtx, params)
		case "aside":
			return s.createLessonAside(jobCtx, params)
		case "exam_generate":
			return s.resumeAssessmentJob(jobCtx, params, false, "")
		case "exam_grade":
			return s.resumeAssessmentJob(jobCtx, params, true, "")
		}
		return nil, fmt.Errorf("job kind %q cannot be resumed", job.Kind)
	}
	result, runErr := run()
	return s.finishJobResponse(jobCtx, tracker, result, runErr)
}

// resumeLatestInterruptedJob is used when the learner clicks "继续生成" after a
// reload or restart and the UI only has the course context. It finds the most
// recent interrupted/canceled/failed job for that course and delegates to the
// normal resume pipeline.
func (s *Service) resumeLatestInterruptedJob(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		CourseID string `json:"courseId"`
		Kind     string `json:"kind,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	if request.CourseID == "" {
		return nil, errors.New("courseId is required")
	}
	jobs, err := s.store.ListJobs(ctx, request.CourseID, 20)
	if err != nil {
		return nil, err
	}
	for _, job := range jobs {
		if request.Kind != "" && job.Kind != request.Kind {
			continue
		}
		if job.Status == "interrupted" || job.Status == "canceled" || job.Status == "failed" || job.Status == "queued" {
			return s.jobResume(ctx, mustRaw(map[string]any{"jobId": job.ID}))
		}
	}
	return map[string]any{"ok": true, "complete": true, "job": storage.CraftJob{CourseID: request.CourseID, Kind: request.Kind, Status: "completed"}}, nil
}
