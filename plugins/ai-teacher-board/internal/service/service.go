// Package service exposes the AI teacher board through stable plugin methods.
package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/mastery"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const (
	PluginID       = "syntropy.ai-teacher-board"
	DefaultVersion = "0.6.2"
)

var Version = runtimeVersion(os.Getenv("SYNTROPY_PLUGIN_VERSION"))

func runtimeVersion(configured string) string {
	if version := strings.TrimSpace(configured); version != "" {
		return version
	}
	return DefaultVersion
}

var methods = []string{
	"teacher.dsh",
	"teacher.status",
	"teacher.sample_create",
	"teacher.lesson_create",
	"teacher.lesson_append",
	"teacher.lesson_list",
	"teacher.lesson_get",
	"teacher.lesson_export",
	"teacher.lesson_generate",
	"teacher.practice_generate",
	"teacher.flashcard_generate",
	"teacher.session_start",
	"teacher.session_current",
	"teacher.session_get",
	"teacher.session_advance",
	"teacher.session_seek",
	"teacher.session_answer",
	"teacher.answer_review",
	"teacher.mistakes_list",
	"teacher.mastery_list",
	"teacher.course_create",
	"teacher.course_update",
	"teacher.course_get",
	"teacher.course_list",
	"teacher.craft_start",
	"teacher.craft_blueprint",
	"teacher.blueprint_revise",
	"teacher.blueprint_apply",
	"teacher.sheet_create",
	"teacher.dashboard",
	"teacher.practice_create",
	"teacher.practice_list",
	"teacher.practice_start",
	"teacher.practice_attempt_list",
	"teacher.practice_answer",
	"teacher.practice_review",
	"teacher.flashcard_create",
	"teacher.flashcard_list",
	"teacher.flashcard_review",
	"teacher.profile_get",
	"teacher.profile_update",
	"teacher.plan_get",
	"teacher.request_create",
	"teacher.request_list",
	"teacher.request_update",
	"teacher.library_list",
	"teacher.chat_list",
	"teacher.chat_append",
	"teacher.chat_clear",
	"teacher.chat_send",
	"teacher.lesson_aside",
	"teacher.aside_list",
	"teacher.assist_generate",
	"teacher.material_upload",
	"teacher.material_get",
	"teacher.material_delete",
	"teacher.material_search",
	"teacher.material_digest",
	"teacher.course_import",
	"teacher.studio_generate",
	"teacher.studio_list",
	"teacher.studio_get",
	"teacher.studio_delete",
	"teacher.short_generate",
	"teacher.short_list",
	"teacher.short_get",
	"teacher.settings_get",
	"teacher.settings_update",
	"teacher.plan_save",
	"teacher.plan_add_exam",
	"teacher.plan_remove_exam",
	"teacher.plan_toggle_item",
	"teacher.exam_notes",
	"teacher.paper_create",
	"teacher.paper_list",
	"teacher.paper_start",
	"teacher.paper_get",
	"teacher.paper_answer",
	"teacher.paper_finish",
	"teacher.paper_delete",
	"teacher.project_get",
	"teacher.project_submit",
	"teacher.job_get",
	"teacher.job_list",
	"teacher.job_cancel",
	"teacher.job_resume",
	"teacher.craft_skeleton",
	"teacher.craft_expand",
	"teacher.assessment_list",
	"teacher.assessment_get",
	"teacher.assessment_create",
	"teacher.assessment_update",
	"teacher.assessment_delete",
	"teacher.assessment_generate",
	"teacher.assessment_start",
	"teacher.assessment_answer",
	"teacher.assessment_submit",
	"teacher.assessment_regrade",
	"teacher.assessment_reset",
	"teacher.exam_workdir_list",
	"teacher.exam_workdir_read",
	"teacher.exam_submit_items",
	"teacher.exam_grading_context",
	"teacher.exam_submit_grades",
}

type Service struct {
	store      *storage.Store
	now        func() time.Time
	newID      func(string) (string, error)
	hostCaller func(context.Context, pluginruntime.HostRequest, func(pluginruntime.HostEvent)) (json.RawMessage, error)
	jobMu      sync.Mutex
	compatMu   sync.Mutex
	activeJobs map[string]*activeJob
	uploadMu   sync.Mutex
}

func New(store *storage.Store) *Service {
	return &Service{store: store, now: func() time.Time { return time.Now().UTC() }, newID: lesson.NewID, activeJobs: map[string]*activeJob{}}
}

func (s *Service) Register(register func(string, func(context.Context, json.RawMessage) (any, error))) {
	for _, method := range methods {
		method := method
		register(method, func(ctx context.Context, raw json.RawMessage) (any, error) {
			return s.Handle(ctx, method, raw)
		})
	}
}

