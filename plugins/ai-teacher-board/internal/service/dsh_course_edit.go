package service

import (
	"context"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
)

func (s *Service) dshCourseSaveBlueprint(ctx context.Context, payload map[string]any) (any, error) {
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
	blueprint := dshMap(payload["blueprint"])
	if blueprint == nil {
		return nil, dshErr("invalid", "缺少课程蓝图")
	}
	updated := existing
	if err := dshFillCourseFromBlueprint(&updated, blueprint); err != nil {
		return nil, err
	}
	if updated.Title == "" {
		updated.Title = existing.Title
	}
	if updated.Status != "skeleton" && updated.Status != "blueprint" && updated.Status != "ready" {
		updated.Status = existing.Status
	}
	if updated.Status == "blueprint" && len(updated.Projects) == 0 {
		updated.Projects = existing.Projects
	}
	if updated.Status == "ready" {
		// Editing a running course must keep the lesson boards attached to the
		// outline entries the learner already started.
		dshKeepLinkedLessons(&updated, existing)
	}
	if _, err := s.callTeacher(ctx, "teacher.course_update", map[string]any{"course": updated}); err != nil {
		return nil, err
	}
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.OutlineMeta == nil {
			state.OutlineMeta = map[string]map[string]map[string]any{}
		}
		rows := state.OutlineMeta[goID]
		if rows == nil {
			rows = map[string]map[string]any{}
		}
		for ui := range updated.Units {
			for li := range updated.Units[ui].Lectures {
				for oi, entry := range updated.Units[ui].Lectures[li].Lessons {
					lessonKey := dshOutlineKey(goID, entry.ID)
					sourceLesson := dshBlueprintLesson(blueprint, ui, li, oi)
					if sourceLesson == nil {
						continue
					}
					row := rows[lessonKey]
					if row == nil {
						row = map[string]any{}
					}
					row["sources"] = dshSlice(sourceLesson["sources"])
					row["requires"] = dshStrings(sourceLesson["requires"])
					row["terms"] = dshStrings(sourceLesson["terms"])
					rows[lessonKey] = row
				}
			}
		}
		state.OutlineMeta[goID] = rows
		if assumed := dshSlice(blueprint["assumed"]); len(assumed) > 0 {
			if state.Assumed == nil {
				state.Assumed = map[string][]map[string]any{}
			}
			items := make([]map[string]any, 0, len(assumed))
			for _, item := range assumed {
				if value := dshMap(item); value != nil {
					items = append(items, value)
				}
			}
			state.Assumed[goID] = items
		}
	}); err != nil {
		return nil, err
	}
	raw, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return nil, err
	}
	mapped, err := s.dshMapCourse(ctx, raw)
	if err != nil {
		return nil, err
	}
	return map[string]any{"course": mapped["course"]}, nil
}

func dshBlueprintLesson(blueprint map[string]any, ui, li, oi int) map[string]any {
	units := dshSlice(blueprint["units"])
	if ui < 0 || ui >= len(units) {
		return nil
	}
	lectures := dshSlice(dshMap(units[ui])["lectures"])
	if li < 0 || li >= len(lectures) {
		return nil
	}
	lessons := dshSlice(dshMap(lectures[li])["lessons"])
	if oi < 0 || oi >= len(lessons) {
		return nil
	}
	return dshMap(lessons[oi])
}

