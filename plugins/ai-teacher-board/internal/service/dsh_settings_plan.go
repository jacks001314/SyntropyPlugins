package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ai_teacher_board/internal/flashcard"
)

var dshTTFProviders = []string{"openai", "deepseek", "volcengine", "minimax", "azure", "aliyun-tokenplan"}

func dshProfileLists() []string {
	return []string{"goals", "strengths", "weaknesses", "notes"}
}

func dshStringList(value any, limit int) []string {
	items := dshStrings(value)
	seen := map[string]bool{}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func dshEmptyProfileGroup() map[string]any {
	return map[string]any{"goals": []string{}, "strengths": []string{}, "weaknesses": []string{}, "notes": []string{}}
}

func dshDefaultProfile() map[string]any {
	return map[string]any{
		"version": 2, "name": "", "background": "",
		"preferences": map[string]any{"style": "", "pace": "normal"},
		"own":         map[string]any{"background": false, "style": false},
		"goals":       []string{}, "strengths": []string{}, "weaknesses": []string{}, "notes": []string{},
		"courses": map[string]any{}, "earlier": dshEmptyProfileGroup(), "removed": dshEmptyProfileGroup(),
		"updatedAt": nil,
	}
}

func dshNormalizeProfile(raw map[string]any) map[string]any {
	out := dshDefaultProfile()
	if raw == nil {
		return out
	}
	out["version"] = 2
	out["name"] = bounded(dshString(raw, "name"), 20)
	out["background"] = bounded(dshString(raw, "background"), 600)
	prefs := dshMap(raw["preferences"])
	out["preferences"] = map[string]any{
		"style": bounded(dshString(prefs, "style"), 120),
		"pace":  dshProfilePace(dshString(prefs, "pace")),
	}
	own := dshMap(raw["own"])
	out["own"] = map[string]any{"background": dshBool(own, "background"), "style": dshBool(own, "style")}
	for _, field := range dshProfileLists() {
		out[field] = dshStringList(raw[field], 0)
	}
	if courses := dshMap(raw["courses"]); courses != nil {
		out["courses"] = courses
	}
	for _, key := range []string{"earlier", "removed"} {
		group := dshMap(raw[key])
		row := dshEmptyProfileGroup()
		for _, field := range dshProfileLists() {
			row[field] = dshStringList(group[field], 0)
		}
		out[key] = row
	}
	if value, ok := raw["updatedAt"]; ok {
		out["updatedAt"] = value
	}
	return out
}

func dshProfilePace(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "slow", "fast":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "normal"
	}
}
func (s *Service) dshProfileView(ctx context.Context, state *dshCompatState) map[string]any {
	if state != nil && len(state.Profile) > 0 {
		return dshNormalizeProfile(state.Profile)
	}
	// Seed from the plugin's legacy profile once.
	result, err := s.callTeacher(ctx, "teacher.profile_get", map[string]any{})
	raw := dshMap(result)
	profile := dshDefaultProfile()
	if err == nil && raw != nil {
		profile["name"] = bounded(dshString(raw, "displayName"), 20)
		profile["goals"] = dshStringList(raw["goals"], 0)
		profile["strengths"] = dshStringList(raw["strengths"], 0)
		profile["weaknesses"] = dshStringList(raw["weaknesses"], 0)
		var notes []string
		for _, line := range strings.Split(dshString(raw, "notes"), "\n") {
			if text := strings.TrimSpace(line); text != "" {
				notes = append(notes, text)
			}
		}
		profile["notes"] = notes
		prefs := dshStrings(raw["preferences"])
		if len(prefs) > 0 {
			profile["preferences"] = map[string]any{"style": bounded(strings.Join(prefs, "; "), 120), "pace": "normal"}
		}
	}
	return profile
}

func dshProfileHasField(field string) bool {
	for _, item := range dshProfileLists() {
		if item == field {
			return true
		}
	}
	return false
}

