package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

// unitOutlineWire is the shape an expand call returns for one unit.
type unitOutlineWire struct {
	Lectures []struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
		Lessons []struct {
			Title            string             `json:"title"`
			Summary          string             `json:"summary"`
			Objectives       []string           `json:"objectives"`
			Concepts         []blueprintConcept `json:"concepts"`
			EstimatedMinutes int                `json:"estMinutes"`
			EstimatedMin     int                `json:"estimatedMinutes"`
			Depth            string             `json:"depth"`
			Minutes          int                `json:"minutes"`
		} `json:"lessons"`
	} `json:"lectures"`
}

func (s *Service) craftExpand(ctx context.Context, raw json.RawMessage) (any, error) {
	var request craftExpandRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.CourseID = strings.TrimSpace(request.CourseID)
	if request.CourseID == "" {
		return nil, errors.New("courseId is required")
	}
	existing, err := s.store.GetCourse(ctx, request.CourseID)
	if err != nil {
		return nil, err
	}
	if existing.Status != "skeleton" && existing.Status != "blueprint" {
		return nil, errors.New("course is not a skeleton or blueprint waiting to be expanded")
	}
	if len(existing.Skeleton) == 0 {
		return nil, errors.New("course has no skeleton to expand")
	}
	// If every unit is already filled, finish immediately.
	if len(existing.Units) >= len(existing.Skeleton) {
		if existing.Status == "skeleton" {
			existing.Status = "blueprint"
			existing.Scope = "system"
			if err := existing.Normalize(); err != nil {
				return nil, err
			}
			if _, err := s.store.UpdateCourse(ctx, existing, s.now()); err != nil {
				return nil, err
			}
		}
		return map[string]any{
			"ok": true, "course": s.courseViewFor(existing), "done": len(existing.Units),
			"total": len(existing.Skeleton), "remaining": 0, "complete": true, "nextAction": "review",
		}, nil
	}
	// The next unfinished unit is always expanded in skeleton order. Optional
	// unitIndex is validated when supplied, and a resumed job reuses it.
	index := request.UnitIndex
	if index < 0 || index >= len(existing.Skeleton) {
		return nil, fmt.Errorf("unitIndex %d is outside the skeleton", index)
	}
	if len(existing.Units) > 0 && index < len(existing.Units) {
		// The requested unit is already persisted; continue with the next one
		// so a stale or resumed request never regenerates completed work.
		index = len(existing.Units)
	}
	if index != len(existing.Units) {
		return nil, fmt.Errorf("unitIndex %d is not the next unfinished unit (%d)", index, len(existing.Units))
	}
	total := len(existing.Skeleton)
	planned := existing.Skeleton[index]
	label := fmt.Sprintf("展开第 %d/%d 单元：%s", index+1, total, planned.Title)
	jobCtx, tracker, jobErr := s.beginJob(ctx, "expand", existing.ID, request, total, label)
	if jobErr != nil {
		return nil, jobErr
	}
	if s.hostCaller != nil {
		jobCtx = pluginruntime.WithHostCaller(jobCtx, s.hostCaller)
	}
	tracker.setPhase("expand", index, total, "正在"+label)
	updated, expandErr := s.expandNextUnit(jobCtx, tracker, existing)
	if expandErr != nil {
		return s.finishJobResponse(jobCtx, tracker, map[string]any{"course": s.courseViewFor(updated)}, expandErr)
	}
	remaining := len(updated.Skeleton) - len(updated.Units)
	nextAction := "expand"
	if remaining <= 0 {
		nextAction = "review"
	}
	return s.finishJobResponse(jobCtx, tracker, map[string]any{
		"ok": true, "course": s.courseViewFor(updated), "done": len(updated.Units),
		"total": len(updated.Skeleton), "remaining": remaining, "complete": remaining <= 0,
		"nextAction": nextAction, "unit": updated.Units[len(updated.Units)-1].Title,
	}, nil)
}

