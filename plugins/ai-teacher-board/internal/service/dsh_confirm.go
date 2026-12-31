package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/practice"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

// course/confirm in the original aha-tutor is a background job with streaming
// progress. It writes fuller project briefs and the first unit's practice
// sets, then marks the course ready. The port keeps that contract so the Craft
// screen shows "confirming (done/total)" and the work can be cancelled or
// resumed. Later lectures get their practice when first opened (lesson/practice).
//
// Progress phases mirror the original: "projects" while project briefs are
// written, then "practice" for every lecture of the first unit.

type confirmLecture struct {
	UnitIndex    int
	LectureIndex int
}

// confirmReport is the persisted job result. JSON tags match what the
// confirm job returns and what dshGenericJobResult maps.
type confirmReport struct {
	CourseID      string   `json:"courseId"`
	Warnings      []string `json:"warnings"`
	PracticeReady []string `json:"practiceReady"`
	ProjectsReady int      `json:"projectsReady"`
}

func (s *Service) dshCourseConfirm(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	existing, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return nil, err
	}
	// A course without an expanded outline cannot be confirmed: the original
	// raises no-blueprint rather than pretending a draft is ready.
	if len(existing.Units) == 0 {
		return nil, dshErr("no-blueprint", "课程还没有大纲，请先生成蓝图再确认")
	}
	out, runErr := s.withGenericJob(ctx, "confirm", goID, map[string]any{"courseId": goID}, confirmTotal(existing), "确认课程", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		report, err := s.runConfirmJob(jobCtx, tracker, goID)
		if err != nil {
			return nil, err
		}
		return confirmResult(report), nil
	})
	if runErr != nil {
		return nil, runErr
	}
	// withGenericJob returns Go-shaped maps; round-trip through JSON so the
	// job object has the field names the DSH job mapper expects (status
	// "completed" -> "done", result as a plain object).
	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	var response map[string]any
	if err := json.Unmarshal(encoded, &response); err != nil {
		return nil, err
	}
	if dshMap(response["job"]) == nil {
		return response, nil
	}
	return s.dshJobResponse(ctx, response, s.dshConfirmResultView)
}

// dshConfirmResultView turns a persisted confirm report into the DSH result
// shape the Craft screen reads after the job finishes: {course, warnings}.
func (s *Service) dshConfirmResultView(raw any) any {
	object := dshMap(raw)
	if object == nil {
		return raw
	}
	if dshMap(object["course"]) != nil {
		return object
	}
	courseID := dshString(object, "courseId")
	warnings := dshStrings(object["warnings"])
	if warnings == nil {
		warnings = []string{}
	}
	return map[string]any{
		"course":        map[string]any{"id": courseID, "courseId": courseID, "status": "ready"},
		"warnings":      warnings,
		"practiceReady": dshSlice(object["practiceReady"]),
		"projectsReady": dshInt(object, "projectsReady"),
	}
}

// confirmWireProject is the project shape the confirm prompt asks for.
type confirmWireProject struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Kind       string   `json:"kind"`
	Brief      string   `json:"brief"`
	Skills     []string `json:"skills"`
	Milestones []struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
	} `json:"milestones"`
	Rubric []struct {
		Criterion string `json:"criterion"`
		Points    int    `json:"points"`
		Weight    int    `json:"weight"`
		Detail    string `json:"detail"`
	} `json:"rubric"`
}

// confirmTotal is the number of confirm steps: project briefs (one call for
// all projects) plus one step per lecture of the first unit.
func confirmTotal(raw course.Course) int {
	total := 0
	if len(raw.Projects) > 0 {
		total++
	}
	if len(raw.Units) > 0 {
		total += len(raw.Units[0].Lectures)
	}
	if total <= 0 {
		total = 1
	}
	return total
}

func firstUnitLectures(raw course.Course) []confirmLecture {
	if len(raw.Units) == 0 {
		return nil
	}
	out := make([]confirmLecture, 0, len(raw.Units[0].Lectures))
	for li := range raw.Units[0].Lectures {
		out = append(out, confirmLecture{UnitIndex: 0, LectureIndex: li})
	}
	return out
}