func (s *Service) dshProfileEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	switch endpoint {
	case "profile/get":
		return s.dshProfileView(ctx, state), nil
	case "profile/save":
		previous := s.dshProfileView(ctx, state)
		next := dshNormalizeProfile(previous)
		prevPrefs := dshMap(previous["preferences"])
		next["name"] = bounded(strings.TrimSpace(dshString(payload, "name")), 20)
		background := bounded(dshString(payload, "background"), 600)
		next["background"] = background
		style := ""
		if prefs := dshMap(payload["preferences"]); prefs != nil {
			style = bounded(dshString(prefs, "style"), 120)
			next["preferences"] = map[string]any{"style": style, "pace": dshProfilePace(dshString(prefs, "pace"))}
		}
		for _, field := range dshProfileLists() {
			if _, has := payload[field]; has {
				next[field] = dshStringList(payload[field], 0)
			}
		}
		own := dshMap(previous["own"])
		next["own"] = map[string]any{
			"background": dshBool(own, "background") || background != dshString(previous, "background"),
			"style":      dshBool(own, "style") || style != dshString(prevPrefs, "style"),
		}
		next["updatedAt"] = s.now()
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) { state.Profile = next }); err != nil {
			return nil, err
		}
		return next, nil
	case "profile/clear":
		next := dshDefaultProfile()
		next["updatedAt"] = s.now()
		if _, err := s.updateDSHState(ctx, func(state *dshCompatState) { state.Profile = next }); err != nil {
			return nil, err
		}
		return next, nil
	case "profile/keep":
		field := strings.TrimSpace(dshString(payload, "field"))
		entry := bounded(strings.TrimSpace(dshString(payload, "entry")), 200)
		if !dshProfileHasField(field) || entry == "" {
			return nil, dshErr("invalid", "缺少画像条目")
		}
		var view map[string]any
		_, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			current := s.dshProfileView(ctx, state)
			list := dshStrings(current[field])
			found := false
			for _, item := range list {
				if item == entry {
					found = true
					break
				}
			}
			if !found {
				limit := 8
				if field == "notes" {
					limit = 12
				}
				list = append(list, entry)
				if len(list) > limit {
					list = list[len(list)-limit:]
				}
			}
			current[field] = list
			if removed := dshMap(current["removed"]); removed != nil {
				kept := make([]string, 0)
				for _, item := range dshStrings(removed[field]) {
					if item != entry {
						kept = append(kept, item)
					}
				}
				removed[field] = kept
			}
			current["updatedAt"] = s.now()
			state.Profile = current
			view = current
		})
		if err != nil {
			return nil, err
		}
		return view, nil
	case "profile/forget":
		field := strings.TrimSpace(dshString(payload, "field"))
		entry := bounded(strings.TrimSpace(dshString(payload, "entry")), 200)
		courseValue := strings.TrimSpace(dshString(payload, "courseId"))
		if !dshProfileHasField(field) || entry == "" {
			return nil, dshErr("invalid", "缺少画像条目")
		}
		var view map[string]any
		_, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			current := s.dshProfileView(ctx, state)
			remove := func(list []string) []string {
				out := make([]string, 0, len(list))
				for _, item := range list {
					if item != entry {
						out = append(out, item)
					}
				}
				return out
			}
			if courseValue != "" {
				courses := dshMap(current["courses"])
				if courses == nil {
					courses = map[string]any{}
				}
				group := dshMap(courses[courseValue])
				if group != nil {
					group[field] = remove(dshStrings(group[field]))
					courses[courseValue] = group
				}
				current["courses"] = courses
			} else {
				current[field] = remove(dshStrings(current[field]))
				removed := dshMap(current["removed"])
				if removed == nil {
					removed = dshEmptyProfileGroup()
				}
				kept := append(dshStrings(removed[field]), entry)
				if len(kept) > 20 {
					kept = kept[len(kept)-20:]
				}
				removed[field] = kept
				current["removed"] = removed
			}
			current["updatedAt"] = s.now()
			state.Profile = current
			view = current
		})
		if err != nil {
			return nil, err
		}
		return view, nil
	}
	return nil, dshUnsupported(endpoint)
}

// ── settings ───────────────────────────────────────────────────────────────

func dshProviderFields() map[string]any {
	voiceOptions := []any{}
	for _, name := range []string{"alloy", "ash", "coral", "echo", "fable", "nova", "onyx", "sage", "shimmer"} {
		voiceOptions = append(voiceOptions, map[string]any{"value": name, "label": name})
	}
	text := func(key, def string) map[string]any { return map[string]any{"key": key, "default": def} }
	return map[string]any{
		"openai": []any{
			text("baseUrl", "https://api.openai.com/v1"),
			text("model", "gpt-4o-mini-tts"),
			map[string]any{"key": "voice", "default": "alloy", "options": voiceOptions},
		},
		"deepseek":         []any{text("baseUrl", "https://api.deepseek.com"), text("model", "deepseek-chat")},
		"volcengine":       []any{text("appId", ""), text("cluster", ""), text("voice", "")},
		"minimax":          []any{text("baseUrl", ""), text("groupId", ""), text("model", ""), text("voice", "")},
		"azure":            []any{text("region", ""), text("voice", "")},
		"aliyun-tokenplan": []any{text("baseUrl", ""), text("model", ""), text("voice", "")},
	}
}

