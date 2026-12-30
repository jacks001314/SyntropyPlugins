package service

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"ai_teacher_board/internal/lesson"
)

func TestCourseImportHarmonicMotionSample(t *testing.T) {
	service, _ := newTestService(t)
	raw, err := os.ReadFile("testdata/harmonic-motion.aha-course.json")
	if err != nil {
		t.Fatal(err)
	}
	result, err := service.Handle(context.Background(), "teacher.course_import", mustRaw(map[string]any{"json": string(raw)}))
	if err != nil {
		t.Fatalf("course_import: %v", err)
	}
	encoded := mustJSON(t, result)
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatal(err)
	}
	courseID := out["course"].(map[string]any)["id"].(string)
	view := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": courseID})
	if view.Title == "" || len(view.Units) != 2 || view.TotalLessons != 7 {
		t.Fatalf("imported course = title %q units %d lessons %d", view.Title, len(view.Units), view.TotalLessons)
	}
	boardCount := 0
	for _, unit := range view.Units {
		for _, lecture := range unit.Lectures {
			for _, item := range lecture.Lessons {
				for _, concept := range item.Concepts {
					if strings.TrimSpace(concept.Label) == "" {
						t.Fatalf("empty concept label: %#v", item.Concepts)
					}
				}
				if item.LessonID != "" {
					boardCount++
					got := callValue[lesson.Lesson](t, service, "teacher.lesson_get", map[string]any{"lessonId": item.LessonID})
					if len(got.Steps) == 0 {
						t.Fatalf("imported board has no steps")
					}
					hasFigure := false
					for _, step := range got.Steps {
						for _, op := range step.Ops {
							switch op.Type {
							case "svg", "plot", "chart", "anim", "missing":
								hasFigure = true
							}
						}
					}
					if !hasFigure {
						t.Fatalf("board %s lost every figure", got.Title)
					}
				}
			}
		}
	}
	if boardCount != 2 {
		t.Fatalf("imported boards = %d, want 2", boardCount)
	}
	if len(view.Projects) == 0 || len(view.Projects[0].StarterFiles) == 0 || len(view.Projects[0].StarterFileContents) == 0 {
		t.Fatalf("starter files not preserved: %#v", view.Projects)
	}
	listedRaw := callRawJSON(t, service, "teacher.practice_list", map[string]any{})
	var listed struct {
		Sets []struct {
			Set struct {
				Items []struct {
					Kind string `json:"kind"`
				} `json:"items"`
			} `json:"set"`
		} `json:"sets"`
	}
	if err := json.Unmarshal(listedRaw, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Sets) < 2 {
		t.Fatalf("imported practice sets = %d: %s", len(listed.Sets), listedRaw)
	}
	multiFound := false
	for _, wrapper := range listed.Sets {
		for _, item := range wrapper.Set.Items {
			if item.Kind == "multi" {
				multiFound = true
			}
		}
	}
	if !multiFound {
		t.Fatalf("multi choice was not imported: %s", listedRaw)
	}
	second, err := service.Handle(context.Background(), "teacher.course_import", mustRaw(map[string]any{"json": string(raw)}))
	if err != nil {
		t.Fatalf("second import: %v", err)
	}
	secondEncoded := mustJSON(t, second)
	var secondOut map[string]any
	if err := json.Unmarshal(secondEncoded, &secondOut); err != nil {
		t.Fatal(err)
	}
	secondID := secondOut["course"].(map[string]any)["id"].(string)
	if secondID == courseID {
		t.Fatalf("duplicate import reused course id")
	}
}

func TestLessonNormalizeSupportsDSHOptionsAndMulti(t *testing.T) {
	raw := `{"steps":[{"id":"s1","say":"选择正确的说法。","ops":[{"t":"p","text":"看题"}],"check":{"kind":"multi","prompt":"下列哪些正确？","options":[{"id":"a","text":"甲"},{"id":"b","text":"乙"},{"id":"c","text":"丙"}],"answer":["a","c"]}}]}`
	var value lesson.Lesson
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatal(err)
	}
	value.Title = "多选题测试"
	if err := value.Normalize(); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	check := value.Steps[0].Check
	if check == nil || check.Kind != "multi" || len(check.Options) != 3 || check.Options[1] != "乙" {
		t.Fatalf("multi check = %#v", check)
	}
	if !lesson.Grade(*check, []any{0.0, 2.0}).Correct {
		t.Fatalf("multi correct answer rejected: %#v", check.Answer)
	}
	if lesson.Grade(*check, []any{0.0}).Correct || lesson.Grade(*check, []any{0.0, 1.0}).Correct {
		t.Fatalf("multi grading accepted wrong subset")
	}
}
