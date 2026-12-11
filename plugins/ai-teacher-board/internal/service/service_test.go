package service

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "teacher.db")
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return New(store), path
}

func callValue[T any](t *testing.T, service *Service, method string, params any) T {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	value, err := service.Handle(context.Background(), method, raw)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var target T
	if err := json.Unmarshal(encoded, &target); err != nil {
		t.Fatalf("decode %s result: %v", method, err)
	}
	return target
}

func callError(t *testing.T, service *Service, method string, params any) error {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Handle(context.Background(), method, raw)
	return err
}

func TestSampleClassroomEndToEnd(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	first := callValue[lesson.Lesson](t, service, "teacher.sample_create", map[string]any{"idempotencyKey": "sample-test"})
	second := callValue[lesson.Lesson](t, service, "teacher.sample_create", map[string]any{"idempotencyKey": "sample-test"})
	if first.ID == "" || first.ID != second.ID {
		t.Fatalf("sample idempotency failed: first=%q second=%q", first.ID, second.ID)
	}
	list := callValue[struct {
		Lessons []storage.LessonSummary `json:"lessons"`
		Count   int                     `json:"count"`
	}](t, service, "teacher.lesson_list", map[string]any{})
	if list.Count != 1 || list.Lessons[0].TotalSteps != 5 || list.Lessons[0].TotalChecks != 2 {
		t.Fatalf("unexpected lesson list: %#v", list)
	}

	start := callValue[sessionView](t, service, "teacher.session_start", map[string]any{
		"lessonId": first.ID, "idempotencyKey": "session-one",
	})
	if start.Session.ID == "" || start.TotalSteps != 5 || start.CurrentStep == nil || start.CurrentStep.ID != "goal" {
		t.Fatalf("unexpected session start: %#v", start)
	}
	for index := 0; index < 3; index++ {
		start = callValue[sessionView](t, service, "teacher.session_advance", map[string]any{
			"sessionId": start.Session.ID, "expectedIndex": start.Session.CurrentIndex,
		})
	}
	if start.CurrentStep == nil || start.CurrentStep.ID != "worked-example" {
		t.Fatalf("did not reach worked example: %#v", start)
	}
	if start.CurrentStep.Check == nil || start.CurrentStep.Check.Answer != nil || start.CurrentStep.Check.Explanation != "" {
		t.Fatalf("session view leaked private answer material: %#v", start.CurrentStep.Check)
	}
	if err := callError(t, service, "teacher.session_advance", map[string]any{
		"sessionId": start.Session.ID, "expectedIndex": start.Session.CurrentIndex,
	}); err == nil || !strings.Contains(err.Error(), "complete the current check") {
		t.Fatalf("unanswered check did not block advance: %v", err)
	}

	wrong := callValue[answerResult](t, service, "teacher.session_answer", map[string]any{
		"sessionId": start.Session.ID, "checkId": "hypotenuse-6-8", "answer": "5",
		"answerKey": "attempt-wrong", "confidence": "sure", "hintsUsed": 0,
	})
	if wrong.Answer.Correct || wrong.Answer.NeedsReview {
		t.Fatalf("wrong answer was graded incorrectly: %#v", wrong.Answer)
	}
	correct := callValue[answerResult](t, service, "teacher.session_answer", map[string]any{
		"sessionId": start.Session.ID, "checkId": "hypotenuse-6-8", "answer": "10 cm",
		"answerKey": "attempt-correct", "confidence": "sure", "hintsUsed": 0,
	})
	if !correct.Answer.Correct || !correct.Session.CurrentCheckAnswered || !correct.Session.CanAdvance {
		t.Fatalf("correct answer did not unlock advance: %#v", correct)
	}
	replay := callValue[answerResult](t, service, "teacher.session_answer", map[string]any{
		"sessionId": start.Session.ID, "checkId": "hypotenuse-6-8", "answer": "10 cm",
		"answerKey": "attempt-correct", "confidence": "sure", "hintsUsed": 0,
	})
	if replay.Answer.ID != correct.Answer.ID {
		t.Fatal("answer idempotency returned a different record")
	}
	if err := callError(t, service, "teacher.session_answer", map[string]any{
		"sessionId": start.Session.ID, "checkId": "hypotenuse-6-8", "answer": "11 cm",
		"answerKey": "attempt-correct", "confidence": "sure", "hintsUsed": 0,
	}); err != storage.ErrIdempotencyConflict {
		t.Fatalf("changed answer reused key: %v", err)
	}

	start = correct.Session
	start = callValue[sessionView](t, service, "teacher.session_advance", map[string]any{
		"sessionId": start.Session.ID, "expectedIndex": start.Session.CurrentIndex,
	})
	summaryAnswer := callValue[answerResult](t, service, "teacher.session_answer", map[string]any{
		"sessionId": start.Session.ID, "checkId": "summary-choice", "answer": 1,
		"answerKey": "summary-correct", "confidence": "unsure",
	})
	if !summaryAnswer.Answer.Correct {
		t.Fatalf("choice by index failed: %#v", summaryAnswer.Answer)
	}
	completed := callValue[sessionView](t, service, "teacher.session_advance", map[string]any{
		"sessionId": start.Session.ID, "expectedIndex": start.Session.CurrentIndex,
	})
	if completed.Session.State != storage.SessionCompleted || completed.CurrentStep != nil || completed.ProgressPercent != 100 {
		t.Fatalf("session did not complete: %#v", completed)
	}
	current := callValue[struct {
		Session *sessionView `json:"session"`
	}](t, service, "teacher.session_current", map[string]any{})
	if current.Session != nil {
		t.Fatalf("completed session remained active: %#v", current.Session)
	}
	mastery := callValue[struct {
		Concepts []masteryItem `json:"concepts"`
	}](t, service, "teacher.mastery_list", map[string]any{})
	if len(mastery.Concepts) < 2 {
		t.Fatalf("mastery was not recorded: %#v", mastery)
	}
	exported := callValue[struct {
		Content string `json:"content"`
	}](t, service, "teacher.lesson_export", map[string]any{"lessonId": first.ID})
	if !strings.Contains(exported.Content, "答案：10") {
		t.Fatalf("export lacks answer: %s", exported.Content)
	}
}

