package service

import (
	"context"
	"encoding/json"
	"strings"
)

type jobWrappedRequest struct {
	CourseID string `json:"courseId,omitempty"`
	UnitID   string `json:"unitId,omitempty"`
	LessonID string `json:"lessonId,omitempty"`
}

func rawCourseID(raw json.RawMessage) (string, string, string) {
	var req jobWrappedRequest
	_ = json.Unmarshal(raw, &req)
	return strings.TrimSpace(req.CourseID), strings.TrimSpace(req.UnitID), strings.TrimSpace(req.LessonID)
}

func (s *Service) wrapLessonGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "lesson", courseID, json.RawMessage(raw), 1, "正在备课", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateLesson(jobCtx, raw)
	})
}

func (s *Service) wrapPracticeGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "practice", courseID, json.RawMessage(raw), 1, "正在命题", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generatePractice(jobCtx, raw)
	})
}

func (s *Service) wrapFlashcardsGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "flashcards", courseID, json.RawMessage(raw), 1, "正在制作闪卡", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateFlashcards(jobCtx, raw)
	})
}

func (s *Service) wrapBlueprintRevise(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "revise", courseID, json.RawMessage(raw), 1, "正在修改蓝图", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.proposeBlueprintRevision(jobCtx, raw)
	})
}

func (s *Service) wrapSheetCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, unitID, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "sheet", courseID, map[string]any{"courseId": courseID, "unitId": unitID}, 1, "正在整理速查表", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.saveSheet(jobCtx, raw)
	})
}

func (s *Service) wrapLessonAside(ctx context.Context, raw json.RawMessage) (any, error) {
	_, _, lessonID := rawCourseID(raw)
	return s.withGenericJob(ctx, "aside", lessonID, json.RawMessage(raw), 1, "正在写旁支讲解", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.createLessonAside(jobCtx, raw)
	})
}

func (s *Service) wrapAssistGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	return s.withGenericJob(ctx, "assist", "", json.RawMessage(raw), 1, "正在准备板书答疑", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateAssist(jobCtx, raw)
	})
}

func (s *Service) wrapMaterialDigest(ctx context.Context, raw json.RawMessage) (any, error) {
	return s.withGenericJob(ctx, "digest", "", json.RawMessage(raw), 1, "正在消化资料", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.digestMaterial(jobCtx, raw)
	})
}

func (s *Service) wrapStudioGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "studio", courseID, json.RawMessage(raw), 1, "正在生成学习材料", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateStudio(jobCtx, raw)
	})
}

func (s *Service) wrapShortGenerate(ctx context.Context, raw json.RawMessage) (any, error) {
	return s.withGenericJob(ctx, "short", "", json.RawMessage(raw), 1, "正在生成讲解短片", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.generateShort(jobCtx, raw)
	})
}

func (s *Service) wrapPaperCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	courseID, _, _ := rawCourseID(raw)
	return s.withGenericJob(ctx, "paper", courseID, json.RawMessage(raw), 1, "正在命制模拟卷", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.createPaper(jobCtx, raw)
	})
}