func dshKeepLinkedLessons(updated *course.Course, existing course.Course) {
	oldIDs := map[string]string{}
	for ui := range existing.Units {
		for li := range existing.Units[ui].Lectures {
			for oi, entry := range existing.Units[ui].Lectures[li].Lessons {
				if entry.LessonID == "" {
					continue
				}
				oldIDs[entry.ID] = entry.LessonID
				oldIDs[dshOutlineID(existing.ID, entry.ID)] = entry.LessonID
				oldIDs[dshID("outline", entry.ID)] = entry.LessonID
				oldIDs[fmt.Sprintf("pos:%d:%d:%d", ui, li, oi)] = entry.LessonID
			}
		}
	}
	for ui := range updated.Units {
		for li := range updated.Units[ui].Lectures {
			for oi, entry := range updated.Units[ui].Lectures[li].Lessons {
				if entry.LessonID != "" {
					continue
				}
				if linked := oldIDs[entry.ID]; linked != "" {
					updated.Units[ui].Lectures[li].Lessons[oi].LessonID = linked
				} else if linked := oldIDs[fmt.Sprintf("pos:%d:%d:%d", ui, li, oi)]; linked != "" {
					updated.Units[ui].Lectures[li].Lessons[oi].LessonID = linked
				}
			}
		}
	}
}

// dshFillCourseFromBlueprint writes the editable DSH blueprint back onto the
// Go course model. Existing unit and concept ids are preserved whenever the
// DSH id resolves to them so mastery evidence survives an outline edit.
func dshFillCourseFromBlueprint(dst *course.Course, blueprint map[string]any) error {
	if dst == nil || blueprint == nil {
		return dshErr("invalid", "缺少蓝图")
	}
	old := *dst
	if value, ok := blueprint["title"].(string); ok {
		dst.Title = strings.TrimSpace(value)
	}
	if value, ok := blueprint["subtitle"].(string); ok {
		dst.Subtitle = value
	}
	if value, ok := blueprint["emoji"].(string); ok {
		dst.Emoji = value
	}
	if value, ok := blueprint["summary"].(string); ok {
		dst.Summary = value
	}
	if value, ok := blueprint["goal"].(string); ok {
		dst.Goal = value
	}
	if value, ok := blueprint["language"].(string); ok {
		dst.Language = value
	}
	if value, ok := blueprint["level"].(string); ok {
		dst.Level = value
	}
	if status := strings.ToLower(strings.TrimSpace(dshString(blueprint, "status"))); status != "" {
		switch status {
		case "intake", "blueprint", "draft", "skeleton", "ready":
			dst.Status = status
		}
	}
	if scope := strings.ToLower(strings.TrimSpace(dshString(blueprint, "scope"))); scope != "" {
		dst.Scope = scope
	}
	if settings := dshMap(blueprint["settings"]); settings != nil {
		if value := dshString(settings, "timeline"); value != "" {
			dst.Settings.Timeline = value
		}
		if value := dshString(settings, "size"); value != "" {
			dst.Settings.Size = value
		}
		if value := dshInt(settings, "weeklyMinutes"); value > 0 {
			dst.Settings.WeeklyMinutes = value
		}
		if value := dshString(settings, "deadline"); value != "" {
			dst.Settings.Deadline = value
		}
		if value := dshSlice(settings["studyDays"]); len(value) > 0 {
			days := make([]int, 0, len(value))
			for _, day := range value {
				switch v := day.(type) {
				case float64:
					days = append(days, int(v))
				case int:
					days = append(days, v)
				}
			}
			if len(days) > 0 {
				dst.Settings.StudyDays = days
			}
		}
	}
	if _, has := blueprint["materialIds"]; has {
		materialIDs := dshStrings(blueprint["materialIds"])
		materials := make([]course.Material, 0, len(materialIDs))
		for _, id := range materialIDs {
			if existing := findCourseMaterial(old.Materials, id); existing != nil {
				materials = append(materials, *existing)
			}
		}
		dst.Materials = materials
	}
	units := dshSlice(blueprint["units"])
	if len(units) > 0 {
		outUnits := make([]course.Unit, 0, len(units))
		for ui, unitValue := range units {
			unitMap := dshMap(unitValue)
			unitID := dshString(unitMap, "id")
			if oldID := dshMatchUnitID(old, unitID, ui); oldID != "" {
				unitID = oldID
			}
			unit := course.Unit{ID: unitID, Title: dshString(unitMap, "title"), Summary: dshString(unitMap, "summary"), Objectives: dshStrings(unitMap["objectives"])}
			lectures := dshSlice(unitMap["lectures"])
			for li, lectureValue := range lectures {
				lectureMap := dshMap(lectureValue)
				lectureID := dshString(lectureMap, "id")
				if oldID := dshMatchLectureID(old, lectureID, ui, li); oldID != "" {
					lectureID = oldID
				}
				lecture := course.Lecture{ID: lectureID, Title: dshString(lectureMap, "title"), Summary: dshString(lectureMap, "summary")}
				lessons := dshSlice(lectureMap["lessons"])
				for oi, lessonValue := range lessons {
					lessonMap := dshMap(lessonValue)
					lessonID := dshString(lessonMap, "id")
					if oldID := dshMatchLessonID(old, lessonID, ui, li, oi); oldID != "" {
						lessonID = oldID
					}
					entry := course.OutlineLesson{
						ID: lessonID, Title: dshString(lessonMap, "title"), Summary: dshString(lessonMap, "summary"),
						Objectives: dshStrings(lessonMap["objectives"]), EstimatedMinutes: dshInt(lessonMap, "estMinutes"),
						Kind: dshString(lessonMap, "kind"), Depth: dshString(lessonMap, "depth"),
					}
					for _, conceptValue := range dshSlice(lessonMap["concepts"]) {
						conceptMap := dshMap(conceptValue)
						conceptID := dshString(conceptMap, "id")
						if conceptID == "" {
							continue
						}
						label := firstNonEmpty(dshString(conceptMap, "name"), dshString(conceptMap, "label"), conceptID)
						entry.Concepts = append(entry.Concepts, course.Concept{ID: dshResolveConceptID(old, conceptID), Label: label})
					}
					lecture.Lessons = append(lecture.Lessons, entry)
				}
				unit.Lectures = append(unit.Lectures, lecture)
			}
			outUnits = append(outUnits, unit)
		}
		dst.Units = outUnits
	}
	if _, has := blueprint["projects"]; has {
		dst.Projects = dshProjectsToGo(dshSlice(blueprint["projects"]), dst)
	}
	return nil
}