func dshDefaultSettingsView() map[string]any {
	tts := map[string]any{}
	keys := map[string]any{}
	for _, provider := range dshTTFProviders {
		tts[provider] = map[string]any{}
		keys[provider] = false
	}
	return map[string]any{
		"voiceEngine": "browser", "voiceRate": 1.0, "voiceId": "",
		"boardTheme": "auto", "boardFont": "hand", "boardView": "canvas", "textSize": "standard",
		"teachProvider": "", "teachModel": "", "quickProvider": "", "quickModel": "",
		"ttsProvider": "openai", "tts": tts, "keys": keys, "fields": dshProviderFields(),
		"images":   map[string]any{"teach": false, "quick": false},
		"autoPlay": true, "captions": true,
		"deadline": "", "examDay": "", "examTitle": "", "weeklyMinutes": 300,
		"studyDays": []any{float64(1), float64(2), float64(3), float64(4), float64(5), float64(6), float64(0)},
	}
}

func dshDeepMerge(dst map[string]any, patch map[string]any) {
	for key, value := range patch {
		if nested, ok := value.(map[string]any); ok {
			existing := dshMap(dst[key])
			if existing == nil {
				existing = map[string]any{}
			}
			dshDeepMerge(existing, nested)
			dst[key] = existing
			continue
		}
		dst[key] = value
	}
}

func (s *Service) dshSettingsView(ctx context.Context, state *dshCompatState) (map[string]any, error) {
	view := dshDefaultSettingsView()
	response, err := s.callTeacher(ctx, "teacher.settings_get", map[string]any{})
	if err == nil {
		if goSettings := dshMap(response["settings"]); goSettings != nil {
			for _, key := range []string{"weeklyMinutes", "studyDays", "boardTheme", "boardFont", "boardView", "textSize", "voiceRate", "voiceEngine", "autoPlay", "captions", "deadline", "examDay", "examTitle"} {
				if value, has := goSettings[key]; has {
					view[key] = value
				}
			}
		}
	}
	if state != nil && len(state.Settings) > 0 {
		dshDeepMerge(view, state.Settings)
	}
	// Keep shapes the screen needs even when stored settings are partial.
	if tts := dshMap(view["tts"]); tts == nil {
		view["tts"] = map[string]any{}
	} else {
		for _, provider := range dshTTFProviders {
			if dshMap(tts[provider]) == nil {
				tts[provider] = map[string]any{}
			}
		}
	}
	if keys := dshMap(view["keys"]); keys == nil {
		view["keys"] = map[string]any{}
	} else {
		for _, provider := range dshTTFProviders {
			keys[provider] = dshBool(keys, provider)
		}
	}
	if dshMap(view["fields"]) == nil {
		view["fields"] = dshProviderFields()
	}
	if dshMap(view["images"]) == nil {
		view["images"] = map[string]any{"teach": false, "quick": false}
	}
	// Keys are never stored or echoed: the UI only ever sees whether one exists.
	keys := dshMap(view["keys"])
	for provider := range keys {
		if _, ok := keys[provider].(bool); !ok {
			keys[provider] = false
		}
	}
	return view, nil
}

func (s *Service) dshSettingsSave(ctx context.Context, payload map[string]any) (any, error) {
	patch := dshMap(payload["settings"])
	if patch == nil {
		return nil, dshErr("invalid", "缺少 settings")
	}
	goKeys := map[string]bool{"weeklyMinutes": true, "studyDays": true, "boardTheme": true, "boardFont": true, "boardView": true, "textSize": true, "voiceRate": true, "voiceEngine": true, "autoPlay": true, "captions": true, "deadline": true, "examDay": true, "examTitle": true}
	goPatch := map[string]any{}
	for key, value := range patch {
		if goKeys[key] {
			goPatch[key] = value
		}
	}
	if len(goPatch) > 0 {
		if _, err := s.callTeacher(ctx, "teacher.settings_update", goPatch); err != nil {
			return nil, err
		}
	}
	state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.Settings == nil {
			state.Settings = map[string]any{}
		}
		compatPatch := map[string]any{}
		for key, value := range patch {
			if goKeys[key] || key == "keys" || key == "fields" {
				continue
			}
			compatPatch[key] = value
		}
		dshDeepMerge(state.Settings, compatPatch)
	})
	if err != nil {
		return nil, err
	}
	return s.dshSettingsView(ctx, state)
}

