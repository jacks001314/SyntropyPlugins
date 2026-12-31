package service

import (
	"context"
	"strings"
	"time"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/flashcard"
	storage "ai_teacher_board/internal/storage/sqlite"
)

func (s *Service) dshCourseEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "course/list":
		return s.dshCourseList(ctx)
	case "course/get":
		return s.dshCourseGet(ctx, payload)
	case "course/start":
		return s.dshCourseStart(ctx, payload)
	case "course/intake":
		return s.dshCourseIntake(ctx, payload)
	case "course/save-blueprint":
		return s.dshCourseSaveBlueprint(ctx, payload)
	case "course/confirm":
		return s.dshCourseConfirm(ctx, payload)
	case "course/revise":
		return s.dshCourseRevise(ctx, endpoint, payload)
	case "course/skeleton-revise":
		return s.dshCourseSkeletonRevise(ctx, payload)
	case "course/proposal-apply":
		return s.dshCourseProposalApply(ctx, payload)
	case "course/proposal-discard":
		return s.dshCourseProposalDiscard(ctx, payload)
	case "course/skeleton-save":
		return s.dshCourseSkeletonSave(ctx, payload)
	case "course/expand":
		return s.dshCourseExpand(ctx, payload)
	case "course/rework-lesson", "course/bridge-lesson", "course/toc-lesson", "course/toc-fill":
		return s.dshCourseCraftEndpoint(ctx, endpoint, payload)
	case "course/add-materials":
		return s.dshCourseAddMaterials(ctx, payload)
	case "course/toc":
		return s.dshCourseTOC(ctx, payload)
	case "course/toc-skip":
		return s.dshCourseTOCSkip(ctx, payload)
	case "course/update":
		return s.dshCourseUpdate(ctx, payload)
	case "course/remove":
		return s.dshCourseRemove(ctx, payload)
	case "course/export":
		return s.dshCourseExport(ctx, payload)
	case "course/import":
		return s.dshCourseImport(ctx, payload)
	case "course/card-session", "course/card-review", "course/card-take-back":
		return s.dshCourseCardEndpoint(ctx, endpoint, payload)
	}
	return nil, dshUnsupported(endpoint)
}

func (s *Service) dshCourseList(ctx context.Context) (any, error) {
	courses, err := s.store.ListCourses(ctx)
	if err != nil {
		return nil, err
	}
	state, _ := s.getDSHState(ctx)
	items := make([]map[string]any, 0, len(courses))
	for _, raw := range courses {
		if state != nil && state.HiddenCourses[raw.ID] {
			continue
		}
		items = append(items, dshMapCourseSummary(ctx, raw, s))
	}
	return items, nil
}

func (s *Service) dshCourseGet(ctx context.Context, payload map[string]any) (any, error) {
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
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	lessons, err := s.store.ListLessons(ctx, "")
	if err != nil {
		return nil, err
	}
	masteryStates, err := s.store.ListMastery(ctx)
	if err != nil {
		return nil, err
	}
	mistakes, err := s.store.ListMistakes(ctx, true, 100)
	if err != nil {
		return nil, err
	}
	cards, _ := s.store.ListFlashcards(ctx, false)
	now := s.now()
	mapped, err := s.dshMapCourse(ctx, raw)
	if err != nil {
		return nil, err
	}
	progress := dshMapProgress(ctx, raw, lessons, masteryStates, state)
	detail := mapped
	detail["progress"] = progress
	ready := detail["ready"].(map[string]any)
	ready["practice"] = s.dshPracticeReady(ctx, raw)
	ready["sheets"] = dshSheetReady(raw)
	ready["cards"] = dshCardsReady(raw, cards, now)
	detail["mistakes"] = dshMapMistakes(mistakes, raw, lessons)
	detail["proposal"] = s.dshProposal(ctx, raw)
	detail["jobs"] = s.dshCourseJobs(ctx, raw.ID)
	if state.Profile != nil {
		detail["profile"] = state.Profile
	}
	return detail, nil
}

