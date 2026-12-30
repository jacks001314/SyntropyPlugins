package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

type craftJobStartRequest struct {
	Goal           string            `json:"goal,omitempty"`
	Mode           string            `json:"mode,omitempty"`
	WebResearch    bool              `json:"webResearch,omitempty"`
	SkipQuestions  bool              `json:"skipQuestions,omitempty"`
	Attachments    []course.Material `json:"attachments,omitempty"`
	IdempotencyKey string            `json:"idempotencyKey,omitempty"`
}

// craftStartWithJob is the DSH-style entry point for the home composer. It
// records the draft immediately and, unless questions are skipped, runs the
// intake questionnaire as a durable resumable job. The legacy craftStart
// method remains for API compatibility.
func (s *Service) craftStartWithJob(ctx context.Context, raw json.RawMessage) (any, error) {
	var request craftJobStartRequest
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
	if request.IdempotencyKey != "" {
		// Reuse an already-created draft for the same start request.
		if existing, err := s.store.ListJobs(ctx, "", 200); err == nil {
			for _, job := range existing {
				if job.Kind == "start" && job.Request != nil {
					var saved craftJobStartRequest
					if json.Unmarshal(job.Request, &saved) == nil && saved.IdempotencyKey == request.IdempotencyKey && job.CourseID != "" {
						if stored, getErr := s.store.GetCourse(ctx, job.CourseID); getErr == nil {
							return s.resumeStartJob(ctx, stored, job, request), nil
						}
					}
				}
			}
		}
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
		// Fast path: one model turn only. The UI chooses the blueprint or
		// system-skeleton path explicitly after this start job completes, so the
		// start request itself never expands the whole course.
		jobCtx, tracker, jobErr := s.beginJob(ctx, "questions", created.ID, request, 1, "准备直接生成课程")
		if jobErr != nil {
			return map[string]any{"course": s.courseViewFor(created), "questions": []course.IntakeQuestion{}, "skipQuestions": true}, nil
		}
		if s.hostCaller != nil {
			jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
		}
		tracker.setPhase("questions", 1, 1, "已跳过访谈，可以直接生成课程")
		job := tracker.complete(jobCtx, map[string]any{"courseId": created.ID, "skipQuestions": true})
		return map[string]any{"ok": true, "course": s.courseViewFor(created), "questions": []course.IntakeQuestion{}, "skipQuestions": true, "job": job}, nil
	}

	innerCtx, tracker, jobErr := s.beginJob(ctx, "questions", created.ID, request, 2, "准备入学访谈")
	if jobErr != nil {
		// Legacy fallback for concurrent starts.
		return s.craftStart(ctx, raw)
	}
	if s.hostCaller != nil {
		innerCtx = pluginruntime.WithHostCaller(innerCtx, s.hostCaller)
	}
	tracker.setPhase("questions", 0, 2, "正在设计针对学习目标的访谈题")
	questions, genErr := s.generateIntakeQuestions(innerCtx, created)
	if genErr != nil {
		job := tracker.fail(innerCtx, genErr)
		return map[string]any{"ok": false, "course": s.courseViewFor(created), "job": job, "error": friendlyModelError(genErr).Error()}, nil
	}
	created.Intake = &course.Intake{Questions: questions, Answers: map[string]course.IntakeAnswer{}, At: s.now()}
	if err := created.Normalize(); err != nil {
		job := tracker.fail(innerCtx, err)
		return map[string]any{"ok": false, "course": s.courseViewFor(created), "job": job, "error": err.Error()}, nil
	}
	created.UpdatedAt = s.now()
	updated, updateErr := s.store.UpdateCourse(innerCtx, created, s.now())
	if updateErr != nil {
		job := tracker.fail(innerCtx, updateErr)
		return map[string]any{"ok": false, "course": s.courseViewFor(created), "job": job, "error": updateErr.Error()}, nil
	}
	tracker.setPhase("questions", 2, 2, "访谈题已准备好")
	job := tracker.complete(innerCtx, map[string]any{"courseId": updated.ID, "questionCount": len(questions)})
	return map[string]any{"ok": true, "course": s.courseViewFor(updated), "questions": updated.Intake.Questions, "job": job}, nil
}

func (s *Service) resumeStartJob(ctx context.Context, stored course.Course, job storage.CraftJob, request craftJobStartRequest) any {
	if stored.Status == "skeleton" {
		return map[string]any{"ok": true, "course": s.courseViewFor(stored), "questions": []course.IntakeQuestion{}, "skipQuestions": true, "resume": true, "job": job}
	}
	if stored.Intake != nil && len(stored.Intake.Questions) > 0 {
		return map[string]any{"ok": true, "course": s.courseViewFor(stored), "questions": stored.Intake.Questions, "resume": true, "job": job}
	}
	if stored.Status == "blueprint" || stored.Status == "ready" {
		return map[string]any{"ok": true, "course": s.courseViewFor(stored), "questions": []course.IntakeQuestion{}, "resume": true, "job": job}
	}
	if job.Status == "completed" {
		job.Status = "interrupted"
	}
	return map[string]any{"ok": true, "course": s.courseViewFor(stored), "questions": []course.IntakeQuestion{}, "job": job, "resume": true}
}