func (s *Service) dshSettingsEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "settings/get":
		state, err := s.getDSHState(ctx)
		if err != nil {
			return nil, err
		}
		return s.dshSettingsView(ctx, state)
	case "settings/save":
		return s.dshSettingsSave(ctx, payload)
	case "settings/set-key":
		return nil, dshUnsupported("云端 TTS API Key")
	case "settings/clear-key":
		state, err := s.getDSHState(ctx)
		if err != nil {
			return nil, err
		}
		return s.dshSettingsView(ctx, state)
	case "models/list":
		return []any{}, nil
	case "plugin/version":
		return map[string]any{"current": Version, "latest": nil, "latestUnknown": true, "updateAvailable": false, "install": map[string]any{"kind": "unknown"}}, nil
	case "plugin/update":
		return map[string]any{"version": Version, "pending": false}, nil
	case "tts/speak":
		return nil, dshUnsupported("云端语音合成")
	case "speech/status":
		return map[string]any{"state": "off", "maxSeconds": 120}, nil
	case "speech/transcribe":
		return nil, dshUnsupported("语音转写")
	case "samples/list":
		return []any{}, nil
	case "samples/import":
		return nil, dshUnsupported("示例课程")
	}
	return nil, dshUnsupported(endpoint)
}

// ── planner ────────────────────────────────────────────────────────────────

func dshAddDays(day string, count int) string {
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return parsed.AddDate(0, 0, count).Format("2006-01-02")
}

func dshDaysBetween(from, to string) int {
	a, errA := time.Parse("2006-01-02", from)
	b, errB := time.Parse("2006-01-02", to)
	if errA != nil || errB != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

// dshNextOutlineID returns the course-scoped outline id of the first lesson
// the view still marks as not completed. The lesson id inside a courseView is
// the Go outline id (ol-1-1-1), which repeats across courses.
func dshNextOutlineID(view courseView) string {
	for _, unit := range view.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				if entry.Status != "completed" {
					return dshOutlineID(view.ID, entry.ID)
				}
			}
		}
	}
	return ""
}

func dshPlanKey(day, refID string) string {
	return day + "\x00" + refID
}

func dshMapPlanItem(item map[string]any, day string, viewByID map[string]courseView, titleToID map[string]string, state *dshCompatState) (map[string]any, bool) {
	kind := strings.ToLower(strings.TrimSpace(dshString(item, "kind")))
	title := dshString(item, "title")
	minutes := dshInt(item, "minutes")
	courseTitle := dshString(item, "courseTitle")
	courseEmoji := dshString(item, "courseEmoji")
	courseID := ""
	goCourse := dshString(item, "courseId")
	if goCourse != "" {
		courseID = dshID("course", goCourse)
	}
	out := map[string]any{"title": title, "minutes": minutes, "courseTitle": courseTitle, "courseEmoji": courseEmoji}
	switch kind {
	case "lesson":
		refID := ""
		if goCourse != "" {
			if view, ok := viewByID[goCourse]; ok {
				refID = dshNextOutlineID(view)
			}
		}
		if refID == "" {
			if lid := dshString(item, "lessonId"); lid != "" {
				refID = lid
				// A stored plan item names the Go lesson id; display the
				// course-scoped outline id the page links with.
				if goCourse != "" && !strings.HasPrefix(lid, "les_") {
					if view, ok := viewByID[goCourse]; ok {
						refID = dshNextOutlineID(view)
					}
					if refID == "" {
						refID = dshID("outline", lid)
					}
				}
			}
		}
		if refID == "" {
			return nil, false
		}
		if courseTitle == "" && goCourse != "" {
			if view, ok := viewByID[goCourse]; ok {
				courseTitle = view.Title
				courseEmoji = view.Emoji
			}
		}
		out["kind"] = "lesson"
		out["refId"] = refID
		out["lessonId"] = refID
		if courseID != "" {
			out["courseId"] = courseID
		}
		if minutes <= 0 {
			out["minutes"] = 15
		}
	case "review":
		refID := dshString(item, "refId")
		if refID == "" {
			refID = "review"
		}
		out["kind"] = "review"
		out["refId"] = refID
		if courseID == "" && courseTitle != "" {
			if mapped, ok := titleToID[strings.ToLower(courseTitle)]; ok {
				courseID = dshID("course", mapped)
			}
		}
		if courseID != "" {
			out["courseId"] = courseID
		}
	case "flashcards":
		out["kind"] = "review"
		out["refId"] = "flashcards"
	case "exam":
		examID := dshID("exam", dshString(item, "refId"))
		if examID == "" {
			return nil, false
		}
		out["kind"] = "exam"
		out["refId"] = examID
		out["examId"] = examID
		out["minutes"] = 0
		if courseID != "" {
			out["courseId"] = courseID
		}
	default:
		return nil, false
	}
	checked := any(false)
	if refID := dshString(out, "refId"); kind != "exam" && refID != "" && state != nil && state.PlanChecks != nil {
		if state.PlanChecks[dshPlanKey(day, refID)] {
			checked = "manual"
		}
	}
	out["checked"] = checked
	return out, true
}