func (s *Service) Handle(ctx context.Context, method string, raw json.RawMessage) (any, error) {
	switch method {
	case "teacher.dsh":
		return s.handleDSH(ctx, raw)
	case "teacher.status":
		return s.status(ctx)
	case "teacher.sample_create":
		return s.createSample(ctx, raw)
	case "teacher.lesson_create":
		return s.createLesson(ctx, raw)
	case "teacher.lesson_append":
		return s.appendLesson(ctx, raw)
	case "teacher.lesson_list":
		return s.listLessons(ctx, raw)
	case "teacher.lesson_get":
		return s.getLesson(ctx, raw)
	case "teacher.lesson_export":
		return s.exportLesson(ctx, raw)
	case "teacher.lesson_generate":
		return s.wrapLessonGenerate(ctx, raw)
	case "teacher.practice_generate":
		return s.wrapPracticeGenerate(ctx, raw)
	case "teacher.flashcard_generate":
		return s.wrapFlashcardsGenerate(ctx, raw)
	case "teacher.session_start":
		return s.startSession(ctx, raw)
	case "teacher.session_current":
		return s.currentSession(ctx)
	case "teacher.session_get":
		return s.getSession(ctx, raw)
	case "teacher.session_advance":
		return s.advanceSession(ctx, raw)
	case "teacher.session_seek":
		return s.seekSession(ctx, raw)
	case "teacher.session_answer":
		return s.answerSession(ctx, raw)
	case "teacher.answer_review":
		return s.reviewAnswer(ctx, raw)
	case "teacher.mistakes_list":
		return s.listMistakes(ctx, raw)
	case "teacher.mastery_list":
		return s.listMastery(ctx)
	case "teacher.course_create":
		return s.createCourse(ctx, raw)
	case "teacher.course_update":
		return s.updateCourse(ctx, raw)
	case "teacher.course_get":
		return s.getCourse(ctx, raw)
	case "teacher.course_list":
		return s.listCourses(ctx)
	case "teacher.craft_start":
		return s.craftStartWithJob(ctx, raw)
	case "teacher.craft_blueprint":
		return s.craftBlueprintWithJob(ctx, raw)
	case "teacher.craft_skeleton":
		return s.craftSkeleton(ctx, raw)
	case "teacher.craft_expand":
		return s.craftExpand(ctx, raw)
	case "teacher.job_get":
		return s.jobGet(ctx, raw)
	case "teacher.job_list":
		return s.jobList(ctx, raw)
	case "teacher.job_cancel":
		return s.jobCancel(ctx, raw)
	case "teacher.job_resume":
		return s.jobResume(ctx, raw)
	case "teacher.blueprint_revise":
		return s.wrapBlueprintRevise(ctx, raw)
	case "teacher.blueprint_apply":
		return s.applyBlueprintRevision(ctx, raw)
	case "teacher.sheet_create":
		return s.wrapSheetCreate(ctx, raw)
	case "teacher.dashboard":
		return s.dashboard(ctx)
	case "teacher.practice_create":
		return s.createPracticeSet(ctx, raw)
	case "teacher.practice_list":
		return s.listPracticeSets(ctx)
	case "teacher.practice_start":
		return s.startPracticeSet(ctx, raw)
	case "teacher.practice_attempt_list":
		return s.listPracticeAttempts(ctx, raw)
	case "teacher.practice_answer":
		return s.answerPractice(ctx, raw)
	case "teacher.practice_review":
		return s.reviewPractice(ctx, raw)
	case "teacher.flashcard_create":
		return s.createFlashcards(ctx, raw)
	case "teacher.flashcard_list":
		return s.listFlashcards(ctx, raw)
	case "teacher.flashcard_review":
		return s.reviewFlashcard(ctx, raw)
	case "teacher.profile_get":
		return s.getProfile(ctx)
	case "teacher.profile_update":
		return s.updateProfile(ctx, raw)
	case "teacher.plan_get":
		return s.getPlan(ctx, raw)
	case "teacher.request_create":
		return s.createRequest(ctx, raw)
	case "teacher.request_list":
		return s.listRequests(ctx, raw)
	case "teacher.request_update":
		return s.updateRequest(ctx, raw)
	case "teacher.library_list":
		return s.library(ctx)
	case "teacher.chat_list":
		return s.listChat(ctx, raw)
	case "teacher.chat_append":
		return s.appendChat(ctx, raw)
	case "teacher.chat_clear":
		return s.clearChat(ctx)
	case "teacher.chat_send":
		return s.chatSend(ctx, raw)
	case "teacher.lesson_aside":
		return s.wrapLessonAside(ctx, raw)
	case "teacher.aside_list":
		return s.listLessonAsides(ctx, raw)
	case "teacher.assist_generate":
		return s.wrapAssistGenerate(ctx, raw)
	case "teacher.material_upload":
		return s.uploadMaterial(ctx, raw)
	case "teacher.material_get":
		return s.getMaterial(ctx, raw)
	case "teacher.material_delete":
		return s.deleteMaterial(ctx, raw)
	case "teacher.material_search":
		return s.searchMaterials(ctx, raw)
	case "teacher.course_import":
		return s.importCoursePack(ctx, raw)
	case "teacher.material_digest":
		return s.wrapMaterialDigest(ctx, raw)
	case "teacher.studio_generate":
		return s.wrapStudioGenerate(ctx, raw)
	case "teacher.studio_list":
		return s.listStudio(ctx, raw)
	case "teacher.studio_get":
		return s.getStudio(ctx, raw)
	case "teacher.studio_delete":
		return s.deleteStudio(ctx, raw)
	case "teacher.short_generate":
		return s.wrapShortGenerate(ctx, raw)
	case "teacher.short_list":
		return s.listShorts(ctx, raw)
	case "teacher.short_get":
		return s.getShort(ctx, raw)
	case "teacher.settings_get":
		return s.getSettings(ctx)
	case "teacher.settings_update":
		return s.updateSettings(ctx, raw)
	case "teacher.plan_save":
		return s.savePlan(ctx, raw)
	case "teacher.plan_add_exam":
		return s.addPlanExam(ctx, raw)
	case "teacher.plan_remove_exam":
		return s.removePlanExam(ctx, raw)
	case "teacher.plan_toggle_item":
		return s.togglePlanItem(ctx, raw)
	case "teacher.paper_create":
		return s.wrapPaperCreate(ctx, raw)
	case "teacher.paper_list":
		return s.listPapers(ctx, raw)
	case "teacher.paper_start":
		return s.startPaper(ctx, raw)
	case "teacher.paper_get":
		return s.getPaper(ctx, raw)
	case "teacher.paper_answer":
		return s.answerPaper(ctx, raw)
	case "teacher.paper_finish":
		return s.finishPaper(ctx, raw)
	case "teacher.paper_delete":
		return s.deletePaper(ctx, raw)
	case "teacher.project_get":
		return s.projectGet(ctx, raw)
	case "teacher.project_submit":
		return s.projectSubmit(ctx, raw)
	case "teacher.exam_notes":
		return s.saveExamNotes(ctx, raw)
	case "teacher.assessment_list":
		return s.assessmentList(ctx)
	case "teacher.assessment_get":
		return s.assessmentGet(ctx, raw)
	case "teacher.assessment_create":
		return s.assessmentCreate(ctx, raw)
	case "teacher.assessment_update":
		return s.assessmentUpdate(ctx, raw)
	case "teacher.assessment_delete":
		return s.assessmentDelete(ctx, raw)
	case "teacher.assessment_generate":
		return s.assessmentGenerate(ctx, raw)
	case "teacher.assessment_start":
		return s.assessmentStart(ctx, raw)
	case "teacher.assessment_answer":
		return s.assessmentAnswer(ctx, raw)
	case "teacher.assessment_submit":
		return s.assessmentSubmit(ctx, raw)
	case "teacher.assessment_regrade":
		return s.assessmentRegrade(ctx, raw)
	case "teacher.assessment_reset", "teacher.assessment_reset_attempt":
		return s.assessmentDeleteAttempt(ctx, raw)
	case "teacher.exam_workdir_list", "teacher.exam_workdir_read", "teacher.exam_submit_items",
		"teacher.exam_grading_context", "teacher.exam_submit_grades":
		return s.handleAssessmentAgentTool(ctx, method, raw)
	default:
		return nil, fmt.Errorf("method not found: %s", method)
	}
}

