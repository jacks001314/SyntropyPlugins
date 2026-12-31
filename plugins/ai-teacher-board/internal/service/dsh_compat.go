package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	storage "ai_teacher_board/internal/storage/sqlite"
)

const dshStateDocument = "dsh_state"
const dshJobDocument = "dsh_jobs"

type dshError struct {
	Code    string
	Message string
}

func (e *dshError) Error() string { return e.Message }

func dshErr(code, message string) *dshError {
	return &dshError{Code: code, Message: message}
}

func dshUnsupported(feature string) *dshError {
	return dshErr("unsupported", feature+" 暂不支持")
}

type dshFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type dshExamReq struct {
	Text        string   `json:"text"`
	PictureIDs  []string `json:"pictureIds"`
	MaterialIDs []string `json:"materialIds"`
	SampleIDs   []string `json:"sampleIds"`
}

type dshCompatState struct {
	HiddenCourses     map[string]bool                      `json:"hiddenCourses,omitempty"`
	MaterialTitles    map[string]string                    `json:"materialTitles,omitempty"`
	MaterialFolders   map[string]string                    `json:"materialFolders,omitempty"`
	MaterialOriginals map[string]int                       `json:"materialOriginals,omitempty"`
	MaterialOCR       map[string]map[string]any            `json:"materialOCR,omitempty"`
	Folders           []dshFolder                          `json:"folders,omitempty"`
	Positions         map[string]int                       `json:"positions,omitempty"`
	Completed         map[string]bool                      `json:"completed,omitempty"`
	QuizSets          map[string]string                    `json:"quizSets,omitempty"`
	DrillSets         map[string]string                    `json:"drillSets,omitempty"`
	ExamRequirements  map[string]dshExamReq                `json:"examRequirements,omitempty"`
	Settings          map[string]any                       `json:"settings,omitempty"`
	Profile           map[string]any                       `json:"profile,omitempty"`
	CalendarFile      map[string]any                       `json:"calendarFile,omitempty"`
	TOCSkips          map[string][]any                     `json:"tocSkips,omitempty"`
	CourseMeta        map[string]map[string]any            `json:"courseMeta,omitempty"`
	LessonSets        map[string]string                    `json:"lessonSets,omitempty"`
	SetItems          map[string]map[string]string         `json:"setItems,omitempty"`
	Evidence          map[string]map[string]any            `json:"evidence,omitempty"`
	SheetLayouts      map[string]map[string]any            `json:"sheetLayouts,omitempty"`
	ExamStructures    map[string]map[string]any            `json:"examStructures,omitempty"`
	ExamProposals     map[string]map[string]any            `json:"examProposals,omitempty"`
	PaperAttempts     map[string]map[string]any            `json:"paperAttempts,omitempty"`
	Pictures          map[string]map[string]any            `json:"pictures,omitempty"`
	PlanChecks        map[string]bool                      `json:"planChecks,omitempty"`
	Assumed           map[string][]map[string]any          `json:"assumed,omitempty"`
	OutlineMeta       map[string]map[string]map[string]any `json:"outlineMeta,omitempty"`
	CardUndo          map[string]map[string]any            `json:"cardUndo,omitempty"`
	ProposalNotes     map[string]string                    `json:"proposalNotes,omitempty"`
	ProposalMeta      map[string]map[string]map[string]any `json:"proposalMeta,omitempty"`
}

func (s *Service) getDSHState(ctx context.Context) (*dshCompatState, error) {
	raw, err := s.store.GetCompatDocument(ctx, dshStateDocument)
	if err != nil {
		return nil, err
	}
	state := &dshCompatState{}
	if len(raw) > 0 && string(raw) != "{}" && string(raw) != "null" {
		if err := json.Unmarshal(raw, state); err != nil {
			return nil, err
		}
	}
	return state, nil
}

func (s *Service) saveDSHState(ctx context.Context, state *dshCompatState) error {
	s.compatMu.Lock()
	defer s.compatMu.Unlock()
	return s.store.SaveCompatDocument(ctx, dshStateDocument, state, s.now())
}

func (s *Service) updateDSHState(ctx context.Context, mutate func(*dshCompatState)) (*dshCompatState, error) {
	s.compatMu.Lock()
	defer s.compatMu.Unlock()
	raw, err := s.store.GetCompatDocument(ctx, dshStateDocument)
	if err != nil {
		return nil, err
	}
	state := &dshCompatState{}
	if len(raw) > 0 && string(raw) != "{}" && string(raw) != "null" {
		if err := json.Unmarshal(raw, state); err != nil {
			return nil, err
		}
	}
	if mutate != nil {
		mutate(state)
	}
	if err := s.store.SaveCompatDocument(ctx, dshStateDocument, state, s.now()); err != nil {
		return nil, err
	}
	return state, nil
}