func (s *Service) dshPlanSnapshot(ctx context.Context, requestedToday string) (map[string]any, error) {
	state, err := s.getDSHState(ctx)
	if err != nil {
		return nil, err
	}
	response, err := s.callTeacher(ctx, "teacher.plan_get", map[string]any{"days": 30})
	if err != nil {
		return nil, err
	}
	views, _ := s.collectCourseViews(ctx)
	viewByID := map[string]courseView{}
	titleToID := map[string]string{}
	for _, view := range views {
		viewByID[view.ID] = view
		if view.Title != "" {
			titleToID[strings.ToLower(view.Title)] = view.ID
		}
	}
	goDays := dshSlice(response["days"])
	goToday := ""
	if len(goDays) > 0 {
		goToday = dshString(dshMap(goDays[0]), "date")
	}
	today := strings.TrimSpace(requestedToday)
	if !validDay(today) {
		today = goToday
	}
	if !validDay(today) {
		today = s.now().Format("2006-01-02")
	}
	planDays := make([]any, 0, len(goDays))
	calendar := make([]any, 0, len(goDays))
	todayItems := []any{}
	for index, dayValue := range goDays {
		row := dshMap(dayValue)
		day := dshAddDays(today, index)
		items := make([]any, 0)
		for _, itemValue := range dshSlice(row["items"]) {
			item := dshMap(itemValue)
			if item == nil {
				continue
			}
			mapped, ok := dshMapPlanItem(item, day, viewByID, titleToID, state)
			if !ok {
				continue
			}
			items = append(items, mapped)
			if day == today {
				todayItems = append(todayItems, mapped)
			}
		}
		planDays = append(planDays, map[string]any{"day": day, "items": items, "minutes": dshInt(row, "minutes")})
		calendar = append(calendar, map[string]any{"day": day, "items": items})
	}
	goSettings := dshMap(response["settings"])
	weekly := dshInt(goSettings, "weeklyMinutes")
	if weekly <= 0 {
		weekly = 300
	}
	studyDays := dshSlice(goSettings["studyDays"])
	if len(studyDays) == 0 {
		studyDays = []any{float64(1), float64(2), float64(3), float64(4), float64(5), float64(6), float64(0)}
	}
	daily := weekly / max(1, len(studyDays))
	if daily < 15 {
		daily = 15
	}
	exams := make([]any, 0)
	for _, examValue := range dshSlice(response["exams"]) {
		exam := dshMap(examValue)
		if exam == nil {
			continue
		}
		courseID := ""
		if goExamCourse := dshString(exam, "courseId"); goExamCourse != "" {
			courseID = dshID("course", goExamCourse)
		}
		exams = append(exams, map[string]any{
			"id": dshID("exam", dshString(exam, "id")), "title": dshString(exam, "title"),
			"day": dshString(exam, "day"), "courseId": courseID,
		})
	}
	plan := map[string]any{
		"start": today, "weeklyMinutes": weekly, "dailyMinutes": daily, "studyDays": studyDays,
		"days": planDays, "courses": []any{}, "warnings": []any{},
	}
	out := map[string]any{
		"settings": map[string]any{"weeklyMinutes": weekly, "studyDays": studyDays},
		"exams":    exams,
		"plan":     plan,
		"today":    todayItems,
		"calendar": calendar,
		"rounds":   []any{},
	}
	if state != nil && state.CalendarFile != nil {
		out["calendarFile"] = state.CalendarFile
	} else {
		out["calendarFile"] = nil
	}
	return out, nil
}

func (s *Service) dshPlanCheck(ctx context.Context, payload map[string]any, checked bool) (any, error) {
	day := strings.TrimSpace(dshString(payload, "day"))
	if !validDay(day) {
		return nil, dshErr("invalid", "缺少日期")
	}
	refID := ""
	if checked {
		item := dshMap(payload["item"])
		refID = dshString(item, "refId")
	} else {
		refID = strings.TrimSpace(dshString(payload, "refId"))
	}
	if refID == "" {
		return nil, dshErr("invalid", "缺少计划项")
	}
	key := dshPlanKey(day, refID)
	if _, err := s.updateDSHState(ctx, func(state *dshCompatState) {
		if state.PlanChecks == nil {
			state.PlanChecks = map[string]bool{}
		}
		if checked {
			state.PlanChecks[key] = true
		} else {
			delete(state.PlanChecks, key)
		}
	}); err != nil {
		return nil, err
	}
	return s.dshPlanSnapshot(ctx, strings.TrimSpace(dshString(payload, "today")))
}

