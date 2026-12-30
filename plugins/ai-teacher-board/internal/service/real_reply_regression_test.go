package service

import (
	"os"
	"testing"
)

func TestRealModelReplyDecodesWithCheckOps(t *testing.T) {
	data, err := os.ReadFile("testdata/lesson-reply-check-ops.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	parsed, err := extractJSONObject(string(data))
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	value, err := ValidateModelLesson("线性组合的箭头图与坐标图", parsed)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	checks := 0
	for _, s := range value.Steps {
		if s.Check != nil {
			checks++
		}
	}
	t.Logf("steps=%d checks=%d", len(value.Steps), checks)
	if checks < 3 {
		t.Fatalf("checks=%d", checks)
	}
}
