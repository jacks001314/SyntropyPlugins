package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProjectGetAndSubmit(t *testing.T) {
	service, _ := newTestService(t)
	raw, _ := json.Marshal(map[string]any{
		"idempotencyKey": "proj-course",
		"course": map[string]any{
			"title": "线性代数", "goal": "掌握 SVD", "status": "ready",
			"units": []any{map[string]any{"title": "谱分解", "lectures": []any{map[string]any{"title": "奇异值", "lessons": []any{map[string]any{"title": "SVD 定义", "summary": "分解矩阵"}}}}}},
			"projects": []any{map[string]any{
				"id": "prj-1", "title": "用 SVD 压缩图片", "kind": "code", "brief": "压缩并对比误差",
				"skills":       []any{"SVD"},
				"milestones":   []any{map[string]any{"id": "m1", "title": "构造矩阵"}, map[string]any{"id": "m2", "title": "比较重建"}},
				"rubric":       []any{map[string]any{"id": "r1", "criterion": "分解正确", "points": 60}, map[string]any{"id": "r2", "criterion": "误差分析", "points": 40}},
				"starterFiles": []any{"matrix.py"},
			}},
		},
	})
	result, err := service.Handle(t.Context(), "teacher.course_create", raw)
	if err != nil {
		t.Fatalf("course_create: %v", err)
	}
	encoded, _ := json.Marshal(result)
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(encoded, &created)
	getRaw, _ := json.Marshal(map[string]any{"courseId": created.ID, "projectId": "prj-1"})
	got, err := service.Handle(t.Context(), "teacher.project_get", getRaw)
	if err != nil {
		t.Fatalf("project_get: %v", err)
	}
	gotEncoded, _ := json.Marshal(got)
	if !strings.Contains(string(gotEncoded), `"title":"用 SVD 压缩图片"`) {
		t.Fatalf("unexpected project: %s", gotEncoded)
	}
	submitRaw, _ := json.Marshal(map[string]any{"courseId": created.ID, "projectId": "prj-1", "notes": "完成了分解与误差分析"})
	submitted, err := service.Handle(t.Context(), "teacher.project_submit", submitRaw)
	if err != nil {
		t.Fatalf("project_submit: %v", err)
	}
	subEncoded, _ := json.Marshal(submitted)
	if !strings.Contains(string(subEncoded), `"ok":true`) || !strings.Contains(string(subEncoded), `"needsReview":true`) {
		t.Fatalf("unexpected submit: %s", subEncoded)
	}
	got, err = service.Handle(t.Context(), "teacher.project_get", getRaw)
	if err != nil {
		t.Fatalf("project_get after submit: %v", err)
	}
	gotEncoded, _ = json.Marshal(got)
	if !strings.Contains(string(gotEncoded), `"notes":"完成了分解与误差分析"`) {
		t.Fatalf("submission missing: %s", gotEncoded)
	}
}