func dshMatchUnitID(old course.Course, value string, index int) string {
	if value == "" {
		return ""
	}
	for i, unit := range old.Units {
		if unit.ID == value || dshUnitDSHID(old.ID, unit.ID) == value || dshID("unit", unit.ID) == value || dshUnitKey(old, unit, i) == value {
			return unit.ID
		}
	}
	if index >= 0 && index < len(old.Units) {
		if dshUnitDSHID(old.ID, old.Units[index].ID) == value || dshID("unit", old.Units[index].ID) == value {
			return old.Units[index].ID
		}
	}
	for i, planned := range old.Skeleton {
		if planned.ID == value || dshUnitDSHID(old.ID, planned.ID) == value {
			if i < len(old.Units) {
				return old.Units[i].ID
			}
		}
	}
	return ""
}

func dshMatchLectureID(old course.Course, value string, ui, li int) string {
	if value == "" {
		return ""
	}
	for _, unit := range old.Units {
		for i, lecture := range unit.Lectures {
			if lecture.ID == value || dshLectureDSHID(old.ID, lecture.ID) == value || dshID("lecture", lecture.ID) == value || dshID("lecture", fmt.Sprintf("lec-%d-%d", ui+1, i+1)) == value {
				return lecture.ID
			}
		}
	}
	if ui >= 0 && ui < len(old.Units) && li >= 0 && li < len(old.Units[ui].Lectures) {
		if dshLectureDSHID(old.ID, old.Units[ui].Lectures[li].ID) == value || dshID("lecture", old.Units[ui].Lectures[li].ID) == value {
			return old.Units[ui].Lectures[li].ID
		}
	}
	return ""
}

