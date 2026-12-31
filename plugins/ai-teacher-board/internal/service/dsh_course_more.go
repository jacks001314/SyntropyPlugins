package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
)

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
	updated := existing
	if updated.Status != "ready" {
		updated.Status = "ready"
	}
	if _, err := s.callTeacher(ctx, "teacher.course_update", map[string]any{"course": updated}); err != nil {
		return nil, err
	}
	return s.dshCompletedJob(ctx, "confirm", map[string]any{"courseId": dshID("course", goID)}), nil
}

func (s *Service) dshCourseRevise(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	instruction := strings.TrimSpace(dshString(payload, "instruction"))
	if instruction == "" {
		return nil, dshErr("invalid", "请填写修改意见")
	}
	response, err := s.callTeacher(ctx, "teacher.blueprint_revise", map[string]any{"courseId": goID, "instruction": instruction})
	if err != nil {
		return nil, err
	}
	return s.dshJobResponse(ctx, response, func(any) any {
		return map[string]any{"courseId": dshID("course", goID)}
	})
}

func (s *Service) dshCourseProposalApply(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	if _, err := s.callTeacher(ctx, "teacher.blueprint_apply", map[string]any{"courseId": goID}); err != nil {
		return nil, err
	}
	_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
		delete(state.ProposalNotes, goID)
		delete(state.ProposalMeta, goID)
	})
	return map[string]any{"ok": true}, nil
}

func (s *Service) dshCourseProposalDiscard(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteBlueprintProposal(ctx, goID); err != nil {
		return nil, err
	}
	_, _ = s.updateDSHState(ctx, func(state *dshCompatState) {
		delete(state.ProposalNotes, goID)
		delete(state.ProposalMeta, goID)
	})
	return map[string]any{"ok": true}, nil
}

func (s *Service) dshCourseExpand(ctx context.Context, payload map[string]any) (any, error) {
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
	if len(existing.Skeleton) == 0 || len(existing.Units) >= len(existing.Skeleton) {
		return s.dshCompletedJob(ctx, "expand", map[string]any{
			"courseId": dshID("course", goID), "complete": true, "remaining": 0,
		}), nil
	}
	response, err := s.callTeacher(ctx, "teacher.craft_expand", map[string]any{
		"courseId": goID, "unitIndex": len(existing.Units),
	})
	if err != nil {
		return nil, err
	}
	transform := func(any) any {
		return map[string]any{"courseId": dshID("course", goID)}
	}
	if dshMap(response["job"]) != nil {
		return s.dshJobResponse(ctx, response, transform)
	}
	return s.dshCompletedJob(ctx, "expand", transform(response)), nil
}

func (s *Service) dshCourseAddMaterials(ctx context.Context, payload map[string]any) (any, error) {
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
	updated := existing
	seen := map[string]bool{}
	for _, material := range updated.Materials {
		seen[material.ID] = true
	}
	for _, value := range dshStrings(payload["materialIds"]) {
		materialID, resolveErr := s.resolveMaterialID(ctx, value)
		if resolveErr != nil || seen[materialID] {
			continue
		}
		record, getErr := s.store.GetMaterial(ctx, materialID)
		if getErr != nil {
			continue
		}
		seen[materialID] = true
		updated.Materials = append(updated.Materials, course.Material{
			ID: record.ID, Title: record.Title, Kind: record.Kind, Reference: record.Source,
			Summary: record.Summary, Pages: record.Pages,
		})
		if len(updated.Materials) >= 30 {
			break
		}
	}
	if _, err := s.callTeacher(ctx, "teacher.course_update", map[string]any{"course": updated}); err != nil {
		return nil, err
	}
	return s.dshCompletedJob(ctx, "revise", map[string]any{"courseId": dshID("course", goID)}), nil
}