func (s *Service) status(ctx context.Context) (any, error) {
	schema, err := s.store.SchemaVersion(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := s.store.Stats(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status": "healthy", "pluginId": PluginID, "version": Version,
		"databaseSchema": schema, "stats": stats,
	}, nil
}

type lessonCreateRequest struct {
	Lesson         lesson.Lesson `json:"lesson"`
	IdempotencyKey string        `json:"idempotencyKey,omitempty"`
}

func (s *Service) createSample(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		IdempotencyKey string `json:"idempotencyKey,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	value, err := lesson.Sample()
	if err != nil {
		return nil, err
	}
	key := bounded(strings.TrimSpace(request.IdempotencyKey), 160)
	if key == "" {
		key = lesson.SampleIdempotencyKey
	}
	return s.persistLesson(ctx, value, key)
}

func (s *Service) createLesson(ctx context.Context, raw json.RawMessage) (any, error) {
	var request lessonCreateRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	value := request.Lesson
	if err := value.Normalize(); err != nil {
		return nil, err
	}
	if err := s.validateLessonCourseLink(ctx, value); err != nil {
		return nil, err
	}
	value.SourceFormat = "syntropy.ai-teacher-board/structured-v1"
	key := s.idempotencyKey("lesson", request.IdempotencyKey)
	created, err := s.persistLesson(ctx, value, key)
	if err != nil {
		return nil, err
	}
	if created.CourseID != "" && created.OutlineLessonID != "" {
		if _, attachErr := s.store.AttachCourseLesson(ctx, created.CourseID, created.OutlineLessonID, created.ID, created.UpdatedAt); attachErr != nil {
			return nil, fmt.Errorf("lesson saved but course outline was not linked: %w", attachErr)
		}
	}
	return created, nil
}

func (s *Service) persistLesson(ctx context.Context, value lesson.Lesson, idempotencyKey string) (lesson.Lesson, error) {
	value.IdempotencyKey = ""
	value.ID = ""
	value.CreatedAt = time.Time{}
	value.UpdatedAt = time.Time{}
	if err := value.Normalize(); err != nil {
		return lesson.Lesson{}, err
	}
	requestHash := hashRequest(value)
	id, err := s.newID("les")
	if err != nil {
		return lesson.Lesson{}, err
	}
	now := s.now()
	value.ID = id
	value.CreatedAt = now
	value.UpdatedAt = now
	return s.store.CreateLesson(ctx, value, idempotencyKey, requestHash)
}

func (s *Service) appendLesson(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		LessonID       string        `json:"lessonId"`
		Steps          []lesson.Step `json:"steps"`
		IdempotencyKey string        `json:"idempotencyKey,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.LessonID = bounded(strings.TrimSpace(request.LessonID), 120)
	if request.LessonID == "" {
		return nil, errors.New("lessonId is required")
	}
	if len(request.Steps) == 0 {
		return nil, errors.New("steps must contain at least one teaching step")
	}
	key := s.idempotencyKey("append", request.IdempotencyKey)
	requestHash := hashRequest(map[string]any{"lessonId": request.LessonID, "steps": request.Steps})
	if existingLessonID, existingHash, found, lookupErr := s.store.LookupAppend(ctx, key); lookupErr != nil {
		return nil, lookupErr
	} else if found {
		if existingLessonID != request.LessonID || existingHash != requestHash {
			return nil, storage.ErrIdempotencyConflict
		}
		return s.store.GetLesson(ctx, request.LessonID)
	}
	existing, err := s.store.GetLesson(ctx, request.LessonID)
	if err != nil {
		return nil, err
	}
	combined := existing
	combined.Steps = append(append([]lesson.Step(nil), existing.Steps...), request.Steps...)
	if err := combined.Normalize(); err != nil {
		return nil, err
	}
	start := len(existing.Steps)
	newSteps := append([]lesson.Step(nil), combined.Steps[start:]...)
	known := make(map[string]struct{}, len(combined.Steps))
	for _, step := range combined.Steps {
		known[step.ID] = struct{}{}
	}
	for _, step := range newSteps {
		if step.Aside != nil {
			if _, exists := known[step.Aside.AnchorStepID]; !exists {
				return nil, fmt.Errorf("aside %q refers to unknown step %q", step.ID, step.Aside.AnchorStepID)
			}
			if step.Aside.AnchorStepID == step.ID {
				return nil, fmt.Errorf("aside %q cannot anchor to itself", step.ID)
			}
		}
	}
	return s.store.AppendSteps(ctx, request.LessonID, key, requestHash, newSteps, s.now())
}

func (s *Service) listLessons(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Search string `json:"search,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	lessons, err := s.store.ListLessons(ctx, bounded(strings.TrimSpace(request.Search), 120))
	if err != nil {
		return nil, err
	}
	return map[string]any{"lessons": lessons, "count": len(lessons)}, nil
}

func (s *Service) getLesson(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "lessonId")
	if err != nil {
		return nil, err
	}
	return s.store.GetLesson(ctx, request)
}

func (s *Service) exportLesson(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "lessonId")
	if err != nil {
		return nil, err
	}
	value, err := s.store.GetLesson(ctx, request)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"filename": "lesson-" + value.ID + ".md", "contentType": "text/markdown; charset=utf-8",
		"content": lesson.Markdown(value),
	}, nil
}

type sessionStartRequest struct {
	LessonID       string `json:"lessonId"`
	StartStepID    string `json:"startStepId,omitempty"`
	StartCheckID   string `json:"startCheckId,omitempty"`
	Mode           string `json:"mode,omitempty"`
	Restart        bool   `json:"restart,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
}

func (s *Service) startSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var request sessionStartRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.LessonID = bounded(strings.TrimSpace(request.LessonID), 120)
	if request.LessonID == "" {
		return nil, errors.New("lessonId is required")
	}
	value, err := s.store.GetLesson(ctx, request.LessonID)
	if err != nil {
		return nil, err
	}
	playback := value.PlaybackSteps()
	startIndex := 0
	startStepID := ""
	if len(playback) > 0 {
		startStepID = playback[0].ID
	}
	if request.StartStepID != "" || request.StartCheckID != "" {
		found := false
		for index, step := range playback {
			if request.StartStepID != "" && step.ID == request.StartStepID {
				startIndex, startStepID, found = index, step.ID, true
				break
			}
			if request.StartCheckID != "" && step.Check != nil && step.Check.ID == request.StartCheckID {
				startIndex, startStepID, found = index, step.ID, true
				break
			}
		}
		if !found {
			return nil, errors.New("start step or check was not found in this lesson")
		}
	}
	if request.IdempotencyKey == "" && !request.Restart && request.StartStepID == "" && request.StartCheckID == "" {
		if active, currentErr := s.store.ActiveSessionForLesson(ctx, request.LessonID); currentErr == nil {
			return s.sessionView(ctx, active)
		}
	}
	mode := strings.TrimSpace(request.Mode)
	if mode == "" {
		if startIndex > 0 {
			mode = "review"
		} else {
			mode = "lesson"
		}
	}
	switch mode {
	case "lesson", "review", "remedial", "challenge":
	default:
		return nil, fmt.Errorf("unsupported session mode %q", mode)
	}
	key := s.idempotencyKey("session", request.IdempotencyKey)
	requestHash := hashRequest(map[string]any{
		"lessonId": request.LessonID, "startStepId": startStepID, "mode": mode, "restart": request.Restart,
	})
	id, err := s.newID("ses")
	if err != nil {
		return nil, err
	}
	now := s.now()
	created, err := s.store.CreateSession(ctx, storage.Session{
		ID: id, LessonID: request.LessonID, Mode: mode, State: storage.SessionActive,
		CurrentIndex: startIndex, CurrentStepID: startStepID, StartedAt: now, UpdatedAt: now,
	}, key, requestHash)
	if err != nil {
		return nil, err
	}
	return s.sessionView(ctx, created)
}