func TestSessionStartResumesUnlessRestartRequested(t *testing.T) {
	service, _ := newTestService(t)
	created := callValue[lesson.Lesson](t, service, "teacher.sample_create", map[string]any{"idempotencyKey": "resume-sample"})
	first := callValue[sessionView](t, service, "teacher.session_start", map[string]any{"lessonId": created.ID})
	resumed := callValue[sessionView](t, service, "teacher.session_start", map[string]any{"lessonId": created.ID})
	if first.Session.ID != resumed.Session.ID {
		t.Fatalf("session did not resume: %q != %q", first.Session.ID, resumed.Session.ID)
	}
	restarted := callValue[sessionView](t, service, "teacher.session_start", map[string]any{"lessonId": created.ID, "restart": true})
	if restarted.Session.ID == first.Session.ID {
		t.Fatal("explicit restart reused the old session")
	}
	old, err := service.store.GetSession(context.Background(), first.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.State != storage.SessionCompleted {
		t.Fatalf("replaced session was not closed: %#v", old)
	}
}

func TestSessionAppendAndPlaybackOrder(t *testing.T) {
	service, _ := newTestService(t)
	value := callValue[lesson.Lesson](t, service, "teacher.sample_create", map[string]any{"idempotencyKey": "sample"})
	appended := callValue[lesson.Lesson](t, service, "teacher.lesson_append", map[string]any{
		"lessonId": value.ID, "idempotencyKey": "append-aside",
		"steps": []lesson.Step{{
			ID: "more-detail", Say: "再换一个画法看同一条关系。", Goal: 1,
			Ops:   []lesson.Op{{Type: "p", Text: "把 3² 和 4² 看成两个正方形的面积"}},
			Aside: &lesson.Aside{AnchorStepID: "diagram", Kind: "reexplain"},
		}},
	})
	if len(appended.Steps) != 6 {
		t.Fatalf("append did not add one step: %d", len(appended.Steps))
	}
	playback := appended.PlaybackSteps()
	if playback[2].ID != "more-detail" || playback[1].ID != "diagram" {
		t.Fatalf("aside playback position is wrong: %s", playback[2].ID)
	}
	replayed := callValue[lesson.Lesson](t, service, "teacher.lesson_append", map[string]any{
		"lessonId": value.ID, "idempotencyKey": "append-aside",
		"steps": []lesson.Step{{
			ID: "more-detail", Say: "再换一个画法看同一条关系。", Goal: 1,
			Ops:   []lesson.Op{{Type: "p", Text: "把 3² 和 4² 看成两个正方形的面积"}},
			Aside: &lesson.Aside{AnchorStepID: "diagram", Kind: "reexplain"},
		}},
	})
	if len(replayed.Steps) != 6 {
		t.Fatalf("idempotent append duplicated steps: %d", len(replayed.Steps))
	}
	if err := callError(t, service, "teacher.lesson_append", map[string]any{
		"lessonId": value.ID, "idempotencyKey": "append-aside",
		"steps": []lesson.Step{{ID: "different", Say: "different"}},
	}); err != storage.ErrIdempotencyConflict {
		t.Fatalf("changed append reused key: %v", err)
	}
	session := callValue[sessionView](t, service, "teacher.session_start", map[string]any{"lessonId": value.ID, "restart": true})
	for index := 0; index < 2; index++ {
		session = callValue[sessionView](t, service, "teacher.session_advance", map[string]any{
			"sessionId": session.Session.ID, "expectedIndex": session.Session.CurrentIndex,
		})
	}
	if session.CurrentStep == nil || session.CurrentStep.ID != "more-detail" || session.CurrentStep.Aside == nil {
		t.Fatalf("aside did not appear after anchor: %#v", session.CurrentStep)
	}
}

func TestPendingReviewMistakeAndNextDayResolution(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }
	created := callValue[lesson.Lesson](t, service, "teacher.lesson_create", map[string]any{
		"idempotencyKey": "work-lesson",
		"lesson": lesson.Lesson{
			Title: "写出推导", CourseTitle: "复习", Objectives: []string{"说明平方关系"},
			Concepts: []lesson.Concept{{ID: "proof", Label: "推导"}},
			Steps: []lesson.Step{{
				ID: "s1", Say: "请写出完整推导。", ConceptIDs: []string{"proof"},
				Check: &lesson.Check{ID: "proof-check", Kind: "work", Prompt: "为什么 a+b=c 不成立？", ConceptIDs: []string{"proof"}},
			}},
		},
	})
	session := callValue[sessionView](t, service, "teacher.session_start", map[string]any{"lessonId": created.ID, "restart": true})
	pending := callValue[answerResult](t, service, "teacher.session_answer", map[string]any{
		"sessionId": session.Session.ID, "checkId": "proof-check", "answer": "因为勾股定理是平方和，不是边长和。", "answerKey": "work-1", "confidence": "unsure",
	})
	if !pending.Answer.NeedsReview || pending.Session.PendingReviews != 1 {
		t.Fatalf("work answer did not wait for review: %#v", pending)
	}
	completed := callValue[sessionView](t, service, "teacher.session_advance", map[string]any{
		"sessionId": session.Session.ID, "expectedIndex": session.Session.CurrentIndex,
	})
	if completed.Session.State != storage.SessionCompleted {
		t.Fatalf("pending answer was not allowed to finish the lesson: %#v", completed)
	}
	reviewed := callValue[answerResult](t, service, "teacher.answer_review", map[string]any{
		"answerId": pending.Answer.ID, "correct": false, "feedback": "结论对，但推导步骤不完整。",
	})
	if reviewed.Answer.NeedsReview || reviewed.Answer.Correct || reviewed.Session.PendingReviews != 0 {
		t.Fatalf("review did not resolve answer: %#v", reviewed)
	}
	mistakes := callValue[struct {
		Mistakes []mistakeItem `json:"mistakes"`
	}](t, service, "teacher.mistakes_list", map[string]any{"includeResolved": true})
	if len(mistakes.Mistakes) != 1 || mistakes.Mistakes[0].Due || mistakes.Mistakes[0].ResolvedAt != nil {
		t.Fatalf("reviewed wrong answer did not create a not-yet-due mistake: %#v", mistakes)
	}

	clock = clock.Add(24 * time.Hour)
	retry := callValue[sessionView](t, service, "teacher.session_start", map[string]any{
		"lessonId": created.ID, "startCheckId": "proof-check", "restart": true, "mode": "review",
	})
	fixed := callValue[answerResult](t, service, "teacher.session_answer", map[string]any{
		"sessionId": retry.Session.ID, "checkId": "proof-check", "answer": "因为要先平方再相加。", "answerKey": "work-2", "confidence": "sure",
	})
	if !fixed.Answer.NeedsReview {
		t.Fatal("work retry should still go to review")
	}
	callValue[answerResult](t, service, "teacher.answer_review", map[string]any{
		"answerId": fixed.Answer.ID, "correct": true, "feedback": "这次完整了。",
	})
	mistakes = callValue[struct {
		Mistakes []mistakeItem `json:"mistakes"`
	}](t, service, "teacher.mistakes_list", map[string]any{"includeResolved": true})
	if mistakes.Mistakes[0].ResolvedAt == nil {
		t.Fatalf("next-day correct review did not resolve mistake: %#v", mistakes)
	}
}