func (s *Service) dshCourseSkeletonSave(ctx context.Context, payload map[string]any) (any, error) {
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
	skeleton := dshMap(payload["skeleton"])
	if skeleton == nil {
		skeleton = dshMap(payload["blueprint"])
	}
	if skeleton == nil {
		return nil, dshErr("invalid", "缺少课程骨架")
	}
	updated := existing
	if value, ok := skeleton["title"].(string); ok && strings.TrimSpace(value) != "" {
		updated.Title = strings.TrimSpace(value)
	}
	if value, ok := skeleton["subtitle"].(string); ok {
		updated.Subtitle = value
	}
	if value, ok := skeleton["emoji"].(string); ok {
		updated.Emoji = value
	}
	if value, ok := skeleton["summary"].(string); ok {
		updated.Summary = value
	}
	if value, ok := skeleton["level"].(string); ok {
		updated.Level = value
	}
	units := dshSlice(skeleton["units"])
	planned := make([]course.SkeletonUnit, 0, len(units))
	for i, unitValue := range units {
		unitMap := dshMap(unitValue)
		id := dshString(unitMap, "id")
		oldID := ""
		for _, candidate := range existing.Skeleton {
			if dshID("unit", candidate.ID) == id || candidate.ID == id {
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
			Objectives: dshStrings(unitMap["objectives"]), Points: dshStrings(unitMap["points"]), Lessons: lessonCount,
		})
	}
	updated.Skeleton = planned
	if projects := dshSlice(skeleton["projects"]); len(projects) > 0 {
		updated.Projects = dshProjectsToGo(projects, &updated)
	}
	if err := updated.Normalize(); err != nil {
		return nil, dshErr("invalid", err.Error())
	}
	if _, err := s.store.UpdateCourse(ctx, updated, s.now()); err != nil {
		return nil, err
	}
	assumed := dshSlice(skeleton["assumed"])
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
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

func (s *Service) dshCourseTOC(ctx context.Context, payload map[string]any) (any, error) {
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
	materials := make([]any, 0)
	for _, material := range raw.Materials {
		record, getErr := s.store.GetMaterial(ctx, material.ID)
		if getErr != nil {
			continue
		}
		materials = append(materials, map[string]any{
			"id": dshID("material", record.ID), "title": record.Title, "kind": record.Kind,
			"outline": dshMaterialOutline(record.Content),
		})
	}
	return map[string]any{"materials": materials}, nil
}

// dshMaterialChunks splits a plain-text material into paragraph-sized
// chunks, mirroring the page-order chunks the DSH reader produces from PDFs.
// Each chunk is one paragraph or block of up to 1200 runes.
func dshMaterialChunks(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	out := make([]string, 0)
	var current strings.Builder
	flush := func() {
		text := strings.TrimSpace(current.String())
		current.Reset()
		if text == "" {
			return
		}
		runes := []rune(text)
		for len(runes) > 1200 {
			out = append(out, strings.TrimSpace(string(runes[:1200])))
			runes = runes[1200:]
		}
		if trimmed := strings.TrimSpace(string(runes)); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flush()
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			flush()
			current.WriteString(trimmed)
			continue
		}
		if current.Len() > 0 {
			current.WriteString("\n")
		}
		current.WriteString(trimmed)
	}
	flush()
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

// dshMaterialOutlineEntries builds a table of contents from markdown-style
// headings in a text material. Entries carry chunk ranges (first/last) so
// the ported frontend can compare a lesson's sources with the material and
// show coverage gaps, and so teacher prompts can bind a lesson to pages.
func dshMaterialOutlineEntries(content string) []any {
	chunks := dshMaterialChunks(content)
	// Track which chunk each heading starts on.
	type heading struct {
		title string
		level int
		first int
	}
	headings := make([]heading, 0)
	chunkIndex := 1
	lineInChunk := 0
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if lineInChunk > 0 {
				chunkIndex++
				lineInChunk = 0
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			level := 0
			for level < len(trimmed) && trimmed[level] == '#' {
				level++
			}
			title := strings.TrimSpace(trimmed[level:])
			if title != "" {
				headings = append(headings, heading{title: title, level: max(1, min(level, 3)), first: chunkIndex})
			}
		}
		lineInChunk++
		if len([]rune(trimmed)) > 1200 {
			extra := (len([]rune(trimmed)) - 1) / 1200
			chunkIndex += extra
			lineInChunk = 0
		}
	}
	total := len(chunks)
	entries := make([]heading, 0, len(headings))
	seen := map[string]bool{}
	for _, item := range headings {
		key := fmt.Sprintf("%s@%d", item.title, item.first)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, item)
	}
	out := make([]any, 0, len(entries))
	for i, item := range entries {
		last := total
		for j := i + 1; j < len(entries); j++ {
			if entries[j].level <= item.level {
				last = entries[j].first - 1
				break
			}
		}
		if last < item.first {
			last = item.first
		}
		out = append(out, map[string]any{
			"id": fmt.Sprintf("sec%d", i+1), "title": item.title, "level": item.level,
			"first": item.first, "last": last,
		})
	}
	return out
}

func dshMaterialOutline(content string) map[string]any {
	return map[string]any{
		"entries": dshMaterialOutlineEntries(content),
		"chunks":  dshMaterialChunks(content),
	}
}

