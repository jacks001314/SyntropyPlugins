package service

import (
	"context"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
)

func (s *Service) dshCourseStart(ctx context.Context, payload map[string]any) (any, error) {
	goal := strings.TrimSpace(dshString(payload, "goal"))
	materialValues := dshStrings(payload["materialIds"])
	attachments := make([]course.Material, 0, len(materialValues))
	seen := map[string]bool{}
	for _, value := range materialValues {
		goID, err := s.resolveMaterialID(ctx, value)
		if err != nil || seen[goID] {
			continue
		}
		seen[goID] = true
		record, err := s.store.GetMaterial(ctx, goID)
		if err != nil {
			continue
		}
		attachments = append(attachments, course.Material{
			ID: record.ID, Title: record.Title, Kind: record.Kind, Reference: record.Source,
			Summary: record.Summary, Pages: record.Pages,
		})
	}
	if goal == "" && len(attachments) == 0 {
		return nil, dshErr("invalid", "请先输入学习目标或添加资料")
	}
	request := map[string]any{
		"goal": goal, "mode": "course", "webResearch": dshBool(payload, "web"),
		"skipQuestions": dshBool(payload, "quick"), "attachments": attachments,
	}
	response, err := s.callTeacher(ctx, "teacher.craft_start", request)
	if err != nil {
		return nil, err
	}
	transform := func(raw any) any {
		object := dshMap(raw)
		courseID := dshString(object, "courseId")
		if courseID == "" {
			courseID = dshString(dshMap(object["course"]), "id")
		}
		out := map[string]any{"courseId": dshID("course", courseID)}
		if dshMapHas(object, "questionCount") {
			out["questionCount"] = dshInt(object, "questionCount")
		}
		if dshMapHas(object, "skipQuestions") {
			out["skipQuestions"] = dshBool(object, "skipQuestions")
		}
		return out
	}
	if dshMap(response["job"]) != nil {
		return s.dshJobResponse(ctx, response, transform)
	}
	// Legacy fallback: craft_start returned the course synchronously.
	object := dshMap(response)
	courseID := dshString(dshMap(object["course"]), "id")
	if courseID == "" {
		courseID = dshString(object, "courseId")
	}
	return s.dshCompletedJob(ctx, "questions", map[string]any{"courseId": dshID("course", courseID)}), nil
}

func (s *Service) dshCourseIntake(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	request := map[string]any{"courseId": goID}
	if answers, ok := payload["answers"].(map[string]any); ok {
		request["answers"] = answers
	}
	for _, key := range []string{"timeline", "size", "deadline"} {
		if value := strings.TrimSpace(dshString(payload, key)); value != "" {
			request[key] = value
		}
	}
	if weekly := dshInt(payload, "weeklyMinutes"); weekly > 0 {
		request["weeklyMinutes"] = weekly
	}
	response, err := s.callTeacher(ctx, "teacher.craft_blueprint", request)
	if err != nil {
		return nil, err
	}
	transform := func(raw any) any {
		object := dshMap(raw)
		courseID := dshString(object, "courseId")
		if courseID == "" {
			courseID = dshString(dshMap(object["course"]), "id")
		}
		if courseID == "" {
			courseID = goID
		}
		return map[string]any{"courseId": dshID("course", courseID)}
	}
	if dshMap(response["job"]) != nil {
		return s.dshJobResponse(ctx, response, transform)
	}
	return s.dshCompletedJob(ctx, "blueprint", transform(response)), nil
}