// expandNextUnit expands exactly one unit and persists it immediately. The
// caller loops with separate craft_expand app calls, keeping every model turn
// and app request comfortably inside the host's request window.
func (s *Service) expandNextUnit(ctx context.Context, tracker *jobTracker, existing course.Course) (course.Course, error) {
	if len(existing.Skeleton) == 0 {
		return existing, errors.New("course has no skeleton to expand")
	}
	if len(existing.Units) >= len(existing.Skeleton) {
		return existing, nil
	}
	if ctx.Err() != nil {
		return existing, ctx.Err()
	}
	index := len(existing.Units)
	planned := existing.Skeleton[index]
	total := len(existing.Skeleton)
	if tracker != nil {
		tracker.setPhase("expand", index, total, fmt.Sprintf("正在展开第 %d/%d 单元：%s", index+1, total, planned.Title))
	}
	unit, err := s.generateUnit(ctx, tracker, existing, index, planned)
	if err != nil {
		return existing, err
	}
	existing.Units = append(existing.Units, unit)
	existing.Scope = "system"
	if len(existing.Units) >= len(existing.Skeleton) {
		existing.Status = "blueprint"
	}
	if err := existing.Normalize(); err != nil {
		return existing, err
	}
	existing.UpdatedAt = s.now()
	updated, err := s.store.UpdateCourse(ctx, existing, s.now())
	if err != nil {
		return existing, err
	}
	if tracker != nil {
		tracker.setPreview(map[string]any{
			"title": updated.Title, "unit": planned.Title,
			"units": skeletonUnitTitles(updated.Skeleton), "expandedUnits": len(updated.Units),
			"plannedLessons": updated.TotalLessons(),
		}, "expand")
		tracker.setPhase("expand", index+1, total, fmt.Sprintf("第 %d/%d 单元已完成：%s", index+1, total, planned.Title))
	}
	return updated, nil
}

func (s *Service) generateUnit(ctx context.Context, tracker *jobTracker, value course.Course, index int, planned course.SkeletonUnit) (course.Unit, error) {
	prompt := buildUnitExpandPrompt(value, index, planned)
	conceptIDs := existingConceptIDs(value)
	raw, err := s.generateJSONWithProgress(ctx, tracker, "blueprint", value, prompt, func(parsed json.RawMessage) error {
		_, convertErr := constructUnitOutlineWithConcepts(planned, parsed, conceptIDs)
		return convertErr
	})
	if err != nil {
		return course.Unit{}, err
	}
	return constructUnitOutlineWithConcepts(planned, raw, conceptIDs)
}

// existingConceptIDs reuses concept ids for repeated labels across units so
// mastery and practice evidence accumulates instead of creating duplicates.
func existingConceptIDs(value course.Course) map[string]string {
	ids := map[string]string{}
	next := 1
	for _, unit := range value.Units {
		for _, lecture := range unit.Lectures {
			for _, item := range lecture.Lessons {
				for _, concept := range item.Concepts {
					label := strings.TrimSpace(concept.Label)
					id := strings.TrimSpace(concept.ID)
					if label == "" || id == "" {
						continue
					}
					ids[label] = id
					if strings.HasPrefix(id, "cpt-") {
						var number int
						if _, parseErr := fmt.Sscanf(id, "cpt-%d", &number); parseErr == nil && number >= next {
							next = number + 1
						}
					}
				}
			}
		}
	}
	// Store the next available number under a reserved empty-label key.
	highest := next - 1
	ids["next"] = fmt.Sprintf("cpt-%03d", highest+1)
	return ids
}

