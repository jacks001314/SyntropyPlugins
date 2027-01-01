package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// dispatchDSH is the compatibility router for the aha-tutor frontend. Every
// endpoint called by the ported page returns either a DSH-shaped value or a
// typed aha-tutor error; it never leaks host-only URLs, credentials or files.
func (s *Service) dispatchDSH(ctx context.Context, endpoint string, raw json.RawMessage) (any, error) {
	payload := map[string]any{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, dshErr("invalid", "invalid payload: "+err.Error())
		}
	}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil, dshErr("invalid", "缺少 endpoint")
	}
	switch endpoint {
	case "app/info":
		return map[string]any{"version": Version, "name": "AI 教师黑板", "updatedTo": nil}, nil
	case "job/get":
		return s.dshJobGet(ctx, payload)
	case "job/cancel":
		return s.dshJobCancel(ctx, payload)
	case "course/list", "course/get", "course/start", "course/intake", "course/save-blueprint",
		"course/confirm", "course/revise", "course/proposal-apply", "course/proposal-discard",
		"course/skeleton-save", "course/skeleton-revise", "course/expand", "course/rework-lesson",
		"course/bridge-lesson", "course/add-materials", "course/toc", "course/toc-skip",
		"course/toc-lesson", "course/toc-fill", "course/update", "course/remove", "course/export",
		"course/import", "course/card-session", "course/card-review", "course/card-take-back":
		return s.dshCourseEndpoint(ctx, endpoint, payload)
	case "lesson/get", "lesson/prepare", "lesson/ask", "lesson/reexplain", "lesson/challenge",
		"lesson/correct", "lesson/grade", "lesson/record", "lesson/complete", "lesson/position",
		"lesson/start-anyway", "lesson/handout", "lesson/practice",
		"unit/sheet", "unit/sheet-layout", "unit/quiz", "unit/cards", "concept/drill":
		return s.dshLessonEndpoint(ctx, endpoint, payload)
	case "assessment/list", "assessment/get", "assessment/create", "assessment/update", "assessment/delete",
		"assessment/generate", "assessment/start", "assessment/answer", "assessment/submit",
		"assessment/regrade", "assessment/reset", "assessment/remove",
		"assessment/file-part", "assessment/save-layout", "assessment/save-asset", "assessment/asset":
		return s.dshAssessmentEndpoint(ctx, endpoint, payload)
	case "upload/begin", "upload/chunk", "upload/commit", "upload/abort":
		return s.dshLibraryEndpoint(ctx, endpoint, payload)
	case "material/original-part":
		return s.dshOriginalPart(ctx, payload)
	case "material/original-status":
		return s.dshMaterialOriginalStatus(ctx, payload)
	case "material/upload", "material/url", "material/list", "material/search", "material/get",
		"material/rename", "material/remove", "material/remove-many", "material/usage",
		"material/move", "material/digest", "material/books", "material/locate", "material/places",
		"material/place-text", "material/attach-original", "material/drop-original",
		"folder/list", "folder/create", "folder/rename", "folder/remove",
		"studio/sheet", "studio/notes", "studio/cards", "studio/quiz",
		"items/list", "items/get", "items/remove", "items/sheet-layout", "items/card-review",
		"items/card-take-back", "assist/ask", "short/make",
		"picture/upload", "picture/discard", "picture/get", "picture/keep":
		return s.dshLibraryEndpoint(ctx, endpoint, payload)
	case "profile/get", "profile/save", "profile/clear", "profile/forget", "profile/keep",
		"plan/get", "plan/check", "plan/uncheck", "plan/settings", "plan/add-exam",
		"plan/remove-exam", "plan/calendar-export", "review/session",
		"settings/get", "settings/save", "settings/set-key", "settings/clear-key",
		"models/list", "plugin/version", "plugin/update",
		"tts/speak", "speech/status", "speech/transcribe",
		"export/anki", "samples/list", "samples/import":
		return s.dshSettingsPlanEndpoint(ctx, endpoint, payload)
	case "exam/get", "exam/requirements", "exam/structure", "exam/save-structure", "exam/revise",
		"exam/proposal-apply", "exam/proposal-discard", "exam/paper", "exam/mistake-round",
		"exam/mistake-answer", "exam/for-course",
		"paper/get", "paper/save", "paper/hand-in", "paper/regrade", "paper/delete",
		"project/get", "project/open", "project/submit",
		"item/take-back", "item/challenge", "item/explain", "quote/explain":
		return s.dshProjectExamEndpoint(ctx, endpoint, payload)
	default:
		return nil, dshUnsupported("接口 " + endpoint)
	}
}

func dshPayloadID(payload map[string]any, key string) string {
	return strings.TrimSpace(dshString(payload, key))
}

func dshRequireID(payload map[string]any, key, label string) (string, error) {
	value := dshPayloadID(payload, key)
	if value == "" {
		return "", dshErr("invalid", "缺少 "+label+" "+key)
	}
	return value, nil
}

func dshAsMap(value any) map[string]any {
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return nil
}

func dshDecodeResponse(value any) map[string]any {
	encoded, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(encoded, &out) != nil {
		return map[string]any{}
	}
	return out
}

func dshNotSupported(endpoint string) error {
	return dshUnsupported(endpoint)
}

var _ = errors.Is
var _ = fmt.Sprintf