// runConfirmJob does the actual work, reporting progress on the tracker:
//  1. project briefs (a single model call for all projects);
//  2. one practice set per lesson in each lecture of the first unit, two
//     lectures at a time like the original;
//  3. mark the course ready last so a cancelled confirm can be retried.
//
// A failed step becomes a warning (the lecture's Go id or "projects"), as in
// the original: the course still opens and the missing piece is generated on
// demand when the learner gets to it.
func (s *Service) runConfirmJob(ctx context.Context, tracker *jobTracker, goID string) (confirmReport, error) {
	report := confirmReport{CourseID: dshID("course", goID), Warnings: []string{}, PracticeReady: []string{}}
	raw, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return report, err
	}
	total := confirmTotal(raw)
	done := 0
	if tracker != nil {
		tracker.setPhase("projects", done, total, "projects")
	}

	if len(raw.Projects) > 0 {
		updated, ok := s.confirmProjects(ctx, raw)
		if !ok {
			report.Warnings = append(report.Warnings, "projects")
		} else {
			raw = updated
		}
		done++
		if tracker != nil {
			tracker.setPhase("practice", done, total, "practice")
		}
	}

	lectures := firstUnitLectures(raw)
	type lectureOutcome struct {
		ids      []string
		failed   bool
		lecture  string
		position int
	}
	outcomes := make([]lectureOutcome, len(lectures))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2)
	for index := range lectures {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			plan := lectures[index]
			lecture := raw.Units[plan.UnitIndex].Lectures[plan.LectureIndex]
			ids, genErr := s.confirmLecturePractice(ctx, raw, plan.UnitIndex, plan.LectureIndex)
			outcomes[index] = lectureOutcome{ids: ids, failed: genErr != nil, lecture: lecture.ID, position: index}
		}(index)
	}
	wg.Wait()
	// Apply the outcomes in lecture order so progress, warnings and the ready
	// list are deterministic regardless of which worker finished first.
	for _, outcome := range outcomes {
		if outcome.failed {
			warning := outcome.lecture
			if strings.TrimSpace(warning) == "" {
				warning = fmt.Sprintf("lecture-%d", outcome.position+1)
			}
			report.Warnings = append(report.Warnings, warning)
		}
		report.PracticeReady = append(report.PracticeReady, outcome.ids...)
		done++
		if tracker != nil {
			tracker.setPhase("practice", done, total, "practice")
		}
	}
	// Mark ready only after the work is done.
	final, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return report, err
	}
	if final.Status != "ready" {
		final.Status = "ready"
		final.ConfirmedAt = s.now()
		if _, err := s.store.UpdateCourse(ctx, final, s.now()); err != nil {
			return report, err
		}
	}
	report.ProjectsReady = len(final.Projects)
	s.rememberConfirmSets(ctx, final, report.PracticeReady)
	return report, nil
}

