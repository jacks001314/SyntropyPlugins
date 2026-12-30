package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestSearchMaterialsReturnsCorrectChineseSnippet(t *testing.T) {
	service, _ := newTestService(t)
	const content = "第一段介绍向量空间。这里重点讨论正交投影的几何意义：把向量投影到直线上，垂足就是最佳近似。后面继续介绍特征值与奇异值分解。"
	uploaded, err := service.Handle(context.Background(), "teacher.material_upload", mustRaw(map[string]any{
		"title": "线性代数讲义", "content": content, "kind": "note",
	}))
	if err != nil {
		t.Fatal(err)
	}
	_ = uploaded
	raw, err := service.Handle(context.Background(), "teacher.material_search", mustRaw(map[string]any{"query": "正交投影"}))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Results []struct {
			Snippet string `json:"snippet"`
		} `json:"results"`
	}
	encoded, _ := json.Marshal(raw)
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("search results = %s", encoded)
	}
	if !strings.Contains(out.Results[0].Snippet, "正交投影的几何意义") || strings.Contains(out.Results[0].Snippet, "�") {
		t.Fatalf("Chinese snippet corrupted: %q", out.Results[0].Snippet)
	}
}