// finishJobResponse is shared by every job-backed app handler: it turns a
// tracker outcome into a transport response and never hides a failure behind a
// successful HTTP-like envelope. Successful structs are merged into their JSON
// object shape and carry a "job" field so existing callers keep working.
func (s *Service) finishJobResponse(ctx context.Context, tracker *jobTracker, result any, err error) (any, error) {
	if err != nil {
		job := tracker.fail(ctx, err)
		message := friendlyModelError(err).Error()
		if result == nil {
			return map[string]any{"ok": false, "error": message, "job": job}, nil
		}
		if m, ok := result.(map[string]any); ok {
			m["ok"] = false
			m["error"] = message
			m["job"] = job
			return m, nil
		}
		return map[string]any{"ok": false, "error": message, "result": result, "job": job}, nil
	}
	if m, ok := result.(map[string]any); ok && m["ok"] == false {
		message, _ := m["error"].(string)
		if strings.TrimSpace(message) == "" {
			message = "generation failed"
		}
		job := tracker.fail(ctx, errors.New(message))
		m["job"] = job
		return m, nil
	}
	job := tracker.complete(ctx, result)
	if m, ok := result.(map[string]any); ok {
		m["job"] = job
		return m, nil
	}
	if encoded, marshalErr := json.Marshal(result); marshalErr == nil {
		var object map[string]any
		if json.Unmarshal(encoded, &object) == nil && object != nil {
			object["job"] = job
			return object, nil
		}
	}
	return map[string]any{"ok": true, "job": job, "result": result}, nil
}

func (s *Service) resumeQuestionsJob(ctx context.Context, job storage.CraftJob) (any, error) {
	if job.CourseID == "" {
		return nil, errors.New("job is missing its course id")
	}
	existing, err := s.store.GetCourse(ctx, job.CourseID)
	if err != nil {
		return nil, err
	}
	if existing.Intake != nil && len(existing.Intake.Questions) > 0 {
		now := s.now()
		job.Status = "completed"
		job.Phase = "done"
		job.Label = "访谈题已准备好"
		job.Error = ""
		job.FinishedAt = now
		_, _ = s.store.UpdateJob(ctx, job, now)
		return map[string]any{"ok": true, "course": s.courseViewFor(existing), "questions": existing.Intake.Questions, "job": job}, nil
	}
	jobCtx, tracker, err := s.resumeJobTracker(ctx, job, 2, "设计针对学习目标的访谈题")
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	tracker.setPhase("questions", 0, 2, "正在设计针对学习目标的访谈题")
	questions, genErr := s.generateIntakeQuestions(jobCtx, existing)
	if genErr != nil {
		return s.finishJobResponse(jobCtx, tracker, map[string]any{"course": s.courseViewFor(existing)}, genErr)
	}
	answers := map[string]course.IntakeAnswer{}
	if existing.Intake != nil && existing.Intake.Answers != nil {
		answers = existing.Intake.Answers
	}
	existing.Intake = &course.Intake{Questions: questions, Answers: answers, At: s.now()}
	if err := existing.Normalize(); err != nil {
		return s.finishJobResponse(jobCtx, tracker, map[string]any{"course": s.courseViewFor(existing)}, err)
	}
	existing.UpdatedAt = s.now()
	updated, updateErr := s.store.UpdateCourse(jobCtx, existing, s.now())
	if updateErr != nil {
		return s.finishJobResponse(jobCtx, tracker, map[string]any{"course": s.courseViewFor(existing)}, updateErr)
	}
	tracker.setPhase("questions", 2, 2, "访谈题已准备好")
	return s.finishJobResponse(jobCtx, tracker, map[string]any{"ok": true, "course": s.courseViewFor(updated), "questions": updated.Intake.Questions}, nil)
}

type craftSkeletonRequest struct {
	CourseID      string                         `json:"courseId"`
	Answers       map[string]course.IntakeAnswer `json:"answers,omitempty"`
	Timeline      string                         `json:"timeline,omitempty"`
	Size          string                         `json:"size,omitempty"`
	WeeklyMinutes int                            `json:"weeklyMinutes,omitempty"`
	Deadline      string                         `json:"deadline,omitempty"`
}