func TestRestartRestoresSessionAndAnswers(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "teacher.db")
	firstStore, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	firstService := New(firstStore)
	created := callValue[lesson.Lesson](t, firstService, "teacher.sample_create", map[string]any{"idempotencyKey": "persisted-sample"})
	session := callValue[sessionView](t, firstService, "teacher.session_start", map[string]any{"lessonId": created.ID, "restart": true})
	for index := 0; index < 3; index++ {
		session = callValue[sessionView](t, firstService, "teacher.session_advance", map[string]any{
			"sessionId": session.Session.ID, "expectedIndex": session.Session.CurrentIndex,
		})
	}
	answer := callValue[answerResult](t, firstService, "teacher.session_answer", map[string]any{
		"sessionId": session.Session.ID, "checkId": "hypotenuse-6-8", "answer": "10", "answerKey": "persist-answer",
	})
	if !answer.Answer.Correct {
		t.Fatal(answer.Answer.Feedback)
	}
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}
	secondStore, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer secondStore.Close()
	secondService := New(secondStore)
	current := callValue[struct {
		Session *sessionView `json:"session"`
	}](t, secondService, "teacher.session_current", map[string]any{})
	if current.Session == nil || current.Session.Session.ID != session.Session.ID || current.Session.Session.CurrentIndex != 3 {
		t.Fatalf("session did not restore: %#v", current.Session)
	}
	if len(current.Session.Answers) != 1 || current.Session.Answers[0].AnswerKey != "persist-answer" {
		t.Fatalf("answers did not restore: %#v", current.Session.Answers)
	}
	lessons := callValue[struct {
		Lessons []storage.LessonSummary `json:"lessons"`
	}](t, secondService, "teacher.lesson_list", map[string]any{})
	if len(lessons.Lessons) != 1 || lessons.Lessons[0].ID != created.ID {
		t.Fatalf("lesson did not restore: %#v", lessons)
	}
}

