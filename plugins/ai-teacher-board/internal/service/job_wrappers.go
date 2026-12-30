package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	storage "ai_teacher_board/internal/storage/sqlite"
)

type jobWrappedRequest struct {
	CourseID string `json:"courseId,omitempty"`
	UnitID   string `json:"unitId,omitempty"`
	LessonID string `json:"lessonId,omitempty"`
}

// queueGenericJobIfAsync persists a queued job for a long-running request and
// strips the transport-only async flag so the resume path can decode the
// original payload strictly.
func (s *Service) queueGenericJobIfAsync(ctx context.Context, kind, courseID string, raw json.RawMessage, total int, label string) (any, bool, error) {
	var probe map[string]any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, false, err
	}
	flag, _ := probe["async"].(bool)
	if !flag {
		return nil, false, nil
	}
	delete(probe, "async")
	clean, err := json.Marshal(probe)
	if err != nil {
		return nil, false, err
	}
	job, err := s.store.CreateJob(ctx, storage.CraftJob{
		CourseID: courseID, Kind: kind, Status: "queued", Phase: "queued", Total: total,
		Label: "已排队，" + label, Request: clean,
	}, s.now())
	if err != nil {
		return nil, false, err
	}
	return map[string]any{"ok": true, "pending": true, "job": job}, true, nil
}

func rawCourseID(raw json.RawMessage) (string, string, string) {
	var req jobWrappedRequest
	_ = json.Unmarshal(raw, &req)
	return strings.TrimSpace(req.CourseID), strings.TrimSpace(req.UnitID), strings.TrimSpace(req.LessonID)
}

func (s *Service) wrapLessonGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	var probe struct {
		CourseID        string `json:"courseId,omitempty"`
		OutlineLessonID string `json:"outlineLessonId,omitempty"`
		LessonID        string `json:"lessonId,omitempty"`
		Async           bool   `json:"async,omitempty"`
		IdempotencyKey  string `json:"idempotencyKey,omitempty"`
	}
	_ = json.Unmarshal(raw, &probe)
	courseID := strings.TrimSpace(probe.CourseID)
	if probe.Async {
		return s.durableLessonGenerate(ctx, raw, courseID)
	}
	return s.withGenericJob(ctx, "lesson", courseID, json.RawMessage(raw), 1, "正在备课", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateLesson(jobCtx, raw)
	})
}

// durableLessonGenerate queues a lesson without holding the app request. The
// frontend follows the durable job with a fresh job_resume request so the
// model call is bound to an active authenticated request.
func (s *Service) durableLessonGenerate(ctx context.Context, raw json.RawMessage, courseID string) (any, error) {
	var request lessonGenerateRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Async = false
	request.CourseID = strings.TrimSpace(request.CourseID)
	request.OutlineLessonID = strings.TrimSpace(request.OutlineLessonID)
	request.LessonID = strings.TrimSpace(request.LessonID)
	if request.LessonID == "" && (request.CourseID == "" || request.OutlineLessonID == "") {
		return nil, errors.New("courseId and outlineLessonId (or lessonId) are required")
	}
	if request.CourseID != "" {
		value, err := s.store.GetCourse(ctx, request.CourseID)
		if err != nil {
			return nil, err
		}
		if value.Status != "ready" {
			return nil, errors.New("confirm the course blueprint before preparing lessons")
		}
	}
	normalized, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	job, err := s.store.CreateJob(ctx, storage.CraftJob{
		CourseID: courseID, Kind: "lesson", Status: "queued", Phase: "queued", Total: 1,
		Label: "已排队，准备备课", Request: normalized,
	}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "pending": true, "job": job}, nil
}

func (s *Service) wrapPracticeGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "practice", courseID, raw, 1, "正在命题"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "practice", courseID, json.RawMessage(raw), 1, "正在命题", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generatePractice(jobCtx, raw)
	})
}

func (s *Service) wrapFlashcardsGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "flashcards", courseID, raw, 1, "正在制作闪卡"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "flashcards", courseID, json.RawMessage(raw), 1, "正在制作闪卡", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateFlashcards(jobCtx, raw)
	})
}

func (s *Service) wrapBlueprintRevise(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "revise", courseID, raw, 1, "正在修改蓝图"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "revise", courseID, json.RawMessage(raw), 1, "正在修改蓝图", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.proposeBlueprintRevision(jobCtx, raw)
	})
}

func (s *Service) wrapSheetCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, unitID, _ := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "sheet", courseID, mapRaw(raw, map[string]any{"courseId": courseID, "unitId": unitID}), 1, "正在整理速查表"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "sheet", courseID, map[string]any{"courseId": courseID, "unitId": unitID}, 1, "正在整理速查表", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.saveSheet(jobCtx, raw)
	})
}

func (s *Service) wrapLessonAside(ctx context.Context, raw json.RawMessage) (any, error) {
	_, _, lessonID := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "aside", lessonID, raw, 1, "正在写旁支讲解"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "aside", lessonID, json.RawMessage(raw), 1, "正在写旁支讲解", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.createLessonAside(jobCtx, raw)
	})
}

func (s *Service) wrapAssistGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "assist", "", raw, 1, "正在准备板书答疑"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "assist", "", json.RawMessage(raw), 1, "正在准备板书答疑", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateAssist(jobCtx, raw)
	})
}

func (s *Service) wrapMaterialDigest(ctx context.Context, raw json.RawMessage) (any, error) {
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "digest", "", raw, 1, "正在消化资料"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "digest", "", json.RawMessage(raw), 1, "正在消化资料", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.digestMaterial(jobCtx, raw)
	})
}

func (s *Service) wrapStudioGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "studio", courseID, raw, 1, "正在生成学习材料"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "studio", courseID, json.RawMessage(raw), 1, "正在生成学习材料", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateStudio(jobCtx, raw)
	})
}

func (s *Service) wrapShortGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "short", "", raw, 1, "正在生成讲解短片"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "short", "", json.RawMessage(raw), 1, "正在生成讲解短片", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateShort(jobCtx, raw)
	})
}

func (s *Service) wrapPaperCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	if out, queued, err := s.queueGenericJobIfAsync(ctx, "paper", courseID, raw, 1, "正在命制模拟卷"); err != nil || queued {
		return out, err
	}
	return s.withGenericJob(ctx, "paper", courseID, json.RawMessage(raw), 1, "正在命制模拟卷", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.createPaper(jobCtx, raw)
	})
}

func mapRaw(raw json.RawMessage, fallback map[string]any) json.RawMessage {
	var probe map[string]any
	if json.Unmarshal(raw, &probe) != nil {
		probe = map[string]any{}
	}
	for key, value := range fallback {
		if _, ok := probe[key]; !ok || probe[key] == "" {
			probe[key] = value
		}
	}
	out, _ := json.Marshal(probe)
	return out
}
