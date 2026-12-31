package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	storage "ai_teacher_board/internal/storage/sqlite"
)

const testConfirmBlueprintJSON = `{"title":"一元一次方程","subtitle":"从天平到移项","emoji":"⚖️","summary":"用天平直觉理解等式性质，学会解一元一次方程。","level":"beginner","units":[{"title":"等式与方程","summary":"理解等式","objectives":["认识方程"],"lectures":[{"title":"从天平说起","summary":"等式性质","lessons":[{"title":"等式的性质","summary":"两边同加同减","objectives":["说出等式性质"],"concepts":["等式性质","移项"],"estMinutes":15,"depth":"intuition"},{"title":"移项解方程","summary":"移项变号","objectives":["会移项"],"concepts":["移项","系数化为一"],"estMinutes":18,"depth":"definition"}]}]},{"title":"应用题","summary":"用方程解决实际问题","objectives":["列方程"],"lectures":[{"title":"设未知数","summary":"建模","lessons":[{"title":"行程问题","summary":"路程=速度×时间","objectives":["列方程解行程问题"],"concepts":["建模"],"estMinutes":20,"depth":"application"}]}]}],"projects":[{"title":"设计一个天平实验","kind":"practice","brief":"用天平验证等式性质。","skills":["建模"],"unitIndex":0,"milestones":[{"title":"准备材料","detail":"找天平和砝码"}],"rubric":[{"criterion":"过程清楚","points":50,"detail":"有步骤"},{"criterion":"结论正确","points":50,"detail":"有结论"}]}]}`

const testConfirmProjectsJSON = `{"projects":[{"id":"prj-1","title":"设计一个天平实验","kind":"practice","brief":"用两个大小不同的物体在天平两边验证等式性质，并记录每一步。","skills":["建模","验证"],"milestones":[{"title":"提出问题","detail":"写出要验证的等式性质"},{"title":"动手实验","detail":"左右两边同时加减同一个量"},{"title":"总结规律","detail":"用等式性质解释现象"}],"rubric":[{"criterion":"问题清楚","points":30,"detail":"问题可验证"},{"criterion":"记录完整","points":40,"detail":"每步都有记录"},{"criterion":"结论正确","points":30,"detail":"联系等式性质"}]}]}`