func (s *Service) currentSession(ctx context.Context) (any, error) {
	active, err := s.store.CurrentSession(ctx)
	if errors.Is(err, storage.ErrNotFound) {
		return map[string]any{"session": nil}, nil
	}
	if err != nil {
		return nil, err
	}
	view, err := s.sessionView(ctx, active)
	if err != nil {
		return nil, err
	}
	return map[string]any{"session": view}, nil
}

func (s *Service) getSession(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "sessionId")
	if err != nil {
		return nil, err
	}
	session, err := s.store.GetSession(ctx, request)
	if err != nil {
		return nil, err
	}
	return s.sessionView(ctx, session)
}

type sessionAdvanceRequest struct {
	SessionID            string `json:"sessionId"`
	Delta                int    `json:"delta,omitempty"`
	ExpectedIndex        *int   `json:"expectedIndex,omitempty"`
	RequireCheckComplete *bool  `json:"requireCheckComplete,omitempty"`
}

func (s *Service) advanceSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var request sessionAdvanceRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.SessionID = bounded(strings.TrimSpace(request.SessionID), 120)
	if request.SessionID == "" {
		return nil, errors.New("sessionId is required")
	}
	session, lessonValue, playback, currentIndex, err := s.sessionContext(ctx, request.SessionID)
	if err != nil {
		return nil, err
	}
	if request.ExpectedIndex != nil && *request.ExpectedIndex != currentIndex {
		return nil, storage.ErrConflict
	}
	delta := request.Delta
	if delta == 0 {
		delta = 1
	}
	if delta != 1 && delta != -1 {
		return nil, errors.New("delta must be 1 or -1")
	}
	nextIndex := currentIndex + delta
	nextState := storage.SessionActive
	nextStepID := ""
	if delta < 0 {
		if session.State == storage.SessionCompleted {
			nextIndex = len(playback) - 1
		} else if nextIndex < 0 {
			nextIndex = 0
		}
		if len(playback) == 0 || nextIndex < 0 {
			return nil, errors.New("session has no previous step")
		}
		nextIndex = min(nextIndex, len(playback)-1)
		nextStepID = playback[nextIndex].ID
	} else {
		if session.State == storage.SessionCompleted {
			return nil, errors.New("session is already complete")
		}
		if currentIndex < 0 || currentIndex >= len(playback) {
			return nil, errors.New("session position is no longer valid")
		}
		currentStep := playback[currentIndex]
		if currentStep.Check != nil {
			answers, answerErr := s.store.AnswersForSession(ctx, session.ID)
			if answerErr != nil {
				return nil, answerErr
			}
			if !checkAnsweredByID(answers, currentStep.Check.ID) && (request.RequireCheckComplete == nil || *request.RequireCheckComplete) {
				return nil, errors.New("complete the current check before advancing")
			}
		}
		if nextIndex >= len(playback) {
			nextState = storage.SessionCompleted
			nextIndex = len(playback)
			nextStepID = ""
		} else {
			nextStepID = playback[nextIndex].ID
		}
	}
	now := s.now()
	updated, err := s.store.MoveSession(ctx, session.ID, currentIndex, nextIndex, nextStepID, nextState, now, map[string]any{
		"fromIndex": currentIndex, "toIndex": nextIndex, "delta": delta, "stepId": nextStepID,
	})
	if err != nil {
		return nil, err
	}
	return s.sessionViewWithLesson(ctx, updated, lessonValue, playback)
}

