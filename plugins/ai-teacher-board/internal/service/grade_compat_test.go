package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"ai_teacher_board/internal/exam"
)

// Real grading reply captured from the live run on the 29-page paper
// (testdata/real_grade_score_comment.json): the model wrote
// {"itemId":"q-1","score":3,"comment":"选C，正确。"} instead of points/feedback.
// Strict struct decoding silently zeroed every score and dropped every comment
// while the overall feedback still said 106/120. Every score and comment must
// survive, and the total must equal the sum of item scores.
func TestRealModelScoreCommentGradesAreHonoured(t *testing.T) {
	data, err := os.ReadFile("testdata/real_grade_score_comment.json")
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	// Build the matching exam (points per question as on the original paper).
	points := []float64{3, 3, 3, 3, 3, 3, 3, 3, 3, 3, 2, 2, 2, 2, 2, 2, 2, 2, 4, 4, 8, 7, 8, 8, 6, 9, 4, 8, 8}
	value := examAssessmentForGradingTest(points)
	grades, feedback, err := parseGradesFromAgentText(raw, value)
	if err != nil {
		t.Fatalf("real score/comment reply rejected: %v", err)
	}
	if len(grades) != 29 {
		t.Fatalf("parsed %d grades, want 29", len(grades))
	}
	if !strings.Contains(feedback, "106/120") {
		t.Fatalf("overall feedback lost: %q", feedback)
	}
	total := 0.0
	for _, g := range grades {
		if g.Feedback == "" {
			t.Fatalf("%s lost its comment", g.ItemID)
		}
		if g.Points <= 0 {
			t.Fatalf("%s scored %.2f despite model award", g.ItemID, g.Points)
		}
		total += g.Points
	}
	if total != 106 {
		t.Fatalf("sum of item scores = %.2f, want 106 (feedback says 106/120)", total)
	}
	byID := map[string]float64{}
	for _, g := range grades {
		byID[g.ItemID] = g.Points
	}
	for id, want := range map[string]float64{"q-1": 3, "q-15": 2, "q-19": 4, "q-22": 3, "q-23": 4, "q-26": 5, "q-28": 6, "q-29": 8} {
		if byID[id] != want {
			t.Fatalf("%s = %.2f, want %.2f", id, byID[id], want)
		}
	}
}

func TestGradeFieldAliasesAndShapes(t *testing.T) {
	points := []float64{3, 3, 2, 8}
	value := examAssessmentForGradingTest(points)
	payload := `{"grades":[
		{"id":"q-1","points":"3分","feedback":"正确"},
		{"item_id":"q-2","score":"2/3","comment":"部分分"},
		{"questionId":3,"correct":true},
		{"itemId":"q-4","Score":6,"Comment":"步骤不完整","keyPoints":["辅助线","全等"],"needsReview":true}
	],"summary":"总评：得分"}`
	grades, feedback, err := parseGradesFromAgentText(payload, value)
	if err != nil || len(grades) != 4 {
		t.Fatalf("grades=%#v feedback=%q err=%v", grades, feedback, err)
	}
	if feedback != "总评：得分" {
		t.Fatalf("summary alias not used: %q", feedback)
	}
	want := map[string]struct {
		pts  float64
		fb   string
		rev  bool
		keys int
	}{
		"q-1": {3, "正确", false, 0}, "q-2": {2, "部分分", false, 0}, "q-3": {2, "", false, 0}, "q-4": {6, "步骤不完整", true, 2},
	}
	for _, g := range grades {
		w := want[g.ItemID]
		if g.Points != w.pts || (w.fb != "" && g.Feedback != w.fb) || g.NeedsReview != w.rev || len(g.KeyPoints) != w.keys {
			t.Fatalf("%s => %+v, want %+v", g.ItemID, g, w)
		}
		if g.Feedback == "" {
			t.Fatalf("%s has no fallback feedback", g.ItemID)
		}
	}
}

func TestGradeCallbackToolAcceptsScoreComment(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	created := createTestAssessment(t, service, map[string]any{"title": "判卷字段兼容"})
	id := dshString(created, "id")
	_, err := service.Handle(ctx, "teacher.assessment_update", mustRaw(map[string]any{"examId": id, "items": []map[string]any{
		{"id": "q-1", "kind": "choice", "prompt": "1+1=?", "options": []string{"1", "2"}, "answer": "B", "points": 3},
		{"id": "q-2", "kind": "work", "prompt": "证明", "answer": "略", "points": 7},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Handle(ctx, "teacher.assessment_start", mustRaw(map[string]any{"examId": id})); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Handle(ctx, "teacher.assessment_answer", mustRaw(map[string]any{"examId": id, "itemId": "q-1", "answer": "B"})); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Handle(ctx, "teacher.assessment_answer", mustRaw(map[string]any{"examId": id, "itemId": "q-2", "answer": "证明过程"})); err != nil {
		t.Fatal(err)
	}
	// Submit starts a grading job; the agent callback should persist score/comment.
	_, err = service.Handle(ctx, "teacher.assessment_submit", mustRaw(map[string]any{"examId": id}))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	attempt, _ := service.store.GetAssessmentAttempt(ctx, id)
	args := map[string]any{"examId": id, "attemptId": attempt.ID, "grades": []map[string]any{{"itemId": "q-1", "score": 3, "comment": "选B正确"}, {"itemId": "q-2", "score": "5分", "comment": "思路基本完整"}}, "feedback": "总评"}
	if _, err := service.Handle(ctx, "teacher.exam_submit_grades", mustRaw(args)); err != nil {
		t.Fatalf("callback: %v", err)
	}
	saved, _ := service.store.GetAssessmentAttempt(ctx, id)
	if saved.Status != "graded" || saved.Score != 8 || saved.Grades["q-1"].Feedback != "选B正确" || saved.Grades["q-2"].Points != 5 {
		t.Fatalf("saved = %+v", saved)
	}
}

func examAssessmentForGradingTest(points []float64) exam.Assessment {
	value := exam.Assessment{}
	for i, p := range points {
		value.Items = append(value.Items, exam.AssessmentItem{ID: fmt.Sprintf("q-%d", i+1), Number: i + 1, Points: p})
	}
	return value
}