func TestConcurrentAdvanceAndSeekRules(t *testing.T) {
	service, _ := newTestService(t)
	created := callValue[lesson.Lesson](t, service, "teacher.sample_create", map[string]any{"idempotencyKey": "concurrent"})
	session := callValue[sessionView](t, service, "teacher.session_start", map[string]any{"lessonId": created.ID, "restart": true})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for index := 0; index < 2; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- callError(t, service, "teacher.session_advance", map[string]any{
				"sessionId": session.Session.ID, "expectedIndex": 0,
			})
		}()
	}
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if err == storage.ErrConflict {
			conflict++
		} else {
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("concurrent advance success=%d conflict=%d", success, conflict)
	}
	current := callValue[sessionView](t, service, "teacher.session_get", map[string]any{"sessionId": session.Session.ID})
	if err := callError(t, service, "teacher.session_seek", map[string]any{
		"sessionId": current.Session.ID, "targetIndex": 3, "expectedIndex": current.Session.CurrentIndex,
	}); err == nil || !strings.Contains(err.Error(), "backward") {
		t.Fatalf("forward seek was accepted: %v", err)
	}
	rewound := callValue[sessionView](t, service, "teacher.session_seek", map[string]any{
		"sessionId": current.Session.ID, "targetIndex": 0, "expectedIndex": current.Session.CurrentIndex,
	})
	if rewound.Session.CurrentIndex != 0 || rewound.CurrentStep == nil || rewound.CurrentStep.ID != "goal" {
		t.Fatalf("rewind failed: %#v", rewound)
	}
}

func TestStrictRequests(t *testing.T) {
	service, _ := newTestService(t)
	raw := json.RawMessage(`{"lessonId":"x","typo":true}`)
	if _, err := service.Handle(context.Background(), "teacher.lesson_get", raw); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown request field accepted: %v", err)
	}
	raw = json.RawMessage(`{"lessonId":"x"} trailing`)
	if _, err := service.Handle(context.Background(), "teacher.lesson_get", raw); err == nil {
		t.Fatal("trailing JSON accepted")
	}
}
