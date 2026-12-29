package service

import (
	"encoding/json"
	"strings"
	"testing"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/exam"
)

func TestConstructPaperItemsNormalizesMixedShape(t *testing.T) {
	raw := json.RawMessage(`{"items":[
		{"type":"选择","question":"$\\mathbb{R}^2$ 的维数？","options":["1","2","3","4"],"answer":"B","explanation":"二维。","points":20},
		{"type":"number","prompt":"2 的平方是多少","answer":"4","points":30},
		{"kind":"work","prompt":"证明 span 的定义","answer":"示例过程","rubric":["写出定义","验证封闭性"],"points":50}
	]}`)
	items, err := constructPaperItemPart(raw, 10, nil)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("want 3 items, got %d", len(items))
	}
	if items[0].Kind != "choice" || items[0].Points != 20 {
		t.Fatalf("choice item not normalized: %#v", items[0])
	}
	if items[1].Kind != "number" || items[1].Points != 30 {
		t.Fatalf("number item not normalized: %#v", items[1])
	}
	if items[2].Kind != "work" || len(items[2].Rubric) != 2 {
		t.Fatalf("work item not normalized: %#v", items[2])
	}
}

func TestNormalizePaperPointsRebalancesTo100(t *testing.T) {
	items := []exam.Item{{Points: 10}, {Points: 10}, {Points: 10}}
	normalizePaperPoints(items)
	total := 0
	for _, item := range items {
		total += item.Points
	}
	if total != 100 {
		t.Fatalf("points total = %d, want 100", total)
	}
	if items[0].Points != 34 || items[1].Points != 33 || items[2].Points != 33 {
		t.Fatalf("unexpected distribution: %#v", items)
	}
}

func TestPaperServiceGradingAndPersistence(t *testing.T) {
	service, _ := newTestService(t)
	courseRaw, _ := json.Marshal(map[string]any{
		"idempotencyKey": "paper-course",
		"course": map[string]any{
			"title":  "线性代数",
			"goal":   "掌握向量空间",
			"status": "ready",
			"units": []any{map[string]any{
				"title": "向量空间",
				"lectures": []any{map[string]any{
					"title":   "线性组合",
					"lessons": []any{map[string]any{"title": "张成空间", "summary": "理解 span"}},
				}},
			}},
		},
	})
	value, err := service.Handle(t.Context(), "teacher.course_create", courseRaw)
	if err != nil {
		t.Fatalf("course_create: %v", err)
	}
	encoded, _ := json.Marshal(value)
	var created course.Course
	_ = json.Unmarshal(encoded, &created)

	items := []exam.Item{
		{ID: "q-1", Kind: "choice", Prompt: "哪个是二维向量？", Options: []string{"1", "(1,2)", "x", "空集"}, Answer: float64(1), Points: 60, Explanation: "二维有坐标。"},
		{ID: "q-2", Kind: "number", Prompt: "2+2", Answer: float64(4), Points: 20},
		{ID: "q-3", Kind: "work", Prompt: "证明", Answer: "示例", Rubric: []string{"定义", "推导"}, Points: 20},
	}
	paper, err := service.store.CreatePaper(t.Context(), exam.Paper{ExamID: "", CourseID: created.ID, Title: "模拟卷", RequestedMinutes: 30, Items: items}, service.now())
	if err != nil {
		t.Fatalf("create paper: %v", err)
	}
	if _, err := service.Handle(t.Context(), "teacher.paper_start", json.RawMessage(`{"paperId":"`+paper.ID+`"}`)); err != nil {
		t.Fatalf("paper_start: %v", err)
	}
	answerRaw, _ := json.Marshal(map[string]any{"paperId": paper.ID, "itemId": "q-1", "answer": float64(1), "autoGrade": true})
	answerResult, err := service.Handle(t.Context(), "teacher.paper_answer", answerRaw)
	if err != nil {
		t.Fatalf("paper_answer: %v", err)
	}
	if encoded, _ := json.Marshal(answerResult); !strings.Contains(string(encoded), `"correct":true`) {
		t.Fatalf("expected correct auto grade, got %s", encoded)
	}
	finishRaw, _ := json.Marshal(map[string]any{"paperId": paper.ID})
	finishResult, err := service.Handle(t.Context(), "teacher.paper_finish", finishRaw)
	if err != nil {
		t.Fatalf("paper_finish: %v", err)
	}
	encoded, _ = json.Marshal(finishResult)
	var view struct {
		Paper   exam.PublicPaper  `json:"paper"`
		Results []exam.ResultItem `json:"results"`
	}
	if err := json.Unmarshal(encoded, &view); err != nil {
		t.Fatalf("decode finish: %v", err)
	}
	if view.Paper.EarnedPoints != 60 || view.Paper.Answered != 1 || !view.Paper.Finished {
		t.Fatalf("unexpected paper summary: %#v", view.Paper)
	}
	if len(view.Results) != 3 || !view.Results[0].Correct || view.Results[0].Points != 60 {
		t.Fatalf("unexpected per-question results: %#v", view.Results)
	}
	if view.Results[2].CorrectAnswer == nil || view.Results[2].Explanation != "" {
		t.Fatalf("unanswered work item should reveal correct answer: %#v", view.Results[2])
	}
	listRaw, _ := json.Marshal(map[string]any{"courseId": created.ID})
	listResult, err := service.Handle(t.Context(), "teacher.paper_list", listRaw)
	if err != nil {
		t.Fatalf("paper_list: %v", err)
	}
	listEncoded, _ := json.Marshal(listResult)
	if !strings.Contains(string(listEncoded), `"earnedPoints":60`) {
		t.Fatalf("list summary missing earned points: %s", listEncoded)
	}
}
