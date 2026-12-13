package service

import (
	"testing"
	"time"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/flashcard"
	"ai_teacher_board/internal/lesson"
	"ai_teacher_board/internal/practice"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func TestCourseLessonPracticeAndPlanFlow(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	createdCourse := callValue[course.Course](t, service, "teacher.course_create", map[string]any{
		"idempotencyKey": "course-flow",
		"course": course.Course{
			Title: "线性代数", Emoji: "📘", Goal: "理解向量空间", Status: "ready",
			Settings: course.Settings{Timeline: "balanced", Size: "short", WeeklyMinutes: 90, StudyDays: []int{1, 2, 3, 4, 5}},
			Units: []course.Unit{{
				ID: "unit-vectors", Title: "向量",
				Lectures: []course.Lecture{{
					ID: "lecture-basics", Title: "基础",
					Lessons: []course.OutlineLesson{{ID: "outline-combination", Title: "线性组合", EstimatedMinutes: 20}},
				}},
			}},
		},
	})
	if createdCourse.ID == "" {
		t.Fatal("course was not created")
	}

	createdLesson := callValue[lesson.Lesson](t, service, "teacher.lesson_create", map[string]any{
		"idempotencyKey": "course-lesson-flow",
		"lesson": lesson.Lesson{
			Title: "线性组合", CourseID: createdCourse.ID, UnitID: "unit-vectors",
			LectureID: "lecture-basics", OutlineLessonID: "outline-combination",
			CourseTitle: "线性代数", UnitTitle: "向量", EstimatedMinutes: 20,
			Concepts: []lesson.Concept{{ID: "concept-span", Label: "张成空间"}},
			Steps: []lesson.Step{{
				ID: "step-1", Title: "定义", Say: "线性组合把缩放和加法放在一起。",
				Ops: []lesson.Op{{Type: "p", Text: "线性组合"}},
			}},
		},
	})
	if createdLesson.ID == "" {
		t.Fatal("lesson was not created")
	}
	unlinked := callError(t, service, "teacher.lesson_create", map[string]any{
		"idempotencyKey": "bad-course-link",
		"lesson": lesson.Lesson{
			Title: "Mislinked lesson", CourseID: createdCourse.ID, OutlineLessonID: "missing-outline",
			Steps: []lesson.Step{{ID: "step-1", Say: "content", Ops: []lesson.Op{{Type: "p", Text: "content"}}}},
		},
	})
	if unlinked == nil {
		t.Fatal("lesson with an unknown outline was accepted")
	}
	lessons := callValue[struct {
		Count int `json:"count"`
	}](t, service, "teacher.lesson_list", map[string]any{})
	if lessons.Count != 1 {
		t.Fatalf("invalid course link persisted a lesson: %#v", lessons)
	}
	view := callValue[courseView](t, service, "teacher.course_get", map[string]any{"courseId": createdCourse.ID})
	if view.TotalLessons != 1 || view.NextLessonID != createdLesson.ID || !view.NextLessonReady {
		t.Fatalf("course progress did not link lesson: %#v", view)
	}

	createdSet := callValue[practice.PublicSet](t, service, "teacher.practice_create", map[string]any{
		"idempotencyKey": "practice-flow",
		"practice": practice.Set{
			CourseID: createdCourse.ID, LessonID: createdLesson.ID, Title: "线性组合练习",
			Items: []practice.Item{{
				ID: "practice-number", Kind: "number", Prompt: "2+3 等于？", Answer: 5,
				ConceptIDs: []string{"concept-span"},
			}},
		},
	})
	if len(createdSet.Items) != 1 || createdSet.Items[0].Prompt == "" {
		t.Fatalf("practice set was not public-normalized: %#v", createdSet)
	}
	answer := callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{
		"setId": createdSet.ID, "itemId": "practice-number", "answer": "5",
		"answerKey": "attempt-1", "confidence": "sure",
	})
	if !answer.Attempt.Correct || answer.Attempt.NeedsReview {
		t.Fatalf("practice answer was not graded: %#v", answer.Attempt)
	}
	if answer.Attempt.LessonID != createdLesson.ID {
		t.Fatalf("practice evidence used the wrong lesson: %#v", answer.Attempt)
	}

	dashboard := callValue[struct {
		Courses []courseView `json:"courses"`
		Agenda  []planDay    `json:"agenda"`
	}](t, service, "teacher.dashboard", map[string]any{})
	if len(dashboard.Courses) != 1 || len(dashboard.Agenda) != 7 {
		t.Fatalf("dashboard did not include course and plan: %#v", dashboard)
	}
	if dashboard.Agenda[0].Date != "2026-12-13" {
		t.Fatalf("unexpected plan start: %#v", dashboard.Agenda)
	}
}