func (s *Service) dshCourseTOCSkip(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	skipped := dshStrings(payload["skipped"])
	sections := dshSlice(payload["sections"])
	var out []any
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.TOCSkips == nil {
			state.TOCSkips = map[string][]any{}
		}
		existing := state.TOCSkips[goID]
		skipSet := map[string]bool{}
		for _, entry := range skipped {
			skipSet[entry] = true
		}
		if len(skipSet) == 0 && len(sections) > 0 {
			for _, section := range sections {
				sectionMap := dshMap(section)
				id := dshString(sectionMap, "id")
				if id != "" && dshBool(sectionMap, "skipped") {
					skipSet[id] = true
				}
			}
		}
		merged := map[string]any{}
		order := make([]string, 0)
		for _, entry := range existing {
			entryMap := dshMap(entry)
			id := dshString(entryMap, "id")
			if id == "" {
				continue
			}
			if skipSet[id] {
				// Dropped from the skip list: this section goes back into the outline.
				continue
			}
			merged[id] = entryMap
			order = append(order, id)
		}
		for _, section := range sections {
			sectionMap := dshMap(section)
			id := dshString(sectionMap, "id")
			if id == "" || !skipSet[id] {
				continue
			}
			if _, seen := merged[id]; !seen {
				order = append(order, id)
			}
			merged[id] = sectionMap
		}
		for id := range skipSet {
			if _, seen := merged[id]; !seen {
				order = append(order, id)
				merged[id] = map[string]any{"id": id, "skipped": true}
			}
		}
		out = make([]any, 0, len(order))
		for _, id := range order {
			if row, ok := merged[id]; ok {
				out = append(out, row)
			}
		}
		state.TOCSkips[goID] = out
	}); err != nil {
		return nil, err
	}
	if out == nil {
		out = []any{}
	}
	return map[string]any{"tocSkips": out}, nil
}

func (s *Service) dshCourseUpdate(ctx context.Context, payload map[string]any) (any, error) {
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
	updated := existing
	needUpdate := false
	if title := strings.TrimSpace(dshString(payload, "title")); title != "" && title != updated.Title {
		updated.Title = title
		needUpdate = true
	}
	if settings := dshMap(payload["settings"]); settings != nil {
		if value := dshString(settings, "timeline"); value != "" {
			updated.Settings.Timeline = value
			needUpdate = true
		}
		if value := dshString(settings, "size"); value != "" {
			updated.Settings.Size = value
			needUpdate = true
		}
		if value := dshInt(settings, "weeklyMinutes"); value > 0 {
			updated.Settings.WeeklyMinutes = value
			needUpdate = true
		}
		if value := dshString(settings, "deadline"); value != "" {
			updated.Settings.Deadline = value
			needUpdate = true
		}
		if days := dshSlice(settings["studyDays"]); len(days) > 0 {
			out := make([]int, 0, len(days))
			for _, day := range days {
				switch v := day.(type) {
				case float64:
					out = append(out, int(v))
				case int:
					out = append(out, v)
				}
			}
			if len(out) > 0 {
				updated.Settings.StudyDays = out
				needUpdate = true
			}
		}
	}
	if needUpdate {
		if _, err := s.callTeacher(ctx, "teacher.course_update", map[string]any{"course": updated}); err != nil {
			return nil, err
		}
	}
	if _, ok := payload["archived"].(bool); ok {
		archived := dshBool(payload, "archived")
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			if state.CourseMeta == nil {
				state.CourseMeta = map[string]map[string]any{}
			}
			row := state.CourseMeta[goID]
			if row == nil {
				row = map[string]any{}
			}
			row["archived"] = archived
			state.CourseMeta[goID] = row
		}); err != nil {
			return nil, err
		}
	}
	raw, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return nil, err
	}
	return dshMapCourseSummary(ctx, raw, s), nil
}

func (s *Service) dshCourseRemove(ctx context.Context, payload map[string]any) (any, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return nil, err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.HiddenCourses == nil {
			state.HiddenCourses = map[string]bool{}
		}
		state.HiddenCourses[goID] = true
	}); err != nil {
		return nil, err
	}
	return map[string]any{"removed": dshID("course", goID)}, nil
}

func (s *Service) dshCourseExport(ctx context.Context, payload map[string]any) (any, error) {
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
	mapped, err := s.dshMapCourse(ctx, raw)
	if err != nil {
		return nil, err
	}
	courseMap := mapped["course"].(map[string]any)
	pack := map[string]any{
		"format": "aha-tutor.coursepack", "version": 1,
		"course": map[string]any{
			"title": raw.Title, "subtitle": raw.Subtitle, "emoji": raw.Emoji, "summary": raw.Summary,
			"goal": raw.Goal, "level": raw.Level, "language": raw.Language, "scope": dshCourseScope(raw),
			"units": dshSlice(courseMap["units"]), "projects": dshSlice(courseMap["projects"]),
		},
		"boards": map[string]any{}, "practice": map[string]any{}, "sheets": map[string]any{},
		"cards": []any{}, "unitCards": map[string]any{},
	}
	boards := map[string]any{}
	for ui := range raw.Units {
		for li := range raw.Units[ui].Lectures {
			for _, entry := range raw.Units[ui].Lectures[li].Lessons {
				if entry.LessonID == "" {
					continue
				}
				lessonKey := dshID("outline", entry.ID)
				value, getErr := s.store.GetLesson(ctx, entry.LessonID)
				if getErr != nil {
					continue
				}
				board, _ := dshMapBoard(value)
				boards[lessonKey] = map[string]any{"title": value.Title, "lessonId": lessonKey, "steps": board["steps"]}
			}
		}
	}
	pack["boards"] = boards
	practiceSets := map[string]any{}
	if sets, listErr := s.store.ListPracticeSets(ctx); listErr == nil {
		for _, set := range sets {
			if set.CourseID != raw.ID || len(set.Items) == 0 {
				continue
			}
			key := dshID("outline", set.LessonID)
			practiceSets[key] = map[string]any{"lessonId": key, "items": dshMapPracticeSet(set)["items"]}
		}
	}
	pack["practice"] = practiceSets
	encoded, err := json.Marshal(pack)
	if err != nil {
		return nil, err
	}
	name := dshSafeFileName(firstNonEmpty(raw.Title, "course"))
	return map[string]any{"fileName": name + ".aha-course.json", "json": string(encoded)}, nil
}