func TestDSHConfirmGeneratesPracticeAndProjectBriefs(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	// Seed a blueprint course with two units (second unit must not get practice).
	raw, err := json.Marshal(map[string]any{
		"idempotencyKey": "confirm-course",
		"course": map[string]any{
			"title": "一元一次方程", "goal": "学会解一元一次方程", "status": "blueprint", "language": "zh-CN",
			"units": []any{
				map[string]any{"id": "unt-1", "title": "等式与方程", "lectures": []any{
					map[string]any{"id": "lec-1-1", "title": "从天平说起", "lessons": []any{
						map[string]any{"id": "ol-1-1-1", "title": "等式的性质", "summary": "等式两边同加同减", "concepts": []any{map[string]any{"id": "cpt-001", "label": "等式性质"}, map[string]any{"id": "cpt-002", "label": "移项"}}, "estimatedMinutes": 15},
					}},
				}},
				map[string]any{"id": "unt-2", "title": "应用题", "lectures": []any{
					map[string]any{"id": "lec-2-1", "title": "设未知数", "lessons": []any{
						map[string]any{"id": "ol-2-1-1", "title": "行程问题", "summary": "路程=速度×时间", "concepts": []any{map[string]any{"id": "cpt-001", "label": "建模"}}, "estimatedMinutes": 20},
					}},
				}},
			},
			"projects": []any{map[string]any{"id": "prj-1", "title": "设计一个天平实验", "kind": "practice", "brief": "用天平验证等式性质。", "skills": []any{"建模"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Handle(ctx, "teacher.course_create", raw); err != nil {
		t.Fatalf("course_create: %v", err)
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	courseID := dshString(dshMap(list[0]), "id")

	// Model calls: one for the project briefs, one for the lecture practice.
	replies := []string{testConfirmProjectsJSON, testPracticeJSON}
	calls := installDSHHost(t, service, replies)

	out := dshObject(t, service, "course/confirm", map[string]any{"courseId": courseID})
	job := dshMap(out["job"])
	if dshString(job, "status") != "done" {
		t.Fatalf("confirm job = %#v", out)
	}
	result := dshMap(job["result"])
	if dshString(dshMap(result["course"]), "status") != "ready" {
		t.Fatalf("confirm result course = %#v", result)
	}
	if len(dshSlice(result["warnings"])) != 0 {
		t.Fatalf("confirm warnings = %#v", result["warnings"])
	}
	if len(*calls) != 2 {
		t.Fatalf("confirm made %d model calls, want 2", len(*calls))
	}

	detail := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	ready := dshSlice(dshMap(detail["ready"])["practice"])
	if len(ready) != 1 {
		sets, _ := service.store.ListPracticeSets(ctx)
		goID := serviceCourseID(t, service, courseID)
		rawCourse, _ := service.store.GetCourse(ctx, goID)
		t.Fatalf("ready.practice = %#v sets=%d lessonIDs=%v outlineKey=%v outlineID=%v", ready, len(sets), func() []string {
			out := []string{}
			for _, s := range sets {
				out = append(out, s.ID+":"+s.LessonID+" items="+itoa(len(s.Items)))
			}
			return out
		}(), dshOutlineKey(goID, rawCourse.Units[0].Lectures[0].Lessons[0].ID), dshOutlineID(goID, rawCourse.Units[0].Lectures[0].Lessons[0].ID))
	}
	units := dshSlice(dshMap(detail["course"])["units"])
	firstUnit := dshMap(units[0])
	lessonID := dshString(dshMap(dshSlice(dshMap(dshSlice(firstUnit["lectures"])[0])["lessons"])[0]), "id")
	if got, _ := ready[0].(string); got != lessonID || !strings.HasPrefix(got, "les_") {
		t.Fatalf("ready.practice = %#v, lesson = %s", ready, lessonID)
	}
	// Project burden: one with a fuller brief, milestones and rubric.
	projects := dshSlice(dshMap(detail["course"])["projects"])
	if len(projects) != 1 {
		t.Fatalf("projects = %#v", projects)
	}
	project := dshMap(projects[0])
	if dshString(project, "brief") != "用两个大小不同的物体在天平两边验证等式性质，并记录每一步。" {
		t.Fatalf("project brief = %q", dshString(project, "brief"))
	}
	if len(dshSlice(project["milestones"])) != 3 || len(dshSlice(project["rubric"])) != 3 {
		t.Fatalf("project details = %#v", project)
	}
	// A second course must not see this course's practice as ready.
	secondGoID := newDSHCourse(t, service)
	second := dshObject(t, service, "course/get", map[string]any{"courseId": dshID("course", secondGoID)})
	if got := dshSlice(dshMap(second["ready"])["practice"]); len(got) != 0 {
		t.Fatalf("practice ready leaked across courses: %#v", got)
	}
}

func TestDSHConfirmIsResumableAfterRestart(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	raw, _ := json.Marshal(map[string]any{
		"idempotencyKey": "confirm-resume",
		"course": map[string]any{
			"title": "一元一次方程", "goal": "学会解一元一次方程", "status": "blueprint", "language": "zh-CN",
			"units": []any{map[string]any{"id": "unt-1", "title": "等式与方程", "lectures": []any{
				map[string]any{"id": "lec-1-1", "title": "从天平说起", "lessons": []any{
					map[string]any{"id": "ol-1-1-1", "title": "等式的性质", "summary": "等式两边同加同减", "concepts": []any{map[string]any{"id": "cpt-001", "label": "等式性质"}}, "estimatedMinutes": 15},
				}},
			}}},
			"projects": []any{map[string]any{"id": "prj-1", "title": "设计一个天平实验", "kind": "practice", "brief": "用天平验证等式性质。"}},
		},
	})
	if _, err := service.Handle(ctx, "teacher.course_create", raw); err != nil {
		t.Fatal(err)
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	courseID := dshString(dshMap(list[0]), "id")
	goID := serviceCourseID(t, service, courseID)

	// A confirm job left running by a previous process (page closed / restart).
	request, _ := json.Marshal(map[string]any{"courseId": goID})
	job, err := service.store.CreateJob(ctx, storage.CraftJob{
		CourseID: goID, Kind: "confirm", Status: "running", Phase: "projects", Total: 2, Label: "确认课程", Request: request,
	}, service.now())
	if err != nil {
		t.Fatal(err)
	}
	view := dshObject(t, service, "job/get", map[string]any{"id": dshID("job", job.ID)})
	if dshString(view, "status") != "missing" {
		t.Fatalf("job/get status = %#v", view)
	}
	// Resuming runs the remaining steps: project briefs, then practice.
	installDSHHost(t, service, []string{testConfirmProjectsJSON, testPracticeJSON})
	resumeRaw, _ := json.Marshal(map[string]any{"jobId": job.ID})
	resumed, err := service.Handle(ctx, "teacher.job_resume", resumeRaw)
	if err != nil {
		t.Fatalf("job_resume: %v", err)
	}
	resumedJob := dshMap(dshMap(resumed)["job"])
	if dshString(resumedJob, "status") != "completed" {
		t.Fatalf("resumed job = %#v", resumed)
	}
	after := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	if dshString(dshMap(after["course"]), "status") != "ready" {
		t.Fatalf("resumed confirm did not mark ready: %#v", after["course"])
	}
	if got := dshSlice(dshMap(after["ready"])["practice"]); len(got) != 1 {
		t.Fatalf("resumed confirm practice ready = %#v", got)
	}
}

func TestDSHProgressAndMasteryAreScopedPerCourse(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	// Two courses whose outlines repeat the same positional ids (ol-1-1-1, cpt-001).
	for i, title := range []string{"一元一次方程", "二元一次方程组"} {
		raw, _ := json.Marshal(map[string]any{
			"idempotencyKey": "scope-" + title,
			"course": map[string]any{
				"title": title, "goal": "学会解方程", "status": "ready", "language": "zh-CN",
				"units": []any{map[string]any{"id": "unt-1", "title": "方程", "lectures": []any{
					map[string]any{"id": "lec-1-1", "title": "入门", "lessons": []any{
						map[string]any{"id": "ol-1-1-1", "title": "第一讲", "summary": "a", "concepts": []any{map[string]any{"id": "cpt-001", "label": "方程"}}, "estimatedMinutes": 15},
						map[string]any{"id": "ol-1-1-2", "title": "第二讲", "summary": "b", "concepts": []any{map[string]any{"id": "cpt-002", "label": "求解"}}, "estimatedMinutes": 15},
					}},
				}}},
			},
		})
		if _, err := service.Handle(ctx, "teacher.course_create", raw); err != nil {
			t.Fatalf("course %d create: %v", i, err)
		}
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	if len(list) != 2 {
		t.Fatalf("courses = %d", len(list))
	}
	first := dshString(dshMap(list[0]), "id")
	second := dshString(dshMap(list[1]), "id")
	firstDetail := dshObject(t, service, "course/get", map[string]any{"courseId": first})
	firstUnits := dshSlice(dshMap(firstDetail["course"])["units"])
	firstLesson := dshString(dshMap(dshSlice(dshMap(dshSlice(dshMap(firstUnits[0])["lectures"])[0])["lessons"])[0]), "id")
	// Complete the first lesson of course one only.
	dshObject(t, service, "lesson/complete", map[string]any{"courseId": first, "lessonId": firstLesson})
	afterList := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	doneFirst, doneSecond := -1, -1
	for _, item := range afterList {
		row := dshMap(item)
		done := dshInt(dshMap(row["progress"]), "done")
		if dshString(row, "id") == first {
			doneFirst = done
		} else if dshString(row, "id") == second {
			doneSecond = done
		}
	}
	if doneFirst != 1 || doneSecond != 0 {
		t.Fatalf("progress leaked across courses: first=%d second=%d", doneFirst, doneSecond)
	}
	// Record graded evidence for a concept of course one; the second course
	// must not see it in its own mastery or recommendation.
	rawFirst, _ := service.store.GetCourse(ctx, serviceCourseID(t, service, first))
	conceptKey := dshConceptKey(rawFirst.ID, "cpt-001")
	if err := service.store.RecordLessonCheck(ctx, storage.LessonCheckInput{
		LessonID: "les-standalone", StepID: "s1", CheckID: "chk-1", Prompt: "q", AnswerID: "ans-1",
		Concepts: []storage.ConceptEvidence{{ConceptID: conceptKey, Label: "方程"}},
		Correct:  true, Confidence: "sure", Now: service.now(),
	}); err != nil {
		t.Fatalf("RecordLessonCheck: %v", err)
	}
	statesFirst := service.dshCourseMasteryStates(ctx, rawFirst.ID)
	if len(statesFirst) != 1 || statesFirst[0].ConceptID != conceptKey {
		t.Fatalf("course one mastery = %#v", statesFirst)
	}
	rawSecond, _ := service.store.GetCourse(ctx, serviceCourseID(t, service, second))
	if statesSecond := service.dshCourseMasteryStates(ctx, rawSecond.ID); len(statesSecond) != 0 {
		t.Fatalf("course two saw course one mastery: %#v", statesSecond)
	}
	secondDetail := dshObject(t, service, "course/get", map[string]any{"courseId": second})
	if got := dshMap(dshMap(secondDetail["progress"])["concepts"]); len(got) != 0 {
		t.Fatalf("second course progress.concepts polluted: %#v", got)
	}
	firstDetailAfter := dshObject(t, service, "course/get", map[string]any{"courseId": first})
	if got := dshMap(dshMap(firstDetailAfter["progress"])["concepts"]); len(got) != 1 {
		t.Fatalf("first course progress.concepts = %#v", got)
	}
}

func TestDSHConfirmRejectsCourseWithoutOutline(t *testing.T) {
	service, _ := newTestService(t)
	raw, err := json.Marshal(map[string]any{
		"idempotencyKey": "skeleton-only",
		"course": map[string]any{
			"title": "系统课草稿", "goal": "x", "status": "skeleton", "language": "zh-CN",
			"skeleton": []any{map[string]any{"title": "第一单元", "summary": "s", "lessons": 2}},
			"settings": map[string]any{"size": "system", "weeklyMinutes": 180},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Handle(context.Background(), "teacher.course_create", raw); err != nil {
		t.Fatal(err)
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	courseID := dshString(dshMap(list[0]), "id")
	result := callDSH(t, service, "course/confirm", map[string]any{"courseId": courseID})
	if result["ok"] != false {
		t.Fatalf("confirm without outline should fail: %#v", result)
	}
}

func TestDSHBoardCheckRecordWritesMasteryAndMistakes(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	raw, _ := json.Marshal(map[string]any{
		"idempotencyKey": "board-check-course",
		"course": map[string]any{
			"title": "一元一次方程", "goal": "学会解方程", "status": "ready", "language": "zh-CN",
			"units": []any{map[string]any{"id": "unt-1", "title": "方程", "lectures": []any{
				map[string]any{"id": "lec-1-1", "title": "入门", "lessons": []any{
					map[string]any{"id": "ol-1-1-1", "title": "等式的性质", "summary": "a", "concepts": []any{map[string]any{"id": "cpt-001", "label": "等式性质"}, map[string]any{"id": "cpt-002", "label": "移项"}}, "estimatedMinutes": 15},
				}},
			}}},
		},
	})
	if _, err := service.Handle(ctx, "teacher.course_create", raw); err != nil {
		t.Fatal(err)
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	courseID := dshString(dshMap(list[0]), "id")
	detail := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	units := dshSlice(dshMap(detail["course"])["units"])
	lessonID := dshString(dshMap(dshSlice(dshMap(dshSlice(dshMap(units[0])["lectures"])[0])["lessons"])[0]), "id")

	// Prepare the board via the model (one lesson-generation call).
	installDSHHost(t, service, []string{testLessonJSON})
	prepared := dshObject(t, service, "lesson/prepare", map[string]any{"courseId": courseID, "lessonId": lessonID})
	board := dshMap(prepared["board"])
	if board == nil {
		board = dshMap(dshMap(prepared["job"])["result"])
		if inner := dshMap(board["board"]); inner != nil {
			board = inner
		}
	}
	steps := dshSlice(board["steps"])
	if len(steps) == 0 {
		t.Fatalf("prepare returned no board: %#v", prepared)
	}
	// Find the first step with a check and its DSH concept ids.
	checkStep := dshMap(steps[4]) // testLessonJSON step 5 (s5) has a choice check on cpt-002
	check := dshMap(checkStep["check"])
	if check == nil {
		t.Fatalf("step 5 has no check: %#v", checkStep)
	}
	rec := dshObject(t, service, "lesson/record", map[string]any{
		"courseId": courseID, "lessonId": lessonID,
		"conceptIds": check["conceptIds"],
		"evidence":   map[string]any{"kind": "check", "correct": false, "confidence": "sure", "hintsUsed": 0},
		"source":     map[string]any{"kind": "check", "courseId": courseID, "lessonId": lessonID, "stepId": dshString(checkStep, "id")},
		"sig":        "sig-1",
	})
	if len(dshMap(rec["mastery"])) == 0 {
		t.Fatalf("lesson/record returned no mastery: %#v", rec)
	}
	states, err := service.store.ListMastery(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) == 0 || states[0].Attempts != 1 {
		t.Fatalf("concept_mastery after a wrong board check = %#v", states)
	}
	mistakes, err := service.store.ListMistakes(ctx, true, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(mistakes) != 1 || mistakes[0].WrongCount != 1 {
		t.Fatalf("mistakes after a wrong board check = %#v", mistakes)
	}
	// The same evidence id replayed must not double count.
	dshObject(t, service, "lesson/record", map[string]any{
		"courseId": courseID, "lessonId": lessonID,
		"conceptIds": check["conceptIds"],
		"evidence":   map[string]any{"kind": "check", "correct": false, "confidence": "sure"},
		"source":     map[string]any{"kind": "check", "courseId": courseID, "lessonId": lessonID, "stepId": dshString(checkStep, "id")},
		"sig":        "sig-1",
	})
	statesAfter, _ := service.store.ListMastery(ctx)
	if statesAfter[0].Attempts != 2 {
		t.Fatalf("mastery attempts = %d, want 2", statesAfter[0].Attempts)
	}
}

func TestDSHPracticeAnswerOnOutlineOnlyLessonRecordsMastery(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	// A ready course whose first lesson has never been prepared: no lessons row.
	raw, _ := json.Marshal(map[string]any{
		"idempotencyKey": "practice-outline-only",
		"course": map[string]any{
			"title": "一元一次方程", "goal": "学会解方程", "status": "ready", "language": "zh-CN",
			"units": []any{map[string]any{"id": "unt-1", "title": "方程", "lectures": []any{
				map[string]any{"id": "lec-1-1", "title": "入门", "lessons": []any{
					map[string]any{"id": "ol-1-1-1", "title": "天平与平衡", "summary": "a", "concepts": []any{map[string]any{"id": "cpt-001", "label": "相等关系"}}, "estimatedMinutes": 15},
				}},
			}}},
		},
	})
	if _, err := service.Handle(ctx, "teacher.course_create", raw); err != nil {
		t.Fatal(err)
	}
	list := dshSlice(dshValue(t, service, "course/list", map[string]any{}))
	courseID := dshString(dshMap(list[0]), "id")
	detail := dshObject(t, service, "course/get", map[string]any{"courseId": courseID})
	units := dshSlice(dshMap(detail["course"])["units"])
	lesson := dshMap(dshSlice(dshMap(dshSlice(dshMap(units[0])["lectures"])[0])["lessons"])[0])
	lessonID := dshString(lesson, "id")
	conceptID := dshString(dshMap(dshSlice(lesson["concepts"])[0]), "id")

	// Confirm writes a set for the lesson without any board prepared.
	installDSHHost(t, service, []string{testPracticeJSON})
	out := dshObject(t, service, "course/confirm", map[string]any{"courseId": courseID})
	if dshString(dshMap(out["job"]), "status") != "done" {
		t.Fatalf("confirm job = %#v", out)
	}
	ready := dshSlice(dshMap(dshObject(t, service, "course/get", map[string]any{"courseId": courseID})["ready"])["practice"])
	if len(ready) != 1 {
		t.Fatalf("ready.practice = %#v", ready)
	}
	// Fetch the practice page items and answer one wrong.
	pv := dshObject(t, service, "lesson/practice", map[string]any{"courseId": courseID, "lessonId": lessonID})
	items := dshSlice(dshMap(pv["practice"])["items"])
	if len(items) == 0 {
		t.Fatalf("lesson/practice items = %#v", pv)
	}
	first := dshMap(items[0])
	rec := dshObject(t, service, "lesson/record", map[string]any{
		"courseId": courseID, "lessonId": lessonID, "conceptIds": []any{conceptID},
		"evidence": map[string]any{"kind": "practice", "correct": false, "confidence": "sure", "score": 0},
		"source":   map[string]any{"kind": "practice", "courseId": courseID, "lessonId": lessonID, "itemId": dshString(first, "id")},
		"sig":      "sig-wrong-1", "response": "zzz",
	})
	if len(dshMap(rec["mastery"])) == 0 {
		t.Fatalf("lesson/record mastery = %#v", rec["mastery"])
	}
	states, _ := service.store.ListMastery(ctx)
	if len(states) != 1 || states[0].Attempts != 1 || states[0].Correct != 0 {
		t.Fatalf("mastery after wrong answer on outline-only lesson = %#v", states)
	}
	attempts, _ := service.store.ListPracticeAttempts(ctx, "")
	if len(attempts) != 1 || attempts[0].Correct {
		t.Fatalf("practice attempt was lost: %#v", attempts)
	}
	// A correct answer on the same set also records.
	dshObject(t, service, "lesson/record", map[string]any{
		"courseId": courseID, "lessonId": lessonID, "conceptIds": []any{conceptID},
		"evidence": map[string]any{"kind": "practice", "correct": true, "confidence": "sure", "score": 1},
		"source":   map[string]any{"kind": "practice", "courseId": courseID, "lessonId": lessonID, "itemId": dshString(dshMap(items[1]), "id")},
		"sig":      "sig-right-2", "response": "x",
	})
	states, _ = service.store.ListMastery(ctx)
	if states[0].Attempts != 2 || states[0].Correct != 1 {
		t.Fatalf("mastery after right answer = %#v", states[0])
	}
}