func dshSheetReady(raw course.Course) []string {
	out := make([]string, 0)
	seen := map[string]bool{}
	for _, sheet := range raw.Sheets {
		key := sheet.UnitID
		for i, unit := range raw.Units {
			if unit.ID == sheet.UnitID {
				key = dshUnitKey(raw, unit, i)
				break
			}
		}
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

func dshCardsReady(raw course.Course, cards []flashcard.Card, now time.Time) map[string]any {
	units := map[string]any{}
	totalDue := 0
	totalReview := 0
	old := 0
	known := map[string]bool{}
	for i, unit := range raw.Units {
		known[unit.ID] = true
		_ = i
	}
	for _, card := range cards {
		if card.CourseID != raw.ID {
			continue
		}
		unitKey := ""
		if card.LessonID != "" {
			if known[card.LessonID] {
				unitKey = dshUnitDSHID(raw.ID, card.LessonID)
			} else {
				for _, unit := range raw.Units {
					for _, lecture := range unit.Lectures {
						for _, entry := range lecture.Lessons {
							if entry.ID == card.LessonID || entry.LessonID == card.LessonID {
								unitKey = dshUnitKey(raw, unit, 0)
							}
						}
					}
				}
			}
		}
		if unitKey == "" {
			if len(raw.Units) == 1 {
				unitKey = dshUnitKey(raw, raw.Units[0], 0)
			} else {
				old++
			}
		}
		if unitKey == "" {
			continue
		}
		row, _ := units[unitKey].(map[string]any)
		if row == nil {
			row = map[string]any{"total": 0, "due": 0, "fresh": 0}
			units[unitKey] = row
		}
		row["total"] = dshInt(row, "total") + 1
		if card.DueAt.IsZero() || card.DueAt.Before(now) || card.DueAt.Equal(now) {
			row["due"] = dshInt(row, "due") + 1
			totalDue++
		}
		if card.Reps == 0 {
			row["fresh"] = dshInt(row, "fresh") + 1
		}
		if card.Reps > 0 {
			totalReview++
		}
	}
	return map[string]any{"units": units, "old": old, "review": totalDue, "decks": len(units) > 0 || old > 0}
}

func dshMapMistakes(rows []storage.Mistake, raw course.Course, lessons []storage.LessonSummary) []any {
	out := make([]any, 0, len(rows))
	lessonToOutline := map[string]string{}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				if entry.LessonID != "" {
					lessonToOutline[entry.LessonID] = dshOutlineID(raw.ID, entry.ID)
				}
			}
		}
	}
	for _, row := range rows {
		lessonID := lessonToOutline[row.LessonID]
		if lessonID == "" {
			lessonID = dshID("lesson", row.LessonID)
		}
		item := map[string]any{
			"key": row.LessonID + ":" + row.CheckID, "sig": row.CheckID, "source": map[string]any{"kind": "check", "courseId": dshID("course", raw.ID), "lessonId": lessonID},
			"lessonId": lessonID, "kind": "check", "prompt": row.Prompt, "figure": false, "answer": "",
			"wrong": row.WrongCount, "lastWrongAt": row.LastWrongAt, "dueAt": row.DueAt,
			"resolvedAt": row.ResolvedAt,
		}
		out = append(out, item)
	}
	return out
}

func (s *Service) dshProposal(ctx context.Context, raw course.Course) any {
	proposalRaw, found, err := s.store.GetBlueprintProposal(ctx, raw.ID)
	if err != nil || !found {
		return nil
	}
	proposalRaw.ID = raw.ID
	mapped, err := s.dshMapCourse(ctx, proposalRaw)
	if err != nil {
		return nil
	}
	courseMap := mapped["course"].(map[string]any)
	state, _ := s.getDSHState(ctx)
	instruction := "调整课程蓝图"
	if state != nil && strings.TrimSpace(state.ProposalNotes[raw.ID]) != "" {
		instruction = state.ProposalNotes[raw.ID]
	}
	if raw.Status == "skeleton" {
		// A pending skeleton revision is always shown as a skeleton preview,
		// even after the proposal's blueprint units replace the current plan.
		assumed := dshAssumed(ctx, s, raw.ID)
		if state != nil && state.ProposalMeta != nil && state.ProposalMeta[raw.ID] != nil {
			if row := state.ProposalMeta[raw.ID]["assumed"]; row != nil {
				if items, ok := row["items"].([]any); ok {
					assumed = items
				}
			}
		}
		units := dshSkeletonUnits(proposalRaw, s)
		if state != nil && state.ProposalMeta != nil && state.ProposalMeta[raw.ID] != nil {
			if row := state.ProposalMeta[raw.ID]["units"]; row != nil {
				if items, ok := row["items"].([]any); ok && len(items) > 0 {
					for i, item := range items {
						if meta := dshMap(item); meta != nil {
							if i < len(units) {
								if unit, ok := units[i].(map[string]any); ok {
									unit["id"] = dshString(meta, "id")
									if title := dshString(meta, "title"); title != "" {
										unit["title"] = title
									}
									if value, has := meta["summary"]; has {
										unit["summary"] = value
									}
									if value, has := meta["objectives"]; has {
										unit["objectives"] = value
									}
									if value, has := meta["points"]; has {
										unit["points"] = value
									}
									if value, has := meta["lessons"]; has {
										unit["lessons"] = value
									}
									if value, has := meta["sources"]; has {
										unit["sources"] = value
									}
								}
							} else {
								units = append(units, meta)
							}
						}
					}
				}
			}
		}
		skeleton := map[string]any{
			"title": proposalRaw.Title, "subtitle": proposalRaw.Subtitle, "emoji": proposalRaw.Emoji,
			"summary": proposalRaw.Summary, "level": proposalRaw.Level, "language": proposalRaw.Language,
			"assumed": assumed, "units": units, "projects": courseMap["projects"],
		}
		return map[string]any{"instruction": instruction, "skeleton": skeleton, "blueprint": courseMap}
	}
	proposal := map[string]any{
		"instruction": instruction,
		"blueprint":   courseMap,
	}
	return proposal
}