func dshSafeFileName(title string) string {
	replacer := strings.NewReplacer("/", " ", "\\", " ", ":", " ", "*", " ", "?", " ", "\"", " ", "<", " ", ">", " ", "|", " ")
	name := strings.Join(strings.Fields(replacer.Replace(title)), " ")
	runes := []rune(name)
	if len(runes) > 60 {
		name = string(runes[:60])
	}
	if strings.TrimSpace(name) == "" {
		return "course"
	}
	return name
}

func (s *Service) dshCourseImport(ctx context.Context, payload map[string]any) (any, error) {
	text := strings.TrimSpace(dshString(payload, "json"))
	if text == "" {
		return nil, dshErr("invalid", "缺少课程包内容")
	}
	response, err := s.callTeacher(ctx, "teacher.course_import", map[string]any{"json": text})
	if err != nil {
		return nil, err
	}
	view := dshMap(response["course"])
	goID := dshString(view, "id")
	if goID == "" {
		return nil, dshErr("failed", "导入后未返回课程")
	}
	raw, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return nil, err
	}
	return dshMapCourseSummary(ctx, raw, s), nil
}

// ── lesson crafting helpers (rework / bridge / toc) ───────────────────────

func (s *Service) dshCourseCraftEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "course/rework-lesson":
		return s.dshCourseReworkLesson(ctx, payload)
	case "course/bridge-lesson":
		return s.dshCourseBridgeLesson(ctx, payload)
	case "course/toc-lesson":
		return s.dshCourseTOCLesson(ctx, payload)
	case "course/toc-fill":
		return s.dshCourseTOCFill(ctx, payload)
	}
	return nil, dshUnsupported(endpoint)
}

func (s *Service) dshRequireReadyCourse(ctx context.Context, payload map[string]any) (course.Course, string, error) {
	courseID, err := dshRequireID(payload, "courseId", "课程")
	if err != nil {
		return course.Course{}, "", err
	}
	goID, err := s.resolveCourseID(ctx, courseID)
	if err != nil {
		return course.Course{}, "", err
	}
	raw, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return course.Course{}, "", err
	}
	return raw, goID, nil
}