// confirmProjects expands every project with a fuller brief, milestones and
// rubric in one model call. On any model failure the existing projects stay
// untouched and the step becomes a warning.
func (s *Service) confirmProjects(ctx context.Context, raw course.Course) (course.Course, bool) {
	if len(raw.Projects) == 0 {
		return raw, true
	}
	var out strings.Builder
	out.WriteString("请把下面课程的项目想法扩展成可执行的项目说明（中文）。\n")
	out.WriteString("课程《" + raw.Title + "》：目标 " + bounded(raw.Goal, 300) + "\n")
	out.WriteString("项目列表：\n")
	for _, p := range raw.Projects {
		out.WriteString("- id=" + p.ID + " 标题=" + p.Title + " 类型=" + p.Kind + " 概要=" + bounded(p.Brief, 200) + "\n")
	}
	out.WriteString(`返回结构：{"projects":[{"id":"prj-1","title":"…","kind":"code|writing|analysis|design|practice|other","brief":"…","skills":["…"],"milestones":[{"title":"…","detail":"…"}],"rubric":[{"criterion":"…","points":40,"detail":"…"}]}]}
每个项目 3 条里程碑、3 条 rubric（合计 100 分）；brief 120 字以内。只返回 JSON。`)
	result, err := s.generateJSON(ctx, "practice", raw, out.String(), 4000, func(parsed json.RawMessage) error {
		var wire struct {
			Projects []confirmWireProject `json:"projects"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		if len(wire.Projects) == 0 {
			return errors.New("项目说明为空")
		}
		return nil
	})
	if err != nil {
		return raw, false
	}
	var wire struct {
		Projects []confirmWireProject `json:"projects"`
	}
	if err := json.Unmarshal(result, &wire); err != nil || len(wire.Projects) == 0 {
		return raw, false
	}
	byID := map[string]confirmWireProject{}
	byTitle := map[string]confirmWireProject{}
	for _, item := range wire.Projects {
		if item.ID != "" {
			byID[item.ID] = item
		}
		if item.Title != "" {
			byTitle[strings.ToLower(strings.TrimSpace(item.Title))] = item
		}
	}
	updated := raw
	updated.Projects = append([]course.Project(nil), raw.Projects...)
	changed := false
	for i := range updated.Projects {
		project := &updated.Projects[i]
		detail, ok := byID[project.ID]
		if !ok {
			detail, ok = byTitle[strings.ToLower(strings.TrimSpace(project.Title))]
		}
		if !ok {
			continue
		}
		if strings.TrimSpace(detail.Brief) != "" {
			project.Brief = bounded(strings.TrimSpace(detail.Brief), 600)
			changed = true
		}
		if strings.TrimSpace(detail.Kind) != "" {
			project.Kind = normalizeBlueprintProjectKind(detail.Kind)
		}
		if len(detail.Skills) > 0 {
			project.Skills = detail.Skills
		}
		if len(detail.Milestones) > 0 {
			milestones := make([]course.Milestone, 0, len(detail.Milestones))
			for mi, item := range detail.Milestones {
				title := strings.TrimSpace(item.Title)
				if title == "" {
					continue
				}
				milestones = append(milestones, course.Milestone{ID: fmt.Sprintf("m%d", mi+1), Title: title, Detail: item.Detail})
			}
			if len(milestones) > 0 {
				project.Milestones = milestones
				changed = true
			}
		}
		if len(detail.Rubric) > 0 {
			rubric := make([]course.RubricCriterion, 0, len(detail.Rubric))
			for ri, item := range detail.Rubric {
				criterion := strings.TrimSpace(item.Criterion)
				if criterion == "" {
					continue
				}
				points := item.Points
				if points <= 0 {
					points = item.Weight
				}
				rubric = append(rubric, course.RubricCriterion{ID: fmt.Sprintf("r%d", ri+1), Criterion: criterion, Points: points, Detail: item.Detail})
			}
			if len(rubric) > 0 {
				project.Rubric = rubric
				changed = true
			}
		}
	}
	if !changed {
		return raw, false
	}
	if _, err := s.store.UpdateCourse(ctx, updated, s.now()); err != nil {
		return raw, false
	}
	return updated, true
}

// confirmLecturePractice writes the practice sets of every lesson in one
// lecture.
func (s *Service) confirmLecturePractice(ctx context.Context, raw course.Course, unitIndex, lectureIndex int) ([]string, error) {
	if unitIndex < 0 || unitIndex >= len(raw.Units) {
		return nil, errors.New("unit not found")
	}
	if lectureIndex < 0 || lectureIndex >= len(raw.Units[unitIndex].Lectures) {
		return nil, errors.New("lecture not found")
	}
	lecture := raw.Units[unitIndex].Lectures[lectureIndex]
	ids := make([]string, 0, len(lecture.Lessons))
	for _, entry := range lecture.Lessons {
		setID, err := s.confirmLessonPractice(ctx, raw, entry)
		if err == nil && setID != "" {
			ids = append(ids, setID)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("no practice written")
	}
	return ids, nil
}

// confirmLessonPractice reuses an existing set for the lesson, otherwise
// generates one through the same prompt and validation the practice page
// uses. The set is keyed to the course-scoped outline lesson id (ol-<hash>)
// so every DSH route for the lesson finds it after a restart.
func (s *Service) confirmLessonPractice(ctx context.Context, raw course.Course, entry course.OutlineLesson) (string, error) {
	if existing, ok := s.existingPracticeSet(ctx, raw, entry); ok {
		return existing, nil
	}
	set, err := s.generateConfirmPracticeSet(ctx, raw, entry)
	if err != nil {
		return "", err
	}
	return set.ID, nil
}

func (s *Service) existingPracticeSet(ctx context.Context, raw course.Course, entry course.OutlineLesson) (string, bool) {
	sets, err := s.store.ListPracticeSets(ctx)
	if err != nil {
		return "", false
	}
	scopedKey := dshOutlineKey(raw.ID, entry.ID)
	desired := dshOutlineID(raw.ID, entry.ID)
	for _, set := range sets {
		if set.CourseID != raw.ID || len(set.Items) == 0 {
			continue
		}
		if set.LessonID == scopedKey || set.LessonID == desired || (entry.LessonID != "" && set.LessonID == entry.LessonID) {
			return set.ID, true
		}
	}
	return "", false
}

func (s *Service) generateConfirmPracticeSet(ctx context.Context, raw course.Course, entry course.OutlineLesson) (practice.Set, error) {
	request := practiceGenerateRequest{CourseID: raw.ID, LessonID: entry.ID, Mode: "practice", Count: 5}
	title, promptOutline, conceptIDs := practiceContext(raw, entry.ID, "", "practice")
	if strings.TrimSpace(title) == "" {
		title = "课后练习 · " + entry.Title
	}
	idKey := s.idempotencyKey("dsh-confirm", raw.ID+":"+entry.ID)
	prompt := fmt.Sprintf("请为课程《%s》的「%s」设计 %d 道高质量练习题。目标：%s\n", raw.Title, title, request.Count, raw.Goal)
	prompt += "学习者水平：" + raw.Level + "。优先覆盖概念理解、计算与迁移应用，不要出纯记忆或重复题。\n"
	prompt += "本范围大纲与知识点：\n" + promptOutline + "\n"
	prompt += "每个 item 的结构：{kind:'choice|multi|blank|number|short|work', prompt:'…', options:['…'], answer:…, tolerance:0, unit:'', hints:['…'], explanation:'…', rubric:['…'], difficulty:1, conceptIds:['cpt-…']}。\n"
	prompt += "choice 必须恰好 4 个选项且 answer 是正确选项的 0-based 索引；blank answer 是可接受字符串的数组；number answer 为数值并可带 tolerance；short/work 的 answer 为示例答案，rubric 为 2–4 条分步要点。\n"
	prompt += "数学与变量在题目和解析中用 $…$ 行内 LaTeX；每个 item 给 1–2 条不直接泄露答案的 hints 和简洁 explanation。\n"
	prompt += "只返回 JSON：{\"items\":[...]}，不要代码围栏或其它文字。"
	resultRaw, err := s.generateJSON(ctx, "practice", raw, prompt, maxPracticeTokens(request.Count), func(parsed json.RawMessage) error {
		_, parseErr := constructPractice(raw, request, title, conceptIDs, parsed)
		return parseErr
	})
	if err != nil {
		return practice.Set{}, err
	}
	generated, err := constructPractice(raw, request, title, conceptIDs, resultRaw)
	if err != nil {
		return practice.Set{}, err
	}
	generated.LessonID = dshOutlineKey(raw.ID, entry.ID)
	generated.ID = ""
	generated.CourseID = raw.ID
	generated.Title = title + " · " + idKey
	generated.CreatedAt, generated.UpdatedAt = s.now(), s.now()
	if err := generated.Normalize(); err != nil {
		return practice.Set{}, err
	}
	id, err := s.newID("prs")
	if err != nil {
		return practice.Set{}, err
	}
	generated.ID = id
	requestHash := hashRequest(map[string]any{"course": raw.ID, "lesson": generated.LessonID, "mode": "practice", "count": request.Count})
	created, err := s.store.CreatePracticeSet(ctx, generated, idKey, requestHash)
	if err != nil {
		return practice.Set{}, err
	}
	_ = s.store.CompleteRequestsForCourse(ctx, raw.ID, "practice", "intake")
	return created, nil
}

// rememberConfirmSets records the generated sets in the compat state under
// their course-scoped outline lesson ids.
func (s *Service) rememberConfirmSets(ctx context.Context, raw course.Course, setIDs []string) {
	if len(setIDs) == 0 {
		return
	}
	sets := make([]practice.Set, 0, len(setIDs))
	for _, id := range setIDs {
		if set, err := s.store.GetPracticeSet(ctx, id); err == nil {
			sets = append(sets, set)
		}
	}
	if len(sets) == 0 {
		return
	}
	_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
		for _, set := range sets {
			key := set.LessonID
			if key == "" {
				continue
			}
			dshRememberSet(state, raw.ID+"\x00"+key, set.ID, set)
			// The set is keyed by the scoped Go outline id (ol-<hash>); the
			// lesson/record and lesson/practice lookups use the DSH outline id
			// (les_<hash>). Remember both so either key resolves.
			if strings.HasPrefix(key, "ol-") {
				dshRememberSet(state, raw.ID+"\x00"+dshID("outline", key), set.ID, set)
			}
		}
	})
}

// confirmJobResult shape for job/get after a restart: dshGenericJobResult
// turns a confirmReport into the DSH result the Craft screen expects.
func confirmResult(report confirmReport) map[string]any {
	warnings := report.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	practiceReady := report.PracticeReady
	if practiceReady == nil {
		practiceReady = []string{}
	}
	return map[string]any{
		"courseId":      report.CourseID,
		"warnings":      warnings,
		"practiceReady": practiceReady,
		"projectsReady": report.ProjectsReady,
	}
}

// confirmResume reruns an interrupted confirm job from its persisted request.
// It is wired into jobResume for kind "confirm".
func (s *Service) confirmResume(ctx context.Context, job storage.CraftJob) (any, error) {
	goID := strings.TrimSpace(job.CourseID)
	if goID == "" {
		var request struct {
			CourseID string `json:"courseId"`
		}
		if json.Unmarshal(job.Request, &request) == nil {
			goID = strings.TrimSpace(request.CourseID)
		}
	}
	if goID == "" {
		return nil, errors.New("confirm job is missing its course id")
	}
	jobCtx, tracker, err := s.resumeJobTracker(ctx, job, job.Total, job.Label)
	if err != nil {
		return nil, err
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	report, runErr := s.runConfirmJob(jobCtx, tracker, goID)
	return s.finishJobResponse(jobCtx, tracker, confirmResult(report), runErr)
}