func (s *Service) seekSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		SessionID     string `json:"sessionId"`
		TargetIndex   int    `json:"targetIndex"`
		ExpectedIndex *int   `json:"expectedIndex,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.SessionID = bounded(strings.TrimSpace(request.SessionID), 120)
	if request.SessionID == "" {
		return nil, errors.New("sessionId is required")
	}
	session, value, playback, currentIndex, err := s.sessionContext(ctx, request.SessionID)
	if err != nil {
		return nil, err
	}
	if request.ExpectedIndex != nil && *request.ExpectedIndex != currentIndex {
		return nil, storage.ErrConflict
	}
	if len(playback) == 0 || request.TargetIndex < 0 || request.TargetIndex >= len(playback) {
		return nil, errors.New("targetIndex is outside the lesson")
	}
	if request.TargetIndex > currentIndex {
		return nil, errors.New("a classroom session can only seek backward; advance through checks instead")
	}
	nextStepID := playback[request.TargetIndex].ID
	updated, err := s.store.MoveSession(ctx, session.ID, currentIndex, request.TargetIndex, nextStepID, storage.SessionActive, s.now(), map[string]any{
		"fromIndex": currentIndex, "toIndex": request.TargetIndex, "stepId": nextStepID, "seek": true,
	})
	if err != nil {
		return nil, err
	}
	return s.sessionViewWithLesson(ctx, updated, value, playback)
}

type sessionAnswerRequest struct {
	SessionID  string `json:"sessionId"`
	CheckID    string `json:"checkId"`
	Answer     any    `json:"answer"`
	AnswerKey  string `json:"answerKey,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	HintsUsed  int    `json:"hintsUsed,omitempty"`
}