func buildUnitExpandPrompt(value course.Course, index int, planned course.SkeletonUnit) string {
	var out strings.Builder
	out.WriteString("你正在把系统课的一个单元展开成可直接教学的讲次大纲。只写当前单元，不重写其他单元。\n")
	out.WriteString("课程：" + value.Title + "；目标：" + value.Goal + "\n")
	out.WriteString("总单元数：" + fmt.Sprint(len(value.Skeleton)) + "。本次只展开第 " + fmt.Sprint(index+1) + " 个单元：\n")
	out.WriteString("- 单元标题：" + planned.Title + "\n")
	if planned.Summary != "" {
		out.WriteString("- 单元摘要：" + planned.Summary + "\n")
	}
	if len(planned.Objectives) > 0 {
		out.WriteString("- 单元目标：" + strings.Join(planned.Objectives, "；") + "\n")
	}
	if len(planned.Points) > 0 {
		out.WriteString("- 必须覆盖的关键知识点：" + strings.Join(planned.Points, "、") + "\n")
	}
	if len(value.Units) > 0 {
		out.WriteString("- 之前单元的讲次（用于衔接，不要重复）：\n")
		for _, unit := range value.Units {
			out.WriteString("  " + unit.Title + "：")
			for _, lecture := range unit.Lectures {
				for _, lesson := range lecture.Lessons {
					out.WriteString(lesson.Title + "；")
				}
			}
			out.WriteString("\n")
		}
	}
	out.WriteString("- 后续单元（不要提前讲）：")
	for i := index + 1; i < len(value.Skeleton); i++ {
		out.WriteString(" " + value.Skeleton[i].Title + "；")
	}
	out.WriteString("\n")
	lessons := planned.Lessons
	if lessons < 1 {
		lessons = 6
	}
	out.WriteString(`要求：
- 把本单元拆成 1–4 个 lecture，每个 lecture 下 2–4 个 lesson，总共尽量接近 ` + fmt.Sprint(lessons) + ` 讲（不得少于 3 讲、不得多于 18 讲）。
- 每讲只讲一个核心概念，标题具体，不要使用“绪论”“其他”“综合”等空泛标题；先修关系按顺序排列。
- 每讲给出 summary、1–3 条可观测 objectives、1–3 个 concepts（短名称）、estMinutes（15–25 分钟）和 depth。
- depth 只能是 intuition、definition、derivation、application、extension 之一。
返回结构：
{"lectures":[{"title":"…","summary":"…","lessons":[{"title":"…","summary":"…","objectives":["…"],"concepts":["…"],"estMinutes":18,"depth":"intuition"}]}]}`)
	return out.String()
}

func constructUnitOutline(planned course.SkeletonUnit, raw json.RawMessage) (course.Unit, error) {
	return constructUnitOutlineWithConcepts(planned, raw, map[string]string{})
}

func constructUnitOutlineWithConcepts(planned course.SkeletonUnit, raw json.RawMessage, conceptIDs map[string]string) (course.Unit, error) {
	if conceptIDs == nil {
		conceptIDs = map[string]string{}
	}
	next := 1
	if hint := strings.TrimSpace(conceptIDs["next"]); hint != "" {
		if _, err := fmt.Sscanf(hint, "cpt-%d", &next); err != nil || next < 1 {
			next = 1
		}
	}
	var wire unitOutlineWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return course.Unit{}, err
	}
	if len(wire.Lectures) == 0 {
		return course.Unit{}, errors.New("the expanded unit has no lectures")
	}
	unit := course.Unit{Title: planned.Title, Summary: planned.Summary, Objectives: planned.Objectives}
	for _, lecture := range wire.Lectures {
		outLecture := course.Lecture{Title: lecture.Title, Summary: lecture.Summary}
		if strings.TrimSpace(outLecture.Title) == "" {
			outLecture.Title = planned.Title
		}
		for _, lesson := range lecture.Lessons {
			item := course.OutlineLesson{
				Title: lesson.Title, Summary: lesson.Summary,
				Objectives: lesson.Objectives, EstimatedMinutes: firstPositive(lesson.EstimatedMinutes, lesson.EstimatedMin, lesson.Minutes),
				Depth: normalizeBlueprintDepth(lesson.Depth), Kind: "lesson",
			}
			for _, conceptItem := range lesson.Concepts {
				label := strings.TrimSpace(conceptItem.String())
				if label == "" {
					continue
				}
				id := conceptIDs[label]
				if id == "" {
					id = fmt.Sprintf("cpt-%03d", next)
					next++
					conceptIDs[label] = id
				}
				item.Concepts = append(item.Concepts, course.Concept{ID: id, Label: label})
			}
			if strings.TrimSpace(item.Title) == "" {
				continue
			}
			outLecture.Lessons = append(outLecture.Lessons, item)
		}
		if len(outLecture.Lessons) > 0 {
			unit.Lectures = append(unit.Lectures, outLecture)
		}
	}
	if len(unit.Lectures) == 0 {
		return course.Unit{}, errors.New("the expanded unit has no usable lessons")
	}
	return unit, nil
}

func (s *Service) resumeExpandJob(ctx context.Context, job storage.CraftJob) (any, error) {
	var request craftExpandRequest
	if len(job.Request) > 0 {
		_ = json.Unmarshal(job.Request, &request)
	}
	request.CourseID = job.CourseID
	if request.CourseID == "" {
		return nil, errors.New("job is missing its course id")
	}
	return s.craftExpand(ctx, mustRaw(request))
}