func (s *Service) dshCourseReworkLesson(ctx context.Context, payload map[string]any) (any, error) {
	raw, _, err := s.dshRequireReadyCourse(ctx, payload)
	if err != nil {
		return nil, err
	}
	lesson := dshMap(payload["lesson"])
	if lesson == nil {
		return nil, dshErr("invalid", "缺少要改写的讲次")
	}
	mode := strings.ToLower(strings.TrimSpace(dshString(payload, "mode")))
	if mode == "" {
		mode = "split"
	}
	if mode != "split" && mode != "deepen" {
		return nil, dshErr("invalid", "不支持的讲次改写方式："+mode)
	}
	title := dshString(lesson, "title")
	summary := dshString(lesson, "summary")
	unitTitle := dshString(payload, "unitTitle")
	lectureTitle := dshString(payload, "lectureTitle")
	if title == "" {
		return nil, dshErr("invalid", "缺少讲次标题")
	}
	systemPrompt := "你是一位课程设计老师。请根据学习者课程目标，把一讲大纲改写成更合适的讲次。只返回合法 JSON，不要 Markdown 代码围栏、注释或前后说明。"
	userPrompt := fmt.Sprintf("课程《%s》的目标：%s\n单元：%s；章节：%s\n原讲次：%s\n原摘要：%s\n要求：%s\n返回结构：{\"lessons\":[{\"title\":\"...\",\"summary\":\"...\",\"objectives\":[\"...\"],\"concepts\":[\"...\"],\"estMinutes\":18,\"depth\":\"intuition\"}]}\n",
		raw.Title, raw.Goal, unitTitle, lectureTitle, title, summary,
		map[string]string{"split": "拆成 2–4 讲，覆盖原讲全部要点且顺序自然。", "deepen": "把这一讲讲得更深，保留原主题并补充推导或应用。"}[mode])
	result, err := s.generateJSON(ctx, "blueprint", raw, systemPrompt+"\n"+userPrompt, 4000, func(parsed json.RawMessage) error {
		var wire struct {
			Lessons []struct {
				Title            string             `json:"title"`
				Summary          string             `json:"summary"`
				Objectives       []string           `json:"objectives"`
				Concepts         []blueprintConcept `json:"concepts"`
				EstimatedMinutes int                `json:"estMinutes"`
				EstimatedMin     int                `json:"estimatedMinutes"`
				Depth            string             `json:"depth"`
			} `json:"lessons"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		if len(wire.Lessons) == 0 {
			return fmt.Errorf("模型没有返回改写后的讲次")
		}
		return nil
	})
	if err != nil {
		return map[string]any{"lessons": []any{}}, nil
	}
	var wire struct {
		Lessons []struct {
			Title            string             `json:"title"`
			Summary          string             `json:"summary"`
			Objectives       []string           `json:"objectives"`
			Concepts         []blueprintConcept `json:"concepts"`
			EstimatedMinutes int                `json:"estMinutes"`
			EstimatedMin     int                `json:"estimatedMinutes"`
			Depth            string             `json:"depth"`
		} `json:"lessons"`
	}
	if err := json.Unmarshal(result, &wire); err != nil {
		return map[string]any{"lessons": []any{}}, nil
	}
	lessons := make([]any, 0, len(wire.Lessons))
	for i, item := range wire.Lessons {
		concepts := make([]any, 0, len(item.Concepts))
		for j, concept := range item.Concepts {
			label := strings.TrimSpace(concept.String())
			if label == "" {
				continue
			}
			concepts = append(concepts, map[string]any{"id": fmt.Sprintf("cpt-%03d", i*10+j+1), "name": label})
		}
		minutes := item.EstimatedMinutes
		if minutes <= 0 {
			minutes = item.EstimatedMin
		}
		if minutes <= 0 {
			minutes = 15
		}
		lessons = append(lessons, map[string]any{
			"id": fmt.Sprintf("ol-%d", i+1), "title": firstNonEmpty(item.Title, title),
			"summary": item.Summary, "objectives": item.Objectives, "concepts": concepts,
			"estMinutes": minutes, "depth": item.Depth, "kind": "lesson",
		})
	}
	return map[string]any{"lessons": lessons}, nil
}

func (s *Service) dshCourseBridgeLesson(ctx context.Context, payload map[string]any) (any, error) {
	raw, goID, err := s.dshRequireReadyCourse(ctx, payload)
	if err != nil {
		return nil, err
	}
	lessonID := strings.TrimSpace(dshString(payload, "lessonId"))
	idea := strings.TrimSpace(dshString(payload, "idea"))
	if lessonID == "" || idea == "" {
		return nil, dshErr("invalid", "缺少补讲目标或先修知识点")
	}
	rawUnits, ui, li, oi, err := s.resolveLessonRow(ctx, goID, lessonID)
	if err != nil {
		return nil, err
	}
	_ = rawUnits
	_ = ui
	_ = li
	_ = oi
	systemPrompt := "你是一位课程设计老师。学习者在一讲之前缺一个先修知识点，请补一讲短课，先讲清该知识点再衔接原讲。只返回合法 JSON，不要 Markdown 代码围栏、注释或前后说明。"
	userPrompt := fmt.Sprintf("课程《%s》目标：%s\n要补的先修知识点：%s\n返回结构：{\"title\":\"...\",\"summary\":\"...\",\"objectives\":[\"...\"],\"concepts\":[\"...\"],\"estMinutes\":15,\"depth\":\"intuition\"}\n", raw.Title, raw.Goal, idea)
	result, err := s.generateJSON(ctx, "blueprint", raw, systemPrompt+"\n"+userPrompt, 3000, func(parsed json.RawMessage) error {
		var wire struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		if strings.TrimSpace(wire.Title) == "" {
			return fmt.Errorf("模型没有返回补讲标题")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var wire struct {
		Title      string             `json:"title"`
		Summary    string             `json:"summary"`
		Objectives []string           `json:"objectives"`
		Concepts   []blueprintConcept `json:"concepts"`
		EstMinutes int                `json:"estMinutes"`
		Depth      string             `json:"depth"`
	}
	if err := json.Unmarshal(result, &wire); err != nil {
		return nil, err
	}
	concepts := make([]any, 0, len(wire.Concepts))
	for i, concept := range wire.Concepts {
		if label := strings.TrimSpace(concept.String()); label != "" {
			concepts = append(concepts, map[string]any{"id": fmt.Sprintf("cpt-%03d", i+1), "name": label})
		}
	}
	minutes := wire.EstMinutes
	if minutes <= 0 {
		minutes = 15
	}
	return map[string]any{"lesson": map[string]any{
		"id": "ol-bridge", "title": wire.Title, "summary": wire.Summary, "objectives": wire.Objectives,
		"concepts": concepts, "estMinutes": minutes, "depth": wire.Depth, "kind": "lesson",
	}}, nil
}

// dshFindMaterialOutline returns the material id, outline and text chunks for
// a material referenced by a DSH material id.
func (s *Service) dshFindMaterialOutline(ctx context.Context, payload map[string]any) (string, storage.MaterialRecord, map[string]any, error) {
	value := strings.TrimSpace(dshString(payload, "materialId"))
	if value == "" {
		return "", storage.MaterialRecord{}, nil, dshErr("invalid", "缺少资料 materialId")
	}
	goID, err := s.resolveMaterialID(ctx, value)
	if err != nil {
		return "", storage.MaterialRecord{}, nil, err
	}
	record, err := s.store.GetMaterial(ctx, goID)
	if err != nil {
		return "", storage.MaterialRecord{}, nil, err
	}
	return value, record, dshMaterialOutline(record.Content), nil
}

func dshOutlineEntryAt(outline map[string]any, n int) map[string]any {
	entries := dshSlice(outline["entries"])
	if n < 1 || n > len(entries) {
		return nil
	}
	return dshMap(entries[n-1])
}

// dshCourseTOCLesson writes one outline lesson for a section of a course
// material. It is returned as an unsaved edit for the outline editor.
func (s *Service) dshCourseTOCLesson(ctx context.Context, payload map[string]any) (any, error) {
	raw, _, err := s.dshRequireReadyCourse(ctx, payload)
	if err != nil {
		return nil, err
	}
	_, record, outline, err := s.dshFindMaterialOutline(ctx, payload)
	if err != nil {
		return nil, err
	}
	n := dshInt(payload, "n")
	entry := dshOutlineEntryAt(outline, n)
	if entry == nil {
		return nil, dshErr("invalid", "找不到要补讲的教材小节")
	}
	title := dshString(entry, "title")
	chunks := dshSlice(outline["chunks"])
	first := dshInt(entry, "first")
	last := dshInt(entry, "last")
	passage := ""
	if first >= 1 && last >= first {
		parts := make([]string, 0, last-first+1)
		for i := first - 1; i < last && i < len(chunks); i++ {
			parts = append(parts, fmt.Sprint(chunks[i]))
		}
		passage = strings.Join(parts, "\n\n")
	}
	systemPrompt := "你是一位会写讲次大纲的课程设计老师。请根据教材小节内容，把这一节写成一讲课程大纲（只要标题、摘要、目标、知识点和预计分钟数，不写板书）。只返回合法 JSON，不要 Markdown 代码围栏、注释或前后说明。"
	userPrompt := fmt.Sprintf("课程《%s》目标：%s\n教材：《%s》\n小节：%s\n原文：%s\n返回结构：{\"title\":\"...\",\"summary\":\"...\",\"objectives\":[\"...\"],\"concepts\":[\"...\"],\"estMinutes\":18,\"depth\":\"intuition\"}\n", raw.Title, raw.Goal, record.Title, title, bounded(passage, 6000))
	result, err := s.generateJSON(ctx, "blueprint", raw, systemPrompt+"\n"+userPrompt, 2500, func(parsed json.RawMessage) error {
		var wire struct {
			Title string `json:"title"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		if strings.TrimSpace(wire.Title) == "" {
			return fmt.Errorf("模型没有返回讲次标题")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var wire struct {
		Title      string             `json:"title"`
		Summary    string             `json:"summary"`
		Objectives []string           `json:"objectives"`
		Concepts   []blueprintConcept `json:"concepts"`
		EstMinutes int                `json:"estMinutes"`
		Depth      string             `json:"depth"`
	}
	if err := json.Unmarshal(result, &wire); err != nil {
		return nil, err
	}
	concepts := make([]any, 0, len(wire.Concepts))
	for i, concept := range wire.Concepts {
		if label := strings.TrimSpace(concept.String()); label != "" {
			concepts = append(concepts, map[string]any{"id": fmt.Sprintf("cpt-%03d", i+1), "name": label})
		}
	}
	minutes := wire.EstMinutes
	if minutes <= 0 {
		minutes = 18
	}
	sources := []any{map[string]any{
		"materialId": dshID("material", record.ID), "first": first, "last": last, "title": title,
	}}
	return map[string]any{"lesson": map[string]any{
		"id": fmt.Sprintf("ol-toc-%d", n), "title": firstNonEmpty(wire.Title, title), "summary": wire.Summary,
		"objectives": wire.Objectives, "concepts": concepts, "estMinutes": minutes, "depth": wire.Depth,
		"kind": "lesson", "sources": sources,
	}}, nil
}

// dshCourseTOCFill writes missing textbook sections into the outline. It
// appends generated lessons to the unit whose material they come from (or
// the last unit), saves the course, and returns a completed job.
func (s *Service) dshCourseTOCFill(ctx context.Context, payload map[string]any) (any, error) {
	raw, goID, err := s.dshRequireReadyCourse(ctx, payload)
	if err != nil {
		return nil, err
	}
	sections := dshSlice(payload["sections"])
	if len(sections) == 0 {
		sections = dshSlice(payload["items"])
	}
	if len(sections) == 0 {
		return nil, dshErr("invalid", "缺少要补全的教材小节")
	}
	type sectionRef struct {
		materialID string
		n          int
	}
	refs := make([]sectionRef, 0, len(sections))
	materials := map[string]storage.MaterialRecord{}
	outlines := map[string]map[string]any{}
	for _, value := range sections {
		item := dshMap(value)
		materialID := dshString(item, "materialId")
		n := dshInt(item, "n")
		if materialID == "" || n <= 0 {
			continue
		}
		if _, ok := outlines[materialID]; !ok {
			goMaterial, resolveErr := s.resolveMaterialID(ctx, materialID)
			if resolveErr != nil {
				continue
			}
			record, getErr := s.store.GetMaterial(ctx, goMaterial)
			if getErr != nil {
				continue
			}
			materials[materialID] = record
			outlines[materialID] = dshMaterialOutline(record.Content)
		}
		if dshOutlineEntryAt(outlines[materialID], n) != nil {
			refs = append(refs, sectionRef{materialID: materialID, n: n})
		}
	}
	if len(refs) == 0 {
		return nil, dshErr("invalid", "没有可补全的教材小节")
	}
	titles := make([]string, 0, len(refs))
	for _, ref := range refs {
		titles = append(titles, fmt.Sprintf("%d. %s", len(titles)+1, dshString(dshOutlineEntryAt(outlines[ref.materialID], ref.n), "title")))
	}
	systemPrompt := "你是一位课程设计老师。请按教材小节依次写出简短的讲次大纲，覆盖每节的核心内容。只返回合法 JSON，不要 Markdown 代码围栏、注释或前后说明。"
	userPrompt := fmt.Sprintf("课程《%s》目标：%s\n请为以下 %d 个小节各写一讲：\n%s\n返回结构：{\"lessons\":[{\"title\":\"...\",\"summary\":\"...\",\"objectives\":[\"...\"],\"concepts\":[\"...\"],\"estMinutes\":18}]}\n", raw.Title, raw.Goal, len(refs), strings.Join(titles, "\n"))
	generated := make([]map[string]any, 0, len(refs))
	result, genErr := s.generateJSON(ctx, "blueprint", raw, systemPrompt+"\n"+userPrompt, 2500+len(refs)*500, func(parsed json.RawMessage) error {
		var wire struct {
			Lessons []struct {
				Title      string             `json:"title"`
				Summary    string             `json:"summary"`
				Objectives []string           `json:"objectives"`
				Concepts   []blueprintConcept `json:"concepts"`
				EstMinutes int                `json:"estMinutes"`
			} `json:"lessons"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		if len(wire.Lessons) < len(refs) {
			return fmt.Errorf("模型只返回了 %d 讲，需要 %d 讲", len(wire.Lessons), len(refs))
		}
		return nil
	})
	if genErr == nil {
		var wire struct {
			Lessons []struct {
				Title      string             `json:"title"`
				Summary    string             `json:"summary"`
				Objectives []string           `json:"objectives"`
				Concepts   []blueprintConcept `json:"concepts"`
				EstMinutes int                `json:"estMinutes"`
			} `json:"lessons"`
		}
		if json.Unmarshal(result, &wire) == nil {
			for i, ref := range refs {
				entry := dshOutlineEntryAt(outlines[ref.materialID], ref.n)
				title := dshString(entry, "title")
				summary := ""
				objectives := []string{}
				concepts := []map[string]any{}
				minutes := 18
				if i < len(wire.Lessons) {
					item := wire.Lessons[i]
					title = firstNonEmpty(item.Title, title)
					summary = item.Summary
					objectives = item.Objectives
					for j, concept := range item.Concepts {
						if label := strings.TrimSpace(concept.String()); label != "" {
							concepts = append(concepts, map[string]any{"id": fmt.Sprintf("cpt-%03d", i*10+j+1), "name": label})
						}
					}
					if item.EstMinutes > 0 {
						minutes = item.EstMinutes
					}
				}
				generated = append(generated, map[string]any{
					"title": title, "summary": summary, "objectives": objectives, "concepts": concepts,
					"estMinutes": minutes,
					"sources": []any{map[string]any{
						"materialId": dshID("material", materials[ref.materialID].ID), "first": dshInt(entry, "first"),
						"last": dshInt(entry, "last"), "title": dshString(entry, "title"),
					}},
				})
			}
		}
	}
	if len(generated) == 0 {
		for _, ref := range refs {
			entry := dshOutlineEntryAt(outlines[ref.materialID], ref.n)
			generated = append(generated, map[string]any{
				"title": dshString(entry, "title"), "summary": "", "objectives": []string{}, "concepts": []any{}, "estMinutes": 18,
				"sources": []any{map[string]any{
					"materialId": dshID("material", materials[ref.materialID].ID), "first": dshInt(entry, "first"),
					"last": dshInt(entry, "last"), "title": dshString(entry, "title"),
				}},
			})
		}
	}
	updated := raw
	targetUnit := -1
	// Prefer the unit that already teaches from the first requested material.
	wantedMaterial := dshID("material", materials[refs[0].materialID].ID)
	state, _ := s.getDSHState(ctx)
	if state != nil && state.OutlineMeta != nil {
		for ui := range updated.Units {
			for li := range updated.Units[ui].Lectures {
				for _, entry := range updated.Units[ui].Lectures[li].Lessons {
					key := dshID("outline", entry.ID)
					for _, source := range dshSlice(state.OutlineMeta[goID][key]["sources"]) {
						if dshString(dshMap(source), "materialId") == wantedMaterial {
							targetUnit = ui
							break
						}
					}
					if targetUnit >= 0 {
						break
					}
				}
				if targetUnit >= 0 {
					break
				}
			}
			if targetUnit >= 0 {
				break
			}
		}
	}
	if targetUnit < 0 {
		targetUnit = len(updated.Units) - 1
	}
	if targetUnit < 0 {
		return nil, dshErr("invalid", "课程还没有可写入的单元大纲")
	}
	if len(updated.Units[targetUnit].Lectures) == 0 {
		updated.Units[targetUnit].Lectures = append(updated.Units[targetUnit].Lectures, course.Lecture{Title: "补充讲次"})
	}
	lectureIndex := len(updated.Units[targetUnit].Lectures) - 1
	baseID, _ := s.newID("ol")
	for i, item := range generated {
		entry := course.OutlineLesson{
			ID: fmt.Sprintf("%s-%d", baseID, i+1), Title: dshString(item, "title"),
			Summary: dshString(item, "summary"), Objectives: dshStrings(item["objectives"]),
			EstimatedMinutes: dshInt(item, "estMinutes"), Kind: "lesson",
		}
		if conc := dshSlice(item["concepts"]); len(conc) > 0 {
			for _, c := range conc {
				if cm := dshMap(c); cm != nil {
					entry.Concepts = append(entry.Concepts, course.Concept{ID: dshString(cm, "id"), Label: dshString(cm, "name")})
				}
			}
		}
		updated.Units[targetUnit].Lectures[lectureIndex].Lessons = append(updated.Units[targetUnit].Lectures[lectureIndex].Lessons, entry)
	}
	// Persist through the host teacher, and save the DSH source metadata
	// against the resulting outline ids.
	if _, err := s.callTeacher(ctx, "teacher.course_update", map[string]any{"course": updated}); err != nil {
		return nil, err
	}
	saved, err := s.store.GetCourse(ctx, goID)
	if err != nil {
		return nil, err
	}
	sourceByTitle := map[string]map[string]any{}
	for _, item := range generated {
		sourceByTitle[dshString(item, "title")] = item
	}
	_, stateErr := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.OutlineMeta == nil {
			state.OutlineMeta = map[string]map[string]map[string]any{}
		}
		rows := state.OutlineMeta[goID]
		if rows == nil {
			rows = map[string]map[string]any{}
		}
		for ui := range saved.Units {
			for li := range saved.Units[ui].Lectures {
				for _, entry := range saved.Units[ui].Lectures[li].Lessons {
					item := sourceByTitle[entry.Title]
					if item == nil {
						continue
					}
					key := dshID("outline", entry.ID)
					row := rows[key]
					if row == nil {
						row = map[string]any{}
					}
					row["sources"] = dshSlice(item["sources"])
					rows[key] = row
				}
			}
		}
		state.OutlineMeta[goID] = rows
	})
	if stateErr != nil {
		return nil, stateErr
	}
	return s.dshCompletedJob(ctx, "revise", map[string]any{
		"ok": true, "filled": len(generated), "courseId": dshID("course", goID),
		"summary": fmt.Sprintf("已按教材补全 %d 讲。", len(generated)),
	}), nil
}