type answerResult struct {
	Answer      storage.Answer `json:"answer"`
	Explanation string         `json:"explanation,omitempty"`
	Session     sessionView    `json:"session"`
}

func (s *Service) answerSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var request sessionAnswerRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.SessionID = bounded(strings.TrimSpace(request.SessionID), 120)
	request.CheckID = bounded(strings.TrimSpace(request.CheckID), 120)
	if request.SessionID == "" || request.CheckID == "" {
		return nil, errors.New("sessionId and checkId are required")
	}
	if !validAnswerValue(request.Answer) {
		return nil, errors.New("answer is required")
	}
	confidence := strings.ToLower(strings.TrimSpace(request.Confidence))
	switch confidence {
	case "", "sure", "unsure", "guess":
	default:
		return nil, fmt.Errorf("unsupported confidence %q", confidence)
	}
	if request.HintsUsed < 0 {
		request.HintsUsed = 0
	}
	if request.HintsUsed > 5 {
		request.HintsUsed = 5
	}
	session, lessonValue, playback, currentIndex, err := s.sessionContext(ctx, request.SessionID)
	if err != nil {
		return nil, err
	}
	if session.State != storage.SessionActive || currentIndex < 0 || currentIndex >= len(playback) {
		return nil, errors.New("session is not at an answerable step")
	}
	step := playback[currentIndex]
	if step.Check == nil || step.Check.ID != request.CheckID {
		return nil, errors.New("checkId is not the current lesson check")
	}
	answerKey := bounded(strings.TrimSpace(request.AnswerKey), 160)
	if answerKey == "" {
		answerKey, err = s.newID("attempt")
		if err != nil {
			return nil, err
		}
	}
	grade := lesson.Grade(*step.Check, request.Answer)
	concepts := conceptEvidence(lessonValue, step, step.Check)
	now := s.now()
	answer, err := s.store.SaveAnswer(ctx, storage.AnswerInput{
		SessionID: session.ID, LessonID: lessonValue.ID, StepID: step.ID, CheckID: step.Check.ID,
		AnswerKey: answerKey, Value: request.Answer, Confidence: confidence, HintsUsed: request.HintsUsed,
		Correct: grade.Correct, NeedsReview: grade.NeedsReview, Feedback: grade.Feedback,
		Prompt: step.Check.Prompt, Concepts: concepts, Now: now,
	})
	if err != nil {
		return nil, err
	}
	view, err := s.sessionViewWithLesson(ctx, session, lessonValue, playback)
	if err != nil {
		return nil, err
	}
	return answerResult{Answer: answer, Explanation: step.Check.Explanation, Session: view}, nil
}

type reviewRequest struct {
	AnswerID string `json:"answerId"`
	Correct  bool   `json:"correct"`
	Feedback string `json:"feedback,omitempty"`
}

func (s *Service) reviewAnswer(ctx context.Context, raw json.RawMessage) (any, error) {
	var request reviewRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.AnswerID = bounded(strings.TrimSpace(request.AnswerID), 120)
	if request.AnswerID == "" {
		return nil, errors.New("answerId is required")
	}
	existing, err := s.store.GetAnswer(ctx, request.AnswerID)
	if err != nil {
		return nil, err
	}
	if !existing.NeedsReview {
		return nil, errors.New("answer has already been reviewed")
	}
	value, err := s.store.GetLesson(ctx, existing.LessonID)
	if err != nil {
		return nil, err
	}
	step, check := findCheck(value, existing.CheckID)
	if check == nil {
		return nil, errors.New("the answered check no longer exists")
	}
	feedback := bounded(strings.TrimSpace(request.Feedback), 3000)
	if feedback == "" {
		if request.Correct {
			feedback = "教师复核：回答正确。"
		} else {
			feedback = "教师复核：答案还需要修正，请回看板书后重试。"
		}
	}
	answer, err := s.store.ReviewAnswer(ctx, storage.ReviewInput{
		ID: request.AnswerID, Correct: request.Correct, Feedback: feedback, Prompt: check.Prompt,
		Concepts: conceptEvidence(value, step, check), Now: s.now(),
	})
	if err != nil {
		return nil, err
	}
	session, err := s.store.GetSession(ctx, answer.SessionID)
	if err != nil {
		return nil, err
	}
	view, err := s.sessionView(ctx, session)
	if err != nil {
		return nil, err
	}
	return answerResult{Answer: answer, Session: view}, nil
}