func TestFlashcardsProfileAndTeacherRequests(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	created := callValue[struct {
		Cards []flashcard.Card `json:"cards"`
	}](t, service, "teacher.flashcard_create", map[string]any{
		"idempotencyKey": "cards-flow",
		"cards": []flashcard.Card{{
			ID: "card-vector", CourseID: "course-1", Front: "什么是张成空间？", Back: "所有线性组合组成的集合。",
		}},
	})
	if len(created.Cards) != 1 || created.Cards[0].DueAt.IsZero() {
		t.Fatalf("flashcards were not created: %#v", created)
	}
	reviewed := callValue[flashcard.Card](t, service, "teacher.flashcard_review", map[string]any{
		"cardId": created.Cards[0].ID, "rating": 2,
	})
	if reviewed.Reps != 1 || reviewed.IntervalDays != 1 || !reviewed.DueAt.After(clock) {
		t.Fatalf("flashcard schedule was not advanced: %#v", reviewed)
	}
	listed := callValue[struct {
		Cards []flashcard.Card `json:"cards"`
	}](t, service, "teacher.flashcard_list", map[string]any{"dueOnly": false})
	if len(listed.Cards) != 1 {
		t.Fatalf("flashcard list = %#v", listed)
	}

	profile := callValue[struct {
		DisplayName string   `json:"displayName"`
		Goals       []string `json:"goals"`
	}](t, service, "teacher.profile_update", map[string]any{"profile": map[string]any{
		"displayName": "小林", "goals": []string{"通过线性代数考试"},
	}})
	if profile.DisplayName != "小林" || len(profile.Goals) != 1 {
		t.Fatalf("profile was not saved: %#v", profile)
	}

	request := callValue[struct {
		ID     string `json:"id"`
		Kind   string `json:"kind"`
		Status string `json:"status"`
	}](t, service, "teacher.request_create", map[string]any{
		"kind": "intake", "prompt": "三周内理解特征值",
		"payload": map[string]any{"mode": "course", "goal": "三周内理解特征值"},
	})
	if request.ID == "" || request.Status != "pending" {
		t.Fatalf("request was not queued: %#v", request)
	}
	pending := callValue[struct {
		Requests []map[string]any `json:"requests"`
	}](t, service, "teacher.request_list", map[string]any{"status": "pending"})
	if len(pending.Requests) != 1 {
		t.Fatalf("pending requests = %#v", pending)
	}
}

func TestStandalonePracticeEvidenceAndPendingCounts(t *testing.T) {
	service, _ := newTestService(t)
	clock := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return clock }

	wrongSet := callValue[practice.PublicSet](t, service, "teacher.practice_create", map[string]any{
		"idempotencyKey": "standalone-wrong",
		"practice": practice.Set{
			Title: "Standalone arithmetic",
			Items: []practice.Item{{
				ID: "item-1", Kind: "number", Prompt: "2+2?", Answer: 4,
				ConceptIDs: []string{"standalone-arithmetic"},
			}},
		},
	})
	wrong := callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{
		"setId": wrongSet.ID, "itemId": "item-1", "answer": "5",
		"answerKey": "standalone-wrong-1", "confidence": "unsure",
	})
	if wrong.Attempt.Correct || wrong.Attempt.LessonID != "" {
		t.Fatalf("standalone wrong answer was recorded incorrectly: %#v", wrong.Attempt)
	}
	afterWrong := callValue[struct {
		Stats struct {
			OpenMistakes   int64 `json:"openMistakes"`
			ConceptsTaught int64 `json:"conceptsTaught"`
		} `json:"stats"`
	}](t, service, "teacher.status", map[string]any{})
	if afterWrong.Stats.OpenMistakes != 0 || afterWrong.Stats.ConceptsTaught != 1 {
		t.Fatalf("standalone practice evidence was not isolated: %#v", afterWrong.Stats)
	}

	reviewSet := callValue[practice.PublicSet](t, service, "teacher.practice_create", map[string]any{
		"idempotencyKey": "standalone-work",
		"practice": practice.Set{
			Title: "Standalone derivation",
			Items: []practice.Item{{
				ID: "work-1", Kind: "work", Prompt: "Show your derivation.",
				ConceptIDs: []string{"standalone-derivation"},
			}},
		},
	})
	work := callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_answer", map[string]any{
		"setId": reviewSet.ID, "itemId": "work-1", "answer": "Because the terms cancel.",
		"answerKey": "standalone-work-1", "confidence": "sure",
	})
	if !work.Attempt.NeedsReview {
		t.Fatalf("work answer did not enter review: %#v", work.Attempt)
	}
	reviewQueue := callValue[struct {
		Count int `json:"count"`
	}](t, service, "teacher.practice_attempt_list", map[string]any{"needsReview": true})
	if reviewQueue.Count != 1 {
		t.Fatalf("pending practice attempt was not discoverable: %#v", reviewQueue)
	}
	beforeReview := callValue[struct {
		Stats struct {
			PendingReviews int64 `json:"pendingReviews"`
		} `json:"stats"`
	}](t, service, "teacher.status", map[string]any{})
	if beforeReview.Stats.PendingReviews != 1 {
		t.Fatalf("practice review was omitted from stats: %#v", beforeReview.Stats)
	}
	callValue[struct {
		Attempt practice.Attempt `json:"attempt"`
	}](t, service, "teacher.practice_review", map[string]any{
		"attemptId": work.Attempt.ID, "correct": true, "feedback": "The cancellation is valid.",
	})
	afterReview := callValue[struct {
		Stats struct {
			PendingReviews int64 `json:"pendingReviews"`
		} `json:"stats"`
	}](t, service, "teacher.status", map[string]any{})
	if afterReview.Stats.PendingReviews != 0 {
		t.Fatalf("reviewed practice remained pending: %#v", afterReview.Stats)
	}
}

func TestUnreadyCourseKeepsItsFirstOutlineLesson(t *testing.T) {
	courseValue := course.Course{
		ID: "course-draft", Title: "Draft course", Status: "ready",
		Units: []course.Unit{{
			ID: "unit-one", Title: "Unit one",
			Lectures: []course.Lecture{{
				ID: "lecture-one", Title: "Lecture one",
				Lessons: []course.OutlineLesson{
					{ID: "outline-first", Title: "First lesson"},
					{ID: "outline-second", Title: "Second lesson"},
				},
			}},
		}},
	}
	view := buildStoredCourseView(courseValue, map[string]storage.LessonSummary{}, map[string]storage.LessonSummary{})
	if view.NextLessonTitle != "First lesson" || view.NextLessonID != "" || view.NextLessonReady {
		t.Fatalf("unready course selected the wrong next lesson: %#v", view)
	}
}