func (s *Service) dshPlanEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	today := strings.TrimSpace(dshString(payload, "today"))
	switch endpoint {
	case "plan/get":
		return s.dshPlanSnapshot(ctx, today)
	case "plan/check":
		return s.dshPlanCheck(ctx, payload, true)
	case "plan/uncheck":
		return s.dshPlanCheck(ctx, payload, false)
	case "plan/settings":
		request := map[string]any{"weeklyMinutes": dshInt(payload, "weeklyMinutes")}
		if days, has := payload["studyDays"]; has {
			request["studyDays"] = days
		}
		if _, err := s.callTeacher(ctx, "teacher.plan_save", request); err != nil {
			return nil, err
		}
		return s.dshPlanSnapshot(ctx, today)
	case "plan/add-exam":
		request := map[string]any{"title": strings.TrimSpace(dshString(payload, "title")), "day": strings.TrimSpace(dshString(payload, "day"))}
		if courseValue := strings.TrimSpace(dshString(payload, "courseId")); courseValue != "" {
			goCourse, err := s.resolveCourseID(ctx, courseValue)
			if err != nil {
				return nil, err
			}
			request["courseId"] = goCourse
		}
		if _, err := s.callTeacher(ctx, "teacher.plan_add_exam", request); err != nil {
			return nil, err
		}
		return s.dshPlanSnapshot(ctx, today)
	case "plan/remove-exam":
		goID, err := s.resolveExamID(ctx, strings.TrimSpace(dshString(payload, "id")))
		if err != nil {
			return nil, err
		}
		if _, err := s.callTeacher(ctx, "teacher.plan_remove_exam", map[string]any{"id": goID}); err != nil {
			return nil, err
		}
		return s.dshPlanSnapshot(ctx, today)
	case "plan/calendar-export":
		state, err := s.updateDSHState(ctx, func(state *dshCompatState) {
			generated, _ := s.newID("calendar")
			hexPart := strings.TrimPrefix(generated, "calendar-")
			if len(hexPart) > 12 {
				hexPart = hexPart[:12]
			}
			state.CalendarFile = map[string]any{
				"id": "cal_" + hexPart, "today": today, "time": dshString(payload, "time"),
				"weeks": dshInt(payload, "weeks"), "at": s.now().UnixMilli(),
			}
		})
		if err != nil {
			return nil, err
		}
		plan, err := s.dshPlanSnapshot(ctx, today)
		if err != nil {
			return nil, err
		}
		id := ""
		if state != nil && state.CalendarFile != nil {
			id = dshString(state.CalendarFile, "id")
		}
		return map[string]any{"id": id, "plan": plan}, nil
	}
	return nil, dshUnsupported(endpoint)
}

// ── review ─────────────────────────────────────────────────────────────────