type sessionView struct {
	Session              storage.Session       `json:"session"`
	Lesson               lesson.Lesson         `json:"lesson"`
	TotalSteps           int                   `json:"totalSteps"`
	ProgressPercent      int                   `json:"progressPercent"`
	CurrentStep          *lesson.Step          `json:"currentStep,omitempty"`
	CurrentCheckAnswered bool                  `json:"currentCheckAnswered"`
	CanAdvance           bool                  `json:"canAdvance"`
	Answers              []storage.Answer      `json:"answers"`
	PendingReviews       int                   `json:"pendingReviews"`
	Recommendation       string                `json:"recommendation"`
	Events               []storage.Event       `json:"events,omitempty"`
	Asides               []storage.LessonAside `json:"asides,omitempty"`
}

func (s *Service) sessionView(ctx context.Context, session storage.Session) (sessionView, error) {
	value, err := s.store.GetLesson(ctx, session.LessonID)
	if err != nil {
		return sessionView{}, err
	}
	return s.sessionViewWithLesson(ctx, session, value, value.PlaybackSteps())
}

func (s *Service) sessionViewWithLesson(ctx context.Context, session storage.Session, value lesson.Lesson, playback []lesson.Step) (sessionView, error) {
	currentIndex := playbackIndex(session, playback)
	session.CurrentIndex = currentIndex
	if session.State == storage.SessionCompleted {
		session.CurrentStepID = ""
	} else if currentIndex >= 0 && currentIndex < len(playback) {
		session.CurrentStepID = playback[currentIndex].ID
	}
	answers, err := s.store.AnswersForSession(ctx, session.ID)
	if err != nil {
		return sessionView{}, err
	}
	events, err := s.store.ListEvents(ctx, session.ID, 200)
	if err != nil {
		return sessionView{}, err
	}
	states, err := s.store.ListMastery(ctx)
	if err != nil {
		return sessionView{}, err
	}
	viewLesson := sanitizedLesson(value, playback)
	var current *lesson.Step
	checkAnswered := true
	canAdvance := false
	if session.State == storage.SessionCompleted {
		currentIndex = len(playback)
		checkAnswered = true
		canAdvance = false
	} else if currentIndex >= 0 && currentIndex < len(playback) {
		step := viewLesson.Steps[currentIndex]
		current = &step
		checkAnswered = playback[currentIndex].Check == nil || checkAnsweredByID(answers, playback[currentIndex].Check.ID)
		canAdvance = checkAnswered
	}
	pending := 0
	for _, answer := range answers {
		if answer.NeedsReview {
			pending++
		}
	}
	progress := 0
	if len(playback) > 0 {
		progress = currentIndex * 100 / len(playback)
		if progress > 100 {
			progress = 100
		}
	}
	asides, _ := s.store.ListLessonAsides(ctx, value.ID)
	return sessionView{
		Session: session, Lesson: viewLesson, TotalSteps: len(playback), ProgressPercent: progress,
		CurrentStep: current, CurrentCheckAnswered: checkAnswered, CanAdvance: canAdvance,
		Answers: answers, PendingReviews: pending,
		Recommendation: recommendationForLesson(states, value), Events: events, Asides: asides,
	}, nil
}

type masteryItem struct {
	mastery.State
	Percent int    `json:"percent"`
	Stage   string `json:"stage"`
}

func (s *Service) listMastery(ctx context.Context) (any, error) {
	states, err := s.store.ListMastery(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]masteryItem, 0, len(states))
	for _, state := range states {
		items = append(items, masteryItem{State: state, Percent: mastery.Percent(state), Stage: mastery.Stage(state)})
	}
	return map[string]any{"concepts": items, "recommendation": mastery.Recommendation(states)}, nil
}

type mistakeItem struct {
	storage.Mistake
	Due bool `json:"due"`
}