// dshCourseSkeletonRevise asks the host teacher for a revised blueprint and
// keeps the DSH-specific skeleton view (planned lesson counts, material
// sources, assumed items and the learner's instruction) beside the Go
// proposal so the system-course skeleton screen shows a usable diff before
// the learner applies it.
func (s *Service) dshCourseSkeletonRevise(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	raw, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return nil, err
	}
	if raw.Status != "skeleton" {
		return s.dshCourseRevise(ctx, "course/revise", payload)
	}
	instruction := strings.TrimSpace(dshString(payload, "instruction"))
	if instruction == "" {
		return nil, dshErr("invalid", "请填写修改意见")
	}
	skeletonInput := dshMap(payload["skeleton"])
	if skeletonInput == nil {
		skeletonInput = dshMap(payload["blueprint"])
	}
	base := raw
	if skeletonInput != nil {
		applySkeletonInputToCourse(&base, skeletonInput)
		if err := base.Normalize(); err != nil {
			return nil, dshErr("invalid", err.Error())
		}
		if _, err := s.store.UpdateCourse(ctx, base, s.now()); err != nil {
			return nil, err
		}
		base, err = s.store.GetCourse(ctx, goID)
		if err != nil {
			return nil, err
		}
	}
	response, err := s.callTeacher(ctx, "teacher.blueprint_revise", map[string]any{"courseId": goID, "instruction": instruction})
	if err != nil {
		return nil, err
	}
	transform := func(any) any {
		// The skeleton page reloads the course after the job, so the result
		// only has to carry the course id for resumable DSH jobs.
		return map[string]any{"courseId": dshID("course", goID)}
	}
	// Build the DSH skeleton view from the revised blueprint: keep the
	// original skeleton ids so skeletonDiff pairs units, but take the revised
	// titles, summaries, objectives, key points and lesson counts.
	meta := map[string]map[string]any{}
	proposedUnits := make([]any, 0, len(base.Skeleton))
	if proposalRaw, found, getErr := s.store.GetBlueprintProposal(ctx, goID); getErr == nil && found && len(proposalRaw.Units) > 0 {
		for i, unit := range proposalRaw.Units {
			id := dshUnitDSHID(goID, fmt.Sprintf("ske-%d", i+1))
			if i < len(base.Skeleton) {
				id = dshUnitDSHID(goID, base.Skeleton[i].ID)
			}
			lessons := 0
			points := make([]string, 0)
			seenPoints := map[string]bool{}
			for _, lecture := range unit.Lectures {
				for _, entry := range lecture.Lessons {
					lessons++
					for _, concept := range entry.Concepts {
						if strings.TrimSpace(concept.Label) != "" && !seenPoints[concept.Label] {
							seenPoints[concept.Label] = true
							points = append(points, concept.Label)
						}
					}
				}
			}
			if lessons == 0 {
				lessons = 1
			}
			row := map[string]any{
				"id": id, "title": unit.Title, "summary": unit.Summary,
				"objectives": append([]string{}, unit.Objectives...), "points": points, "lessons": lessons,
			}
			if skeletonInput != nil {
				if inputUnits := dshSlice(skeletonInput["units"]); i < len(inputUnits) {
					if input := dshMap(inputUnits[i]); input != nil {
						if sources, has := input["sources"]; has {
							row["sources"] = sources
						}
					}
				}
			}
			proposedUnits = append(proposedUnits, row)
		}
	} else {
		for _, planned := range base.Skeleton {
			id := dshUnitDSHID(goID, planned.ID)
			proposedUnits = append(proposedUnits, map[string]any{
				"id": id, "title": planned.Title, "summary": planned.Summary,
				"objectives": append([]string{}, planned.Objectives...), "points": append([]string{}, planned.Points...),
				"lessons": max(1, planned.Lessons),
			})
		}
	}
	meta["units"] = map[string]any{"items": proposedUnits}
	meta["assumed"] = map[string]any{"items": dshAssumed(ctx, s, goID)}
	if _, stateErr := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.ProposalNotes == nil {
			state.ProposalNotes = map[string]string{}
		}
		state.ProposalNotes[goID] = instruction
		if state.ProposalMeta == nil {
			state.ProposalMeta = map[string]map[string]map[string]any{}
		}
		state.ProposalMeta[goID] = meta
	}); stateErr != nil {
		return nil, stateErr
	}
	if dshMap(response["job"]) != nil {
		return s.dshJobResponse(ctx, response, transform)
	}
	return s.dshCompletedJob(ctx, "revise", transform(response)), nil
}

// applySkeletonInputToCourse writes a DSH skeleton edit (the shape the
// skeleton screen saves through course/skeleton-save) onto a course.
func applySkeletonInputToCourse(dst *course.Course, skeleton map[string]any) {
	if dst == nil || skeleton == nil {
		return
	}
	if value, ok := skeleton["title"].(string); ok && strings.TrimSpace(value) != "" {
		dst.Title = strings.TrimSpace(value)
	}
	if value, ok := skeleton["subtitle"].(string); ok {
		dst.Subtitle = value
	}
	if value, ok := skeleton["emoji"].(string); ok && value != "" {
		dst.Emoji = value
	}
	if value, ok := skeleton["summary"].(string); ok {
		dst.Summary = value
	}
	if value, ok := skeleton["level"].(string); ok {
		dst.Level = value
	}
	if value, ok := skeleton["language"].(string); ok && value != "" {
		dst.Language = value
	}
	units := dshSlice(skeleton["units"])
	if len(units) == 0 {
		return
	}
	planned := make([]course.SkeletonUnit, 0, len(units))
	for i, unitValue := range units {
		unitMap := dshMap(unitValue)
		id := dshString(unitMap, "id")
		oldID := ""
		for _, candidate := range dst.Skeleton {
			if dshUnitDSHID(dst.ID, candidate.ID) == id || dshID("unit", candidate.ID) == id || candidate.ID == id {
				oldID = candidate.ID
				break
			}
		}
		if oldID == "" {
			oldID = fmt.Sprintf("ske-%d", i+1)
		}
		lessonCount := dshInt(unitMap, "lessons")
		if lessonCount <= 0 {
			lessonCount = 1
		}
		planned = append(planned, course.SkeletonUnit{
			ID: oldID, Title: dshString(unitMap, "title"), Summary: dshString(unitMap, "summary"),
			Objectives: dshStrings(unitMap["objectives"]), Points: dshStrings(unitMap["points"]),
			Lessons: lessonCount,
		})
	}
	dst.Skeleton = planned
	if value, ok := skeleton["title"].(string); !ok || strings.TrimSpace(value) == "" {
		if len(planned) > 0 {
			dst.Title = planned[0].Title
		}
	}
}