func (s *Service) dshReviewItems(ctx context.Context, payload map[string]any) (any, error) {
	state, _ := s.getDSHState(ctx)
	before := strings.TrimSpace(dshString(payload, "before"))
	var beforeLesson any
	if before != "" {
		// Warm-up before a lesson: answer what the lesson builds on.
		if courseValue := strings.TrimSpace(dshString(payload, "courseId")); courseValue != "" {
			if goCourse, err := s.resolveCourseID(ctx, courseValue); err == nil {
				if raw, ui, li, oi, err := s.resolveLessonRow(ctx, goCourse, before); err == nil && ui >= 0 {
					entry := raw.Units[ui].Lectures[li].Lessons[oi]
					beforeLesson = map[string]any{"id": dshOutlineID(raw.ID, entry.ID), "title": entry.Title}
				}
			}
		}
		return map[string]any{"items": []any{}, "lesson": beforeLesson}, nil
	}
	courseFilter := ""
	if courseValue := strings.TrimSpace(dshString(payload, "courseId")); courseValue != "" {
		if goCourse, err := s.resolveCourseID(ctx, courseValue); err == nil {
			courseFilter = goCourse
		}
	}
	if examValue := strings.TrimSpace(dshString(payload, "examId")); examValue != "" {
		if goExam, err := s.resolveExamID(ctx, examValue); err == nil {
			if exams, listErr := s.store.ListExams(ctx); listErr == nil {
				for _, exam := range exams {
					if exam.ID == goExam && exam.CourseID != "" {
						courseFilter = exam.CourseID
					}
				}
			}
		}
	}
	rows, err := s.store.ListMistakes(ctx, false, 100)
	if err != nil {
		return nil, err
	}
	lessons, _ := s.store.ListLessons(ctx, "")
	courseByLesson := map[string]string{}
	for _, item := range lessons {
		courseByLesson[item.ID] = item.CourseID
	}
	coursesForMistakes, _ := s.store.ListCourses(ctx)
	outlineByLesson := map[string]string{}
	for _, raw := range coursesForMistakes {
		for _, unit := range raw.Units {
			for _, lecture := range unit.Lectures {
				for _, entry := range lecture.Lessons {
					if entry.LessonID != "" {
						if raw.ID == courseFilter {
							courseByLesson[entry.LessonID] = raw.ID
						}
						outlineByLesson[entry.LessonID] = dshOutlineID(raw.ID, entry.ID)
					}
				}
			}
		}
	}
	items := make([]any, 0)
	for _, row := range rows {
		if courseFilter != "" && courseByLesson[row.LessonID] != courseFilter {
			continue
		}
		value, getErr := s.store.GetLesson(ctx, row.LessonID)
		if getErr != nil {
			continue
		}
		_, check := findCheck(value, row.CheckID)
		if check == nil {
			continue
		}
		mapped := dshMapCheck(check, state, value.CourseID)
		mapped["id"] = fmt.Sprintf("i%d", len(items)+1)
		mapped["goItemId"] = row.CheckID
		mapped["difficulty"] = max(1, check.Difficulty)
		lessonKey := outlineByLesson[row.LessonID]
		if lessonKey == "" {
			lessonKey = dshID("outline", row.LessonID)
		}
		source := map[string]any{"kind": "check", "lessonId": lessonKey}
		if value.CourseID != "" {
			source["courseId"] = dshID("course", value.CourseID)
		}
		mapped["context"] = map[string]any{
			"source": source, "sig": row.CheckID, "lessonId": lessonKey,
			"courseId": source["courseId"],
			"mistake":  map[string]any{"wrong": row.WrongCount, "prompt": row.Prompt, "dueAt": row.DueAt, "pictures": []any{}},
		}
		items = append(items, map[string]any{"item": mapped, "source": source, "sig": row.CheckID})
	}
	return map[string]any{"items": items, "more": 0}, nil
}

// ── export / anki ──────────────────────────────────────────────────────────

func dshAnkiCard(card flashcard.Card) map[string]any {
	srs := map[string]any{
		"id": card.ID, "ease": card.Ease, "intervalDays": card.IntervalDays, "reps": card.Reps,
		"lapses": card.Lapses, "dueAt": card.DueAt, "lastReviewedAt": card.UpdatedAt,
	}
	return map[string]any{
		"id": card.ID, "front": card.Front, "back": card.Back, "tag": card.ConceptID,
		"srs": srs, "createdAt": card.CreatedAt.UnixMilli(),
	}
}