func (s *Service) listMistakes(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		IncludeResolved bool `json:"includeResolved,omitempty"`
		DueOnly         bool `json:"dueOnly,omitempty"`
		Limit           int  `json:"limit,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	items, err := s.store.ListMistakes(ctx, request.IncludeResolved, request.Limit)
	if err != nil {
		return nil, err
	}
	now := s.now()
	result := make([]mistakeItem, 0, len(items))
	open, due := 0, 0
	for _, item := range items {
		isDue := item.ResolvedAt == nil && !now.Before(item.DueAt)
		if item.ResolvedAt == nil {
			open++
			if isDue {
				due++
			}
		}
		if request.DueOnly && !isDue {
			continue
		}
		result = append(result, mistakeItem{Mistake: item, Due: isDue})
	}
	return map[string]any{"mistakes": result, "open": open, "due": due}, nil
}

func (s *Service) sessionContext(ctx context.Context, sessionID string) (storage.Session, lesson.Lesson, []lesson.Step, int, error) {
	session, err := s.store.GetSession(ctx, sessionID)
	if err != nil {
		return storage.Session{}, lesson.Lesson{}, nil, 0, err
	}
	value, err := s.store.GetLesson(ctx, session.LessonID)
	if err != nil {
		return storage.Session{}, lesson.Lesson{}, nil, 0, err
	}
	playback := value.PlaybackSteps()
	return session, value, playback, playbackIndex(session, playback), nil
}

func playbackIndex(session storage.Session, playback []lesson.Step) int {
	if session.State == storage.SessionCompleted {
		return len(playback)
	}
	if session.CurrentStepID != "" {
		for index, step := range playback {
			if step.ID == session.CurrentStepID {
				return index
			}
		}
	}
	if session.CurrentIndex < 0 {
		return 0
	}
	if session.CurrentIndex > len(playback)-1 {
		return max(0, len(playback)-1)
	}
	return session.CurrentIndex
}

func sanitizedLesson(value lesson.Lesson, playback []lesson.Step) lesson.Lesson {
	view := value
	view.Steps = make([]lesson.Step, len(playback))
	for index, step := range playback {
		copied := step
		copied.ConceptIDs = append([]string(nil), step.ConceptIDs...)
		copied.Ops = append([]lesson.Op(nil), step.Ops...)
		if step.Aside != nil {
			aside := *step.Aside
			copied.Aside = &aside
		}
		if step.Check != nil {
			check := *step.Check
			check.Answer = nil
			check.Explanation = ""
			check.Rubric = nil
			check.Options = append([]string(nil), step.Check.Options...)
			check.Hints = append([]string(nil), step.Check.Hints...)
			check.ConceptIDs = append([]string(nil), step.Check.ConceptIDs...)
			copied.Check = &check
		}
		view.Steps[index] = copied
	}
	view.IdempotencyKey = ""
	return view
}

func checkAnsweredByID(answers []storage.Answer, checkID string) bool {
	for _, answer := range answers {
		if answer.CheckID == checkID {
			return true
		}
	}
	return false
}

func conceptEvidence(value lesson.Lesson, step lesson.Step, check *lesson.Check) []storage.ConceptEvidence {
	labels := make(map[string]string, len(value.Concepts))
	for _, concept := range value.Concepts {
		labels[concept.ID] = concept.Label
	}
	ids := step.ConceptIDs
	if check != nil && len(check.ConceptIDs) > 0 {
		ids = check.ConceptIDs
	}
	seen := map[string]struct{}{}
	result := make([]storage.ConceptEvidence, 0, len(ids))
	for _, id := range ids {
		if _, exists := seen[id]; exists || strings.TrimSpace(id) == "" {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, storage.ConceptEvidence{ConceptID: id, Label: labels[id]})
	}
	return result
}

func recommendationForLesson(states []mastery.State, value lesson.Lesson) string {
	known := map[string]struct{}{}
	for _, concept := range value.Concepts {
		known[concept.ID] = struct{}{}
	}
	for _, step := range value.Steps {
		for _, id := range step.ConceptIDs {
			known[id] = struct{}{}
		}
	}
	relevant := make([]mastery.State, 0)
	for _, state := range states {
		if _, exists := known[state.ConceptID]; exists {
			relevant = append(relevant, state)
		}
	}
	if len(relevant) == 0 {
		return "continue"
	}
	return mastery.Recommendation(relevant)
}

func findCheck(value lesson.Lesson, checkID string) (lesson.Step, *lesson.Check) {
	for _, step := range value.Steps {
		if step.Check != nil && step.Check.ID == checkID {
			return step, step.Check
		}
	}
	return lesson.Step{}, nil
}

func decodeIDRequest(raw json.RawMessage, field string) (string, error) {
	var value map[string]json.RawMessage
	if err := decodeStrict(raw, &value); err != nil {
		return "", err
	}
	for key := range value {
		if key != field {
			return "", fmt.Errorf("unknown field %q", key)
		}
	}
	var id string
	if err := json.Unmarshal(value[field], &id); err != nil {
		return "", fmt.Errorf("%s must be a string", field)
	}
	id = bounded(strings.TrimSpace(id), 120)
	if id == "" {
		return "", fmt.Errorf("%s is required", field)
	}
	return id, nil
}

func mustRaw(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func decodeStrict(raw json.RawMessage, target any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode request: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request contains trailing JSON")
	}
	return nil
}

func (s *Service) idempotencyKey(prefix, supplied string) string {
	if key := bounded(strings.TrimSpace(supplied), 160); key != "" {
		return key
	}
	key, err := s.newID("idem-" + prefix)
	if err != nil {
		return prefix + "-" + fmt.Sprint(s.now().UnixNano())
	}
	return bounded(key, 160)
}

func hashRequest(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("marshal-error:%T", value)
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func bounded(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	return string(runes)
}

func validAnswerValue(value any) bool {
	switch answer := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(answer) != ""
	case float64, float32, int, int64, json.Number, bool:
		return true
	case []any:
		return len(answer) > 0
	case []string:
		return len(answer) > 0
	default:
		return true
	}
}