func dshMatchLessonID(old course.Course, value string, ui, li, oi int) string {
	if value == "" {
		return ""
	}
	for _, unit := range old.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				if entry.ID == value || dshOutlineID(old.ID, entry.ID) == value || dshID("outline", entry.ID) == value {
					return entry.ID
				}
			}
		}
	}
	if ui >= 0 && ui < len(old.Units) && li >= 0 && li < len(old.Units[ui].Lectures) && oi >= 0 && oi < len(old.Units[ui].Lectures[li].Lessons) {
		entry := old.Units[ui].Lectures[li].Lessons[oi]
		if dshOutlineID(old.ID, entry.ID) == value || dshID("outline", entry.ID) == value || dshID("outline", fmt.Sprintf("ol-%d-%d-%d", ui+1, li+1, oi+1)) == value {
			return entry.ID
		}
	}
	return ""
}

func dshResolveConceptID(old course.Course, value string) string {
	for _, unit := range old.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				for _, concept := range entry.Concepts {
					if concept.ID == value || dshConceptDSHID(old.ID, concept.ID) == value || dshID("concept", concept.ID) == value || dshID("concept", concept.ID) == value {
						return concept.ID
					}
				}
			}
		}
	}
	if dshAllowedID.MatchString(value) {
		// Store a Go-shaped id so dshID("concept", id) round-trips to the same value.
		return strings.Replace(value, "cpt_", "cpt-", 1)
	}
	return value
}

func findCourseMaterial(materials []course.Material, value string) *course.Material {
	for i := range materials {
		if materials[i].ID == value || dshID("material", materials[i].ID) == value {
			return &materials[i]
		}
	}
	return nil
}

func dshProjectsToGo(values []any, target *course.Course) []course.Project {
	out := make([]course.Project, 0, len(values))
	for i, projectValue := range values {
		projectMap := dshMap(projectValue)
		if projectMap == nil {
			continue
		}
		project := course.Project{
			ID: dshString(projectMap, "id"), Title: dshString(projectMap, "title"), Kind: dshString(projectMap, "kind"),
			Brief: dshString(projectMap, "brief"), Skills: dshStrings(projectMap["skills"]),
			StarterFileContents: map[string]string{},
		}
		if project.ID == "" {
			project.ID = fmt.Sprintf("prj-%d", i+1)
		}
		if unitID := dshString(projectMap, "unitId"); unitID != "" && target != nil {
			for ui, unit := range target.Units {
				if unit.ID == unitID || dshUnitDSHID(target.ID, unit.ID) == unitID || dshID("unit", unit.ID) == unitID || dshUnitKey(*target, unit, ui) == unitID {
					project.UnitID = unit.ID
					break
				}
			}
			if project.UnitID == "" {
				project.UnitID = unitID
			}
		}
		for mIndex, milestoneValue := range dshSlice(projectMap["milestones"]) {
			milestoneMap := dshMap(milestoneValue)
			id := dshString(milestoneMap, "id")
			if id == "" {
				id = fmt.Sprintf("m%d", mIndex+1)
			}
			project.Milestones = append(project.Milestones, course.Milestone{ID: id, Title: dshString(milestoneMap, "title"), Detail: dshString(milestoneMap, "detail")})
		}
		for rIndex, rubricValue := range dshSlice(projectMap["rubric"]) {
			rubricMap := dshMap(rubricValue)
			id := dshString(rubricMap, "id")
			if id == "" {
				id = fmt.Sprintf("r%d", rIndex+1)
			}
			project.Rubric = append(project.Rubric, course.RubricCriterion{ID: id, Criterion: dshString(rubricMap, "criterion"), Points: dshInt(rubricMap, "points"), Detail: dshString(rubricMap, "detail")})
		}
		for _, fileValue := range dshSlice(projectMap["starterFiles"]) {
			fileMap := dshMap(fileValue)
			path := strings.TrimSpace(dshString(fileMap, "path"))
			if path == "" {
				continue
			}
			project.StarterFiles = append(project.StarterFiles, path)
			project.StarterFileContents[path] = dshString(fileMap, "content")
		}
		out = append(out, project)
	}
	return out
}