// handleDSH is the single app.api gateway used by the ported aha-tutor page.
func (s *Service) handleDSH(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Endpoint string          `json:"endpoint"`
		Payload  json.RawMessage `json:"payload"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return dshFailure("invalid", err.Error()), nil
	}
	value, err := s.dispatchDSH(ctx, strings.TrimSpace(request.Endpoint), request.Payload)
	if err != nil {
		var typed *dshError
		if errors.As(err, &typed) {
			return dshFailure(typed.Code, typed.Message), nil
		}
		return dshFailure(dshCodeForError(err), err.Error()), nil
	}
	return map[string]any{"ok": true, "value": value}, nil
}

func dshFailure(code, message string) map[string]any {
	return map[string]any{
		"ok": false,
		"error": map[string]any{
			"code":    "aha-tutor/" + code,
			"message": message,
			"details": map[string]any{},
		},
	}
}

func dshCodeForError(err error) string {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "not-found"
	case errors.Is(err, storage.ErrConflict):
		return "conflict"
	default:
		return "failed"
	}
}

// callTeacher invokes a plugin method and treats {ok:false,error} as failure.
func (s *Service) callTeacher(ctx context.Context, method string, params any) (map[string]any, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	result, err := s.Handle(ctx, method, raw)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		return nil, err
	}
	if object == nil {
		object = map[string]any{}
	}
	if ok, has := object["ok"].(bool); has && !ok {
		message := "生成失败"
		if text, ok := object["error"].(string); ok && strings.TrimSpace(text) != "" {
			message = text
		}
		return object, dshErr("failed", message)
	}
	return object, nil
}

func dshMap(value any) map[string]any {
	if value == nil {
		return nil
	}
	if object, ok := value.(map[string]any); ok {
		return object
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var object map[string]any
	if json.Unmarshal(encoded, &object) != nil {
		return nil
	}
	return object
}

func dshString(object map[string]any, key string) string {
	if object == nil {
		return ""
	}
	value, _ := object[key].(string)
	return value
}

func dshInt(object map[string]any, key string) int {
	if object == nil {
		return 0
	}
	switch value := object[key].(type) {
	case float64:
		return int(value)
	case int:
		return value
	case int64:
		return int(value)
	}
	return 0
}

func dshBool(object map[string]any, key string) bool {
	if object == nil {
		return false
	}
	value, _ := object[key].(bool)
	return value
}

func dshSlice(value any) []any {
	if value == nil {
		return []any{}
	}
	if list, ok := value.([]any); ok {
		return list
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return []any{}
	}
	var list []any
	if json.Unmarshal(encoded, &list) != nil {
		return []any{}
	}
	return list
}

func dshStrings(value any) []string {
	items := dshSlice(value)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, text)
		}
	}
	return out
}

func dshRawJSON(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return value
}

func dshJobStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed":
		return "done"
	case "canceled", "cancelled":
		return "cancelled"
	case "failed", "interrupted", "superseded":
		return "failed"
	case "missing":
		return "missing"
	default:
		return "running"
	}
}

func dshJobFromGo(job storage.CraftJob) map[string]any {
	errorInfo := map[string]any(nil)
	if strings.TrimSpace(job.Error) != "" {
		code := "failed"
		if job.Status == "canceled" {
			code = "cancelled"
		}
		errorInfo = map[string]any{"code": code, "message": job.Error}
	}
	return map[string]any{
		"id": dshID("job", job.ID), "kind": job.Kind, "status": dshJobStatus(job.Status),
		"progress": map[string]any{"done": job.Done, "total": job.Total, "label": job.Label},
		"partial":  []any{}, "partialCount": 0, "preview": dshRawJSON(job.Preview),
		"elapsedMs": job.ElapsedMs, "result": dshRawJSON(job.Result), "error": errorInfo,
	}
}

func dshJobFromGoMap(job map[string]any) map[string]any {
	errorInfo := map[string]any(nil)
	if message := dshString(job, "error"); message != "" {
		code := "failed"
		if status := dshString(job, "status"); status == "canceled" || status == "cancelled" {
			code = "cancelled"
		}
		errorInfo = map[string]any{"code": code, "message": message}
	}
	return map[string]any{
		"id": dshID("job", dshString(job, "id")), "kind": dshString(job, "kind"), "status": dshJobStatus(dshString(job, "status")),
		"progress": map[string]any{"done": dshInt(job, "done"), "total": dshInt(job, "total"), "label": dshString(job, "label")},
		"partial":  []any{}, "partialCount": 0, "preview": job["preview"],
		"elapsedMs": dshInt(job, "elapsedMs"), "result": job["result"], "error": errorInfo,
	}
}

func (s *Service) getJobCache(ctx context.Context) (map[string]any, error) {
	raw, err := s.store.GetCompatDocument(ctx, dshJobDocument)
	if err != nil {
		return nil, err
	}
	cache := map[string]any{}
	if len(raw) > 0 && string(raw) != "{}" && string(raw) != "null" {
		if err := json.Unmarshal(raw, &cache); err != nil {
			return nil, err
		}
	}
	return cache, nil
}

func (s *Service) putJobCache(ctx context.Context, id string, job map[string]any) error {
	s.compatMu.Lock()
	defer s.compatMu.Unlock()
	raw, err := s.store.GetCompatDocument(ctx, dshJobDocument)
	if err != nil {
		return err
	}
	cache := map[string]any{}
	if len(raw) > 0 && string(raw) != "{}" && string(raw) != "null" {
		if err := json.Unmarshal(raw, &cache); err != nil {
			return err
		}
	}
	if len(cache) > 200 {
		cache = map[string]any{}
	}
	cache[id] = job
	return s.store.SaveCompatDocument(ctx, dshJobDocument, cache, s.now())
}

func (s *Service) dshJobGet(ctx context.Context, payload map[string]any) (any, error) {
	id := dshString(payload, "id")
	if id == "" {
		return nil, dshErr("invalid", "缺少任务 id")
	}
	cache, err := s.getJobCache(ctx)
	if err != nil {
		return nil, err
	}
	cached, _ := cache[id].(map[string]any)
	goID, resolveErr := s.resolveJobID(ctx, id)
	if resolveErr == nil {
		if stored, getErr := s.store.GetJob(ctx, goID); getErr == nil {
			// DSH jobs live in memory and vanish with the process, so a stale
			// running row from a previous process is "missing" to the page
			// (the original returns null and the page offers to run again).
			s.reconcileStaleJob(ctx, &stored)
			if stored.Status == "interrupted" {
				return map[string]any{"status": "missing"}, nil
			}
			fresh := dshJobFromGo(stored)
			if cached != nil && dshString(cached, "status") == "done" {
				return cached, nil
			}
			if fresh["status"] == "done" {
				if cached != nil {
					if result, has := cached["result"]; has && result != nil {
						fresh["result"] = result
						_ = s.putJobCache(ctx, id, fresh)
						return fresh, nil
					}
				}
				fresh["result"] = s.dshGenericJobResult(ctx, stored.Kind, dshRawJSON(stored.Result))
			}
			_ = s.putJobCache(ctx, id, fresh)
			return fresh, nil
		}
	}
	if cached != nil && dshString(cached, "status") == "done" {
		return cached, nil
	}
	if cached != nil && dshString(cached, "status") == "running" {
		return map[string]any{"status": "missing"}, nil
	}
	return map[string]any{"status": "missing"}, nil
}
func (s *Service) dshJobCancel(ctx context.Context, payload map[string]any) (any, error) {
	id := dshString(payload, "id")
	if id == "" {
		return map[string]any{"ok": true}, nil
	}
	goID, err := s.resolveJobID(ctx, id)
	if err != nil {
		return nil, err
	}
	result, err := s.callTeacher(ctx, "teacher.job_cancel", map[string]any{"jobId": goID})
	if err != nil {
		return nil, err
	}
	if job := dshMap(result["job"]); job != nil {
		return dshJobFromGoMap(job), nil
	}
	return map[string]any{"ok": true}, nil
}

func (s *Service) dshJobResponse(ctx context.Context, response map[string]any, transform func(any) any) (map[string]any, error) {
	jobObject := dshMap(response["job"])
	if jobObject == nil {
		return nil, dshErr("failed", "后端未返回任务信息")
	}
	job := dshJobFromGoMap(jobObject)
	if status, _ := job["status"].(string); status == "done" {
		rawResult := jobObject["result"]
		if rawResult == nil {
			clone := map[string]any{}
			for key, value := range response {
				if key == "job" || key == "ok" {
					continue
				}
				clone[key] = value
			}
			rawResult = clone
		}
		var mapped any = rawResult
		if transform != nil {
			mapped = transform(rawResult)
		}
		job["result"] = mapped
	}
	if err := s.putJobCache(ctx, job["id"].(string), job); err != nil {
		return nil, err
	}
	return map[string]any{"job": job}, nil
}

func (s *Service) dshCompletedJob(ctx context.Context, kind string, result any) map[string]any {
	id, _ := s.newID("job")
	job := map[string]any{
		"id": dshID("job", id), "kind": kind, "status": "done",
		"progress": map[string]any{"done": 1, "total": 1, "label": ""},
		"partial":  []any{}, "partialCount": 0, "preview": nil, "elapsedMs": 0,
		"result": result, "error": nil,
	}
	_ = s.putJobCache(ctx, job["id"].(string), job)
	return map[string]any{"job": job}
}

var _ = fmt.Sprintf
var _ = time.Time{}