func (s *Service) dshCourseJobs(ctx context.Context, courseID string) map[string]any {
	out := map[string]any{"questions": nil, "blueprint": nil, "confirm": nil}
	jobs, err := s.store.ListJobs(ctx, courseID, 50)
	if err != nil {
		return out
	}
	for _, job := range jobs {
		if dshJobStatus(job.Status) != "running" {
			continue
		}
		switch job.Kind {
		case "questions":
			out["questions"] = dshJobFromGo(job)
		case "blueprint":
			out["blueprint"] = dshJobFromGo(job)
		case "confirm", "expand", "skeleton":
			out["confirm"] = dshJobFromGo(job)
		}
	}
	return out
}

func dshAssumed(ctx context.Context, s *Service, courseID string) []any {
	state, err := s.getDSHState(ctx)
	if err != nil || state == nil {
		return []any{}
	}
	out := make([]any, 0)
	for _, item := range state.Assumed[courseID] {
		out = append(out, item)
	}
	return out
}

func dshSkeletonUnits(raw course.Course, s *Service) []any {
	out := make([]any, 0, len(raw.Skeleton))
	for _, planned := range raw.Skeleton {
		out = append(out, map[string]any{
			"id": dshUnitDSHID(raw.ID, planned.ID), "title": planned.Title, "summary": planned.Summary,
			"objectives": append([]string{}, planned.Objectives...), "points": append([]string{}, planned.Points...),
			"lessons": planned.Lessons,
		})
	}
	return out
}

// dshJobOrCompleted converts a plugin job response to the DSH {job} shape, or
// wraps a synchronous response as an already finished job.
func (s *Service) dshJobOrCompleted(ctx context.Context, response map[string]any, kind string, transform func(any) any) (any, error) {
	if dshMap(response["job"]) != nil {
		return s.dshJobResponse(ctx, response, transform)
	}
	var result any = response
	if transform != nil {
		result = transform(response)
	}
	return s.dshCompletedJob(ctx, kind, result), nil
}

func dshCleanID(prefix, raw string) string {
	raw = strings.TrimSpace(raw)
	if dshAllowedID.MatchString(raw) {
		return raw
	}
	if raw != "" && strings.HasPrefix(raw, prefix+"_") {
		rest := raw[len(prefix)+1:]
		if isLowerAlnum(rest) && len(rest) >= 6 && len(rest) <= 40 {
			return raw
		}
	}
	return ""
}

func dshNewCompatID(s *Service, prefix string) string {
	id, _ := s.newID(prefix)
	return dshID("folder", id)
}

func dshIntList(value any) []string {
	return dshStrings(value)
}

func dshCleanFolderName(raw string) string {
	name := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	runes := []rune(name)
	if len(runes) > 60 {
		name = string(runes[:60])
	}
	return name
}

func (s *Service) mustCourse(ctx context.Context, courseID string) (course.Course, error) {
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return course.Course{}, err
	}
	return s.store.GetCourse(ctx, goID)
}

func (s *Service) mustCourseFromResult(ctx context.Context, response map[string]any, fallback course.Course) course.Course {
	if view := dshMap(response["course"]); view != nil {
		if id := dshString(view, "id"); id != "" {
			if goID, err := s.resolveCourseID(ctx, id); err == nil {
				if raw, err := s.store.GetCourse(ctx, goID); err == nil {
					return raw
				}
			}
		}
	}
	return fallback
}

func dshCourseStateID(courseID string) string { return dshID("course", courseID) }

func dshMapCourseSkeleton(raw course.Course, s *Service, ctx context.Context) map[string]any {
	units := make([]any, 0, len(raw.Skeleton))
	for _, planned := range raw.Skeleton {
		units = append(units, map[string]any{
			"id": dshUnitDSHID(raw.ID, planned.ID), "title": planned.Title, "summary": planned.Summary,
			"objectives": append([]string{}, planned.Objectives...), "points": append([]string{}, planned.Points...),
			"lessons": planned.Lessons,
		})
	}
	return map[string]any{
		"title": raw.Title, "subtitle": raw.Subtitle, "emoji": raw.Emoji, "summary": raw.Summary,
		"level": raw.Level, "language": raw.Language, "units": units,
		"assumed": dshAssumed(ctx, s, raw.ID),
	}
}
