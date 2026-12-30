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

// craftBlueprintWithJob runs blueprint design as a durable job so the UI gets
// streaming previews and can resume if the app request is interrupted. The
// legacy craftBlueprint handler below keeps its synchronous contract.
func (s *Service) craftBlueprintWithJob(ctx context.Context, raw json.RawMessage) (any, error) {
	var request craftBlueprintRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	async := request.Async
	request.Async = false
	if request.CourseID == "" {
		return nil, errors.New("courseId is required")
	}
	existing, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	if existing.Status != "intake" && existing.Status != "blueprint" && existing.Status != "draft" && existing.Status != "skeleton" {
		return nil, errors.New("course has already been confirmed")
	}
	if request.Timeline != "" {
		existing.Settings.Timeline = request.Timeline
	}
	if request.Size != "" {
		existing.Settings.Size = request.Size
	}
	if request.WeeklyMinutes > 0 {
		existing.Settings.WeeklyMinutes = request.WeeklyMinutes
	}
	if request.Deadline != "" {
		existing.Settings.Deadline = request.Deadline
	}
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
	if err := existing.Normalize(); err != nil {
		return nil, err
	}
	// Persist the answers before spending model tokens. This survives model
	// failure and lets a resume continue with the exact same interview.
	if _, err := s.store.UpdateCourse(ctx, existing, s.now()); err != nil {
		return nil, err
	}
	// Queue first when requested. The frontend immediately opens a fresh
	// job_resume request to run the model call with a valid principal.
	if async {
		normalized, err := json.Marshal(request)
		if err != nil {
			return nil, err
		}
		kind := "blueprint"
		label := "已排队，正在设计课程蓝图"
		if existing.Settings.Size == "system" {
			kind = "skeleton"
			label = "已排队，正在设计系统课骨架"
		}
		job, err := s.store.CreateJob(ctx, storage.CraftJob{
			CourseID: existing.ID, Kind: kind, Status: "queued", Phase: "queued", Total: 1,
			Label: label, Request: normalized,
		}, s.now())
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "pending": true, "job": job}, nil
	}
	// A system course follows skeleton -> unit-by-unit expansion. This keeps
	// each call within the app request window and lets the UI show real progress.
	if existing.Settings.Size == "system" {
		return s.craftSkeleton(ctx, mustRaw(craftSkeletonRequest{
			CourseID: existing.ID, Timeline: existing.Settings.Timeline, Size: existing.Settings.Size,
			WeeklyMinutes: existing.Settings.WeeklyMinutes, Deadline: existing.Settings.Deadline,
		}))
	}
	kind := "blueprint"
	jobCtx, tracker, err := s.beginJob(ctx, kind, existing.ID, request, 1, "设计课程蓝图")
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	updated, designErr := s.designCourseInternal(jobCtx, tracker, existing, &request)
	return s.finishJobResponse(jobCtx, tracker, map[string]any{"ok": true, "course": s.courseViewFor(updated), "proposal": s.courseViewFor(updated)}, designErr)
}

type blueprintDesignRequest struct {
	CourseID      string                         `json:"courseId"`
	Answers       map[string]course.IntakeAnswer `json:"answers,omitempty"`
	Timeline      string                         `json:"timeline,omitempty"`
	Size          string                         `json:"size,omitempty"`
	WeeklyMinutes int                            `json:"weeklyMinutes,omitempty"`
	Deadline      string                         `json:"deadline,omitempty"`
}

func (s *Service) designCourseInternal(ctx context.Context, tracker *jobTracker, existing course.Course, request any) (course.Course, error) {
	if tracker != nil {
		tracker.setPhase("blueprint", 0, 1, "正在生成课程蓝图")
	}
	prompt := buildBlueprintPrompt(existing)
	resultRaw, err := s.generateJSONWithProgress(ctx, tracker, "blueprint", existing, prompt, func(parsed json.RawMessage) error {
		_, convertErr := constructBlueprint(existing, parsed)
		return convertErr
	})
	if err != nil {
		return existing, err
	}
	proposal, err := constructBlueprint(existing, resultRaw)
	if err != nil {
		return existing, err
	}
	proposal.ID = existing.ID
	proposal.Goal = existing.Goal
	proposal.Language = "zh-CN"
	proposal.Status = "blueprint"
	proposal.Settings = existing.Settings
	proposal.Intake = existing.Intake
	proposal.Materials = existing.Materials
	proposal.CreatedAt = existing.CreatedAt
	if err := proposal.Normalize(); err != nil {
		return existing, err
	}
	if tracker != nil {
		tracker.setPreview(map[string]any{"title": proposal.Title, "lessonCount": proposal.TotalLessons(), "units": len(proposal.Units)}, "blueprint")
		tracker.setPhase("blueprint", 1, 1, "课程蓝图已生成")
	}
	return s.store.UpdateCourse(ctx, proposal, s.now())
}

func (s *Service) resumeBlueprintJob(ctx context.Context, job storage.CraftJob) (any, error) {
	var request blueprintDesignRequest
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
	if existing.Status == "ready" {
		return map[string]any{"ok": true, "course": s.courseViewFor(existing), "complete": true}, nil
	}
	jobCtx, tracker, err := s.resumeJobTracker(ctx, job, job.Total, "设计课程蓝图")
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	updated, designErr := s.designCourseInternal(jobCtx, tracker, existing, &request)
	return s.finishJobResponse(jobCtx, tracker, map[string]any{"ok": true, "course": s.courseViewFor(updated), "proposal": s.courseViewFor(updated)}, designErr)
}