func (s *Service) dshExportAnki(ctx context.Context, payload map[string]any) (any, error) {
	state, _ := s.getDSHState(ctx)
	title := "学习卡片"
	units := 0
	decks := make([]any, 0)
	mistakes := make([]any, 0)
	deckID := strings.TrimSpace(dshString(payload, "deckId"))
	courseValue := strings.TrimSpace(dshString(payload, "courseId"))
	examValue := strings.TrimSpace(dshString(payload, "examId"))
	wantCards := true
	if _, has := payload["cards"]; has {
		wantCards = dshBool(payload, "cards")
	}
	missedMode := strings.TrimSpace(dshString(payload, "missed"))

	addCardsForCourse := func(goCourse string) {
		raw, err := s.store.GetCourse(ctx, goCourse)
		if err != nil {
			return
		}
		title = raw.Title
		cards, _ := s.store.ListFlashcards(ctx, false)
		byUnit := map[string][]flashcard.Card{}
		order := []string{}
		for _, card := range cards {
			if card.CourseID != goCourse {
				continue
			}
			unitKey := dshCardUnit(ctx, s, goCourse, card.LessonID)
			if unitKey == "" {
				unitKey = "all"
			}
			if _, seen := byUnit[unitKey]; !seen {
				order = append(order, unitKey)
			}
			byUnit[unitKey] = append(byUnit[unitKey], card)
		}
		units = len(order)
		for _, unitKey := range order {
			rows := byUnit[unitKey]
			unitTitle := ""
			unitN := 1
			for i, unit := range raw.Units {
				if dshUnitKey(raw, unit, i) == unitKey {
					unitTitle = unit.Title
					unitN = i + 1
				}
			}
			deckCards := make([]any, 0, len(rows))
			for _, card := range rows {
				deckCards = append(deckCards, dshAnkiCard(card))
			}
			deck := map[string]any{"id": "deck_" + unitKey, "cards": deckCards, "createdAt": rows[0].CreatedAt.UnixMilli()}
			if unitTitle != "" {
				deck["unit"] = map[string]any{"n": unitN, "title": unitTitle}
			}
			decks = append(decks, deck)
		}
	}

	if deckID != "" {
		item, err := s.resolveStudyItemID(ctx, []string{"cards"}, deckID)
		if err != nil {
			return nil, err
		}
		title = item.Title
		raw := dshMap(item.Content)
		cards := make([]any, 0)
		index := 0
		for _, entry := range dshSlice(raw["cards"]) {
			obj := dshMap(entry)
			index++
			cards = append(cards, map[string]any{
				"id": fmt.Sprintf("c%d", index), "front": dshString(obj, "front"), "back": dshString(obj, "back"),
				"tag": "", "srs": map[string]any{}, "createdAt": item.CreatedAt.UnixMilli(),
			})
		}
		decks = append(decks, map[string]any{"id": "deck_" + dshID("deck", item.ID), "cards": cards, "createdAt": item.CreatedAt.UnixMilli()})
		return map[string]any{"title": title, "units": 1, "decks": decks, "mistakes": mistakes}, nil
	}

	if examValue != "" {
		goExam, err := s.resolveExamID(ctx, examValue)
		if err != nil {
			return nil, err
		}
		if exams, listErr := s.store.ListExams(ctx); listErr == nil {
			for _, exam := range exams {
				if exam.ID == goExam {
					title = exam.Title
					if exam.CourseID != "" {
						courseValue = dshID("course", exam.CourseID)
					}
				}
			}
		}
	}

	if courseValue != "" {
		goCourse, err := s.resolveCourseID(ctx, courseValue)
		if err != nil {
			return nil, err
		}
		if wantCards {
			addCardsForCourse(goCourse)
		} else if raw, getErr := s.store.GetCourse(ctx, goCourse); getErr == nil {
			title = raw.Title
		}
		if missedMode != "" && missedMode != "none" {
			includeResolved := missedMode == "all"
			rows, _ := s.store.ListMistakes(ctx, includeResolved, 100)
			lessons, _ := s.store.ListLessons(ctx, "")
			courseByLesson := map[string]string{}
			for _, item := range lessons {
				courseByLesson[item.ID] = item.CourseID
			}
			for _, row := range rows {
				if courseByLesson[row.LessonID] != goCourse {
					continue
				}
				value, getErr := s.store.GetLesson(ctx, row.LessonID)
				if getErr != nil {
					continue
				}
				_, check := findCheck(value, row.CheckID)
				if check == nil {
					continue
				}
				itemMap := dshMapCheck(check, state, value.CourseID)
				itemMap["id"] = "mistake-" + row.CheckID
				itemMap["difficulty"] = max(1, check.Difficulty)
				mistakes = append(mistakes, map[string]any{
					"id": "mistake-" + row.LessonID + "-" + row.CheckID, "item": itemMap,
					"place":    map[string]any{"kind": "check", "name": title},
					"answered": "", "wrong": row.WrongCount,
					"createdAt": row.FirstWrongAt.UnixMilli(), "changedAt": row.LastWrongAt.UnixMilli(),
				})
			}
		}
	}
	return map[string]any{"title": title, "units": units, "decks": decks, "mistakes": mistakes}, nil
}

// dshSettingsPlanEndpoint routes profile, plan, review, settings and export.
func (s *Service) dshSettingsPlanEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "profile/get", "profile/save", "profile/clear", "profile/forget", "profile/keep":
		return s.dshProfileEndpoint(ctx, endpoint, payload)
	case "plan/get", "plan/check", "plan/uncheck", "plan/settings", "plan/add-exam", "plan/remove-exam", "plan/calendar-export":
		return s.dshPlanEndpoint(ctx, endpoint, payload)
	case "review/session":
		return s.dshReviewItems(ctx, payload)
	case "settings/get", "settings/save", "settings/set-key", "settings/clear-key", "models/list",
		"plugin/version", "plugin/update", "tts/speak", "speech/status", "speech/transcribe",
		"samples/list", "samples/import":
		return s.dshSettingsEndpoint(ctx, endpoint, payload)
	case "export/anki":
		return s.dshExportAnki(ctx, payload)
	}
	return nil, dshUnsupported(endpoint)
}