// craftSkeleton builds only the durable unit skeleton for a systematic course.
// Expansion is intentionally a separate craft_expand call per unit so every app
// request stays below the Desktop 5-minute request ceiling and progress is visible.
func (s *Service) craftSkeleton(ctx context.Context, raw json.RawMessage) (any, error) {
	var request craftSkeletonRequest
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
	if existing.Status == "skeleton" && len(existing.Skeleton) > 0 {
		return map[string]any{
			"ok": true, "course": s.courseViewFor(existing), "skeleton": existing.Skeleton,
			"done": len(existing.Units), "total": len(existing.Skeleton),
			"remaining":  len(existing.Skeleton) - len(existing.Units),
			"nextAction": "expand", "resume": true,
		}, nil
	}
	if existing.Status != "intake" && existing.Status != "blueprint" && existing.Status != "draft" {
		return nil, errors.New("course has already been confirmed")
	}
	if requested := strings.ToLower(strings.TrimSpace(request.Size)); requested != "" {
		existing.Settings.Size = requested
	}
	if strings.TrimSpace(existing.Settings.Size) == "" {
		existing.Settings.Size = "standard"
	}
	// Save the interview answers before the model call. A failed or canceled
	// skeleton can then be retried with the exact same learner context.
	if len(request.Answers) > 0 {
		if existing.Intake == nil {
			existing.Intake = &course.Intake{}
		}
		if existing.Intake.Answers == nil {
			existing.Intake.Answers = map[string]course.IntakeAnswer{}
		}
		for key, answer := range request.Answers {
			existing.Intake.Answers[key] = answer
		}
		existing.Intake.At = s.now()
	}
	if request.Timeline != "" {
		existing.Settings.Timeline = request.Timeline
	}
	if request.WeeklyMinutes > 0 {
		existing.Settings.WeeklyMinutes = request.WeeklyMinutes
	}
	if request.Deadline != "" {
		existing.Settings.Deadline = request.Deadline
	}
	if err := existing.Normalize(); err != nil {
		return nil, err
	}
	if _, err := s.store.UpdateCourse(ctx, existing, s.now()); err != nil {
		return nil, err
	}
	label := "设计课程骨架"
	if existing.Settings.Size == "system" {
		label = "设计系统课骨架"
	}
	s.supersedeRecoverableJobs(ctx, existing.ID, "skeleton", "已由新一轮课程骨架生成接管")
	jobCtx, tracker, err := s.beginJob(ctx, "skeleton", existing.ID, request, 1, label)
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	tracker.setPhase("skeleton", 0, 1, "正在规划完整课程骨架")
	updated, genErr := s.generateSkeleton(jobCtx, tracker, existing)
	if genErr != nil {
		return s.finishJobResponse(jobCtx, tracker, map[string]any{"course": s.courseViewFor(existing)}, genErr)
	}
	tracker.setPreview(map[string]any{
		"title": updated.Title, "plannedLessons": updated.TotalLessons(),
		"units": skeletonUnitTitles(updated.Skeleton),
	}, "skeleton")
	tracker.setPhase("skeleton", 1, 1, "课程骨架已生成")
	return s.finishJobResponse(jobCtx, tracker, map[string]any{
		"ok": true, "course": s.courseViewFor(updated), "skeleton": updated.Skeleton,
		"done": len(updated.Units), "total": len(updated.Skeleton),
		"remaining": len(updated.Skeleton) - len(updated.Units), "nextAction": "expand",
	}, nil)
}

func (s *Service) resumeSkeletonJob(ctx context.Context, job storage.CraftJob) (any, error) {
	var request craftSkeletonRequest
	if len(job.Request) > 0 {
		_ = json.Unmarshal(job.Request, &request)
	}
	request.CourseID = job.CourseID
	if request.CourseID == "" {
		return nil, errors.New("job is missing its course id")
	}
	existing, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	// A skeleton that already exists is complete at the skeleton stage. Do not
	// regenerate it; the UI resumes by calling craft_expand for the next unit.
	if existing.Status == "skeleton" && len(existing.Skeleton) > 0 {
		now := s.now()
		job.Status = "completed"
		job.Phase = "done"
		job.Label = "课程骨架已生成"
		job.Error = ""
		job.Done, job.Total = 1, 1
		job.FinishedAt = now
		updatedJob, _ := s.store.UpdateJob(ctx, job, now)
		return map[string]any{
			"ok": true, "course": s.courseViewFor(existing), "skeleton": existing.Skeleton,
			"done": len(existing.Units), "total": len(existing.Skeleton),
			"remaining":  len(existing.Skeleton) - len(existing.Units),
			"nextAction": "expand", "resume": true, "job": updatedJob,
		}, nil
	}
	return s.craftSkeleton(ctx, mustRaw(request))
}

func skeletonUnitTitles(units []course.SkeletonUnit) []string {
	titles := make([]string, 0, len(units))
	for _, unit := range units {
		titles = append(titles, unit.Title)
	}
	return titles
}
