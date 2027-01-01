package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"ai_teacher_board/internal/exam"
	storage "ai_teacher_board/internal/storage/sqlite"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const (
	assessmentMaxItems      = 120
	assessmentMaxFileSize   = 200 << 20
	assessmentWorkTextLimit = 2 << 20
)

var assessmentKinds = map[string]bool{
	"choice": true, "multi": true, "blank": true, "number": true, "short": true, "work": true, "order": true,
}

func normalizeAssessmentItem(item exam.AssessmentItem, index int) (exam.AssessmentItem, error) {
	item.ID = strings.TrimSpace(item.ID)
	if item.ID == "" {
		item.ID = fmt.Sprintf("q-%d", index+1)
	}
	item.Number = index + 1
	item.Kind = strings.ToLower(strings.TrimSpace(item.Kind))
	if item.Kind == "" {
		item.Kind = "short"
	}
	if !assessmentKinds[item.Kind] {
		return exam.AssessmentItem{}, fmt.Errorf("question %d has unsupported kind %q", index+1, item.Kind)
	}
	item.Prompt = strings.TrimSpace(item.Prompt)
	if item.Prompt == "" {
		return exam.AssessmentItem{}, fmt.Errorf("question %d has an empty prompt", index+1)
	}
	if len([]rune(item.Prompt)) > 12000 {
		item.Prompt = string([]rune(item.Prompt)[:12000])
	}
	if math.IsNaN(item.Points) || math.IsInf(item.Points, 0) || item.Points <= 0 {
		item.Points = 5
	}
	if item.Points > 1000 {
		item.Points = 1000
	}
	if item.Points < 0.01 {
		item.Points = 0.01
	}
	for i, option := range item.Options {
		item.Options[i] = strings.TrimSpace(option)
	}
	if item.Kind == "choice" || item.Kind == "multi" || item.Kind == "order" {
		if len(item.Options) < 2 {
			return exam.AssessmentItem{}, fmt.Errorf("question %d (%s) requires at least two options", index+1, item.Kind)
		}
		item.Answer = normalizeChoiceAnswer(item.Kind, item.Answer, item.Options)
		if item.Kind == "choice" {
			if text, ok := item.Answer.(string); !ok || strings.TrimSpace(text) == "" {
				return exam.AssessmentItem{}, fmt.Errorf("question %d (choice) is missing a valid answer", index+1)
			}
		} else if values, ok := item.Answer.([]string); !ok || len(values) == 0 {
			return exam.AssessmentItem{}, fmt.Errorf("question %d (%s) is missing a valid answer list", index+1, item.Kind)
		}
	}
	if item.Kind == "number" {
		item.Answer = normalizeNumberAnswer(item.Answer)
		if item.Tolerance < 0 || math.IsNaN(item.Tolerance) || math.IsInf(item.Tolerance, 0) {
			item.Tolerance = 0
		}
	}
	if item.Kind == "blank" {
		item.Answer = normalizeBlankAnswer(item.Answer)
	}
	if item.Difficulty != 0 {
		item.Difficulty = clampInt(item.Difficulty, 1, 5)
	}
	return item, nil
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func normalizeChoiceAnswer(kind string, raw any, options []string) any {
	if kind == "multi" || kind == "order" {
		var values []any
		switch v := raw.(type) {
		case []any:
			values = v
		case []string:
			for _, s := range v {
				values = append(values, s)
			}
		case string:
			for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '，' || r == '|' || r == ';' || r == ' ' }) {
				values = append(values, part)
			}
		default:
			if raw != nil {
				values = []any{raw}
			}
		}
		out := make([]string, 0, len(values))
		for _, value := range values {
			if index := matchOptionIndex(value, options); index >= 0 {
				out = append(out, string(rune('A'+index)))
			}
		}
		return out
	}
	if index := matchOptionIndex(raw, options); index >= 0 {
		return string(rune('A' + index))
	}
	return raw
}

func matchOptionIndex(raw any, options []string) int {
	text := strings.TrimSpace(fmt.Sprint(raw))
	if text == "" || text == "<nil>" {
		return -1
	}
	if n, err := strconv.Atoi(text); err == nil && n >= 0 && n < len(options) {
		return n
	}
	if len(text) == 1 {
		upper := strings.ToUpper(text)
		if upper[0] >= 'A' && upper[0] <= 'Z' {
			idx := int(upper[0] - 'A')
			if idx < len(options) {
				return idx
			}
		}
	}
	for i, option := range options {
		if strings.EqualFold(strings.TrimSpace(option), text) {
			return i
		}
	}
	return -1
}

func normalizeNumberAnswer(raw any) any {
	switch v := raw.(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(v, ",", "")), 64); err == nil {
			return f
		}
	}
	return raw
}

func normalizeBlankAnswer(raw any) any {
	switch v := raw.(type) {
	case string:
		parts := make([]string, 0)
		for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == '|' || r == '；' || r == ';' || r == '\n' }) {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		if len(parts) == 0 {
			return []string{strings.TrimSpace(v)}
		}
		return parts
	case []any:
		out := make([]string, 0, len(v))
		for _, part := range v {
			out = append(out, fmt.Sprint(part))
		}
		return out
	}
	return raw
}

func sanitizeAssessmentForStudent(value exam.Assessment) exam.Assessment {
	view := value
	view.Items = make([]exam.AssessmentItem, len(value.Items))
	for i, item := range value.Items {
		item.Answer = nil
		item.Rubric = nil
		item.Explanation = ""
		item.Options = append([]string(nil), item.Options...)
		item.Media = append([]exam.Media(nil), item.Media...)
		view.Items[i] = item
	}
	view.Files = append([]exam.AssessmentFile(nil), value.Files...)
	return view
}

func assessmentTotalPoints(items []exam.AssessmentItem) float64 {
	total := 0.0
	for _, item := range items {
		total += item.Points
	}
	return math.Round(total*100) / 100
}

type assessmentPayload struct {
	Title           *string               `json:"title,omitempty"`
	Instructions    *string               `json:"instructions,omitempty"`
	CourseID        *string               `json:"courseId,omitempty"`
	DurationMinutes *int                  `json:"durationMinutes,omitempty"`
	StartAt         *string               `json:"startAt,omitempty"`
	DeadlineAt      *string               `json:"deadlineAt,omitempty"`
	PassScore       *float64              `json:"passScore,omitempty"`
	Source          *string               `json:"source,omitempty"`
	Items           []exam.AssessmentItem `json:"items,omitempty"`
}

func parseOptionalTime(raw *string) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	text := strings.TrimSpace(*raw)
	if text == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano} {
		if t, err := time.Parse(layout, text); err == nil {
			utc := t.UTC()
			return &utc, nil
		}
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			utc := t.UTC()
			return &utc, nil
		}
	}
	return nil, fmt.Errorf("invalid time %q: use ISO 8601 (for example 2026-12-31T09:00:00Z)", text)
}

func (s *Service) resolveAssessmentID(ctx context.Context, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("examId is required")
	}
	for _, candidate := range dshDirectGoCandidates("exam", value) {
		if item, err := s.store.GetAssessment(ctx, candidate); err == nil && item.ID != "" {
			return item.ID, nil
		}
	}
	items, err := s.store.ListAssessments(ctx)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if dshID("exam", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

func normalizeAssessmentItems(raw []exam.AssessmentItem) ([]exam.AssessmentItem, error) {
	return normalizeAssessmentItemsLimit(raw, assessmentMaxItems)
}

// normalizeAssessmentItemsLimit validates and normalizes a question list. A
// non-positive limit means the list length is dictated by the uploaded paper
// and must not be capped; course-only authoring and manual entry still pass
// assessmentMaxItems so a stray request cannot grow without bound.
func normalizeAssessmentItemsLimit(raw []exam.AssessmentItem, limit int) ([]exam.AssessmentItem, error) {
	if limit > 0 && len(raw) > limit {
		return nil, fmt.Errorf("超过单卷 %d 题上限：本次返回 %d 题。请确认资料是否重复上传，或分批整理", limit, len(raw))
	}
	items := make([]exam.AssessmentItem, 0, len(raw))
	seen := map[string]bool{}
	for i, item := range raw {
		normalized, err := normalizeAssessmentItem(item, i)
		if err != nil {
			return nil, err
		}
		if seen[normalized.ID] {
			normalized.ID = fmt.Sprintf("q-%d", i+1)
		}
		seen[normalized.ID] = true
		items = append(items, normalized)
	}
	return items, nil
}

func (s *Service) assessmentCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	var request assessmentPayload
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	now := s.now()
	value := exam.Assessment{DurationMin: 60, Status: "draft", Source: "manual", CreatedAt: now, UpdatedAt: now}
	if request.Title != nil {
		value.Title = strings.TrimSpace(*request.Title)
	}
	if request.Instructions != nil {
		value.Instructions = strings.TrimSpace(*request.Instructions)
	}
	if value.Title == "" {
		value.Title = "未命名考试"
	}
	if request.DurationMinutes != nil {
		value.DurationMin = clampInt(*request.DurationMinutes, 1, 600)
	}
	if request.PassScore != nil {
		value.PassScore = math.Max(0, *request.PassScore)
	}
	if request.Source != nil && strings.TrimSpace(*request.Source) != "" {
		value.Source = strings.TrimSpace(*request.Source)
	}
	var err error
	value.StartAt, err = parseOptionalTime(request.StartAt)
	if err != nil {
		return nil, err
	}
	value.DeadlineAt, err = parseOptionalTime(request.DeadlineAt)
	if err != nil {
		return nil, err
	}
	if value.StartAt != nil && value.DeadlineAt != nil && !value.DeadlineAt.After(*value.StartAt) {
		return nil, errors.New("deadlineAt must be after startAt")
	}
	if request.CourseID != nil && strings.TrimSpace(*request.CourseID) != "" {
		courseID, courseErr := s.resolveCourseID(ctx, strings.TrimSpace(*request.CourseID))
		if courseErr != nil {
			return nil, fmt.Errorf("course not found: %w", courseErr)
		}
		value.CourseID = courseID
		if rawCourse, getErr := s.store.GetCourse(ctx, courseID); getErr == nil {
			value.CourseTitle = rawCourse.Title
		}
	}
	if len(request.Items) > 0 {
		items, itemErr := normalizeAssessmentItems(request.Items)
		if itemErr != nil {
			return nil, itemErr
		}
		value.Items = items
		value.TotalPoints = assessmentTotalPoints(items)
		value.Status = "ready"
	}
	if value.Items == nil {
		value.Items = []exam.AssessmentItem{}
	}
	if value.TotalPoints > 0 && value.PassScore > value.TotalPoints {
		value.PassScore = value.TotalPoints
	}
	created, err := s.store.CreateAssessment(ctx, value, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "exam": created}, nil
}

func (s *Service) assessmentList(ctx context.Context) (any, error) {
	items, err := s.store.ListAssessments(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]exam.AssessmentSummary, 0, len(items))
	for _, item := range items {
		summary := exam.AssessmentSummary{
			ID: item.ID, Title: item.Title, CourseID: item.CourseID, CourseTitle: item.CourseTitle,
			DurationMinutes: item.DurationMin, StartAt: item.StartAt, DeadlineAt: item.DeadlineAt,
			PassScore: item.PassScore, Status: item.Status, Source: item.Source,
			QuestionCount: len(item.Items), TotalPoints: item.TotalPoints,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
		}
		if attempt, attemptErr := s.store.GetAssessmentAttempt(ctx, item.ID); attemptErr == nil {
			summary.AttemptStatus = attempt.Status
			summary.Score = attempt.Score
			summary.MaxScore = attempt.MaxScore
		}
		out = append(out, summary)
	}
	return map[string]any{"exams": out, "count": len(out)}, nil
}

func (s *Service) assessmentGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, id)
	if errors.Is(err, storage.ErrNotFound) {
		attempt = exam.AssessmentAttempt{}
	} else if err != nil {
		return nil, err
	}
	response := map[string]any{"exam": sanitizeAssessmentForStudent(value), "attempt": attempt}
	if attempt.ID != "" && attempt.SubmittedAt != nil {
		response["exam"] = value
		response["report"] = assessmentReport(value, attempt)
	}
	return response, nil
}

func (s *Service) assessmentUpdate(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
		assessmentPayload
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	existing, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	if attempt, attemptErr := s.store.GetAssessmentAttempt(ctx, id); attemptErr == nil && (attempt.SubmittedAt != nil || attempt.Status == "in_progress" || attempt.Status == "grading") {
		return nil, errors.New("a started or submitted exam cannot be edited; reset the attempt or create a new exam")
	}
	if request.Title != nil {
		existing.Title = strings.TrimSpace(*request.Title)
	}
	if request.Instructions != nil {
		existing.Instructions = strings.TrimSpace(*request.Instructions)
	}
	if request.DurationMinutes != nil {
		existing.DurationMin = clampInt(*request.DurationMinutes, 1, 600)
	}
	if request.PassScore != nil {
		existing.PassScore = math.Max(0, *request.PassScore)
	}
	if request.Source != nil {
		existing.Source = strings.TrimSpace(*request.Source)
	}
	if request.StartAt != nil {
		existing.StartAt, err = parseOptionalTime(request.StartAt)
		if err != nil {
			return nil, err
		}
	}
	if request.DeadlineAt != nil {
		existing.DeadlineAt, err = parseOptionalTime(request.DeadlineAt)
		if err != nil {
			return nil, err
		}
	}
	if existing.StartAt != nil && existing.DeadlineAt != nil && !existing.DeadlineAt.After(*existing.StartAt) {
		return nil, errors.New("deadlineAt must be after startAt")
	}
	if request.CourseID != nil {
		trimmed := strings.TrimSpace(*request.CourseID)
		if trimmed == "" {
			existing.CourseID, existing.CourseTitle = "", ""
		} else {
			courseID, courseErr := s.resolveCourseID(ctx, trimmed)
			if courseErr != nil {
				return nil, fmt.Errorf("course not found: %w", courseErr)
			}
			existing.CourseID = courseID
			if rawCourse, getErr := s.store.GetCourse(ctx, courseID); getErr == nil {
				existing.CourseTitle = rawCourse.Title
			}
		}
	}
	if request.assessmentPayload.Items != nil {
		limit := assessmentMaxItems
		if len(existing.Files) > 0 {
			limit = 0
		}
		items, itemErr := normalizeAssessmentItemsLimit(request.assessmentPayload.Items, limit)
		if itemErr != nil {
			return nil, itemErr
		}
		existing.Items = items
		existing.TotalPoints = assessmentTotalPoints(items)
		if len(items) > 0 {
			existing.Status = "ready"
		} else {
			existing.Status = "draft"
		}
	}
	if existing.TotalPoints > 0 && existing.PassScore > existing.TotalPoints {
		existing.PassScore = existing.TotalPoints
	}
	updated, err := s.store.UpdateAssessment(ctx, existing, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "exam": updated}, nil
}

func (s *Service) assessmentDelete(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteAssessment(ctx, id); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "removed": id}, nil
}

func (s *Service) ensureAssessmentWorkDir(examID string) (string, error) {
	dir := s.store.AssessmentWorkDir(examID)
	if dir == "" {
		return "", errors.New("assessment work directory is unavailable")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func safeAssessmentFileName(name string) string {
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		base = "material.txt"
	}
	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, base)
	if len([]rune(base)) > 120 {
		base = string([]rune(base)[:120])
	}
	return base
}

func uniqueAssessmentWorkName(dir, name string) string {
	base := safeAssessmentFileName(name)
	reserved := map[string]bool{"manifest.md": true, "exam.md": true, "course.md": true, "questions.json": true, "answers.json": true, "grading.md": true, "assessment.json": true}
	if reserved[strings.ToLower(base)] {
		ext := filepath.Ext(base)
		base = "upload-" + strings.TrimSuffix(base, ext) + ext
	}
	candidate := base
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(filepath.Join(dir, candidate)); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d%s", stem, i, ext)
	}
	return fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano(), ext)
}

func extractTextForAssessment(name string, data []byte) (text string, kind string, pages int, warning string) {
	lower := strings.ToLower(strings.TrimSpace(name))
	if strings.HasSuffix(lower, ".pdf") || bytes.HasPrefix(data, []byte("%PDF-")) {
		extraction, err := extractPDFText(data)
		if err != nil {
			return "", "pdf", 0, "PDF 读取失败：" + err.Error()
		}
		if !extraction.Readable {
			return "", "pdf", extraction.PageCount, "PDF 没有可提取的文字层（可能是扫描件），请换用带文字层的 PDF 或先做 OCR"
		}
		return extraction.Text, "pdf", extraction.PageCount, ""
	}
	if strings.HasSuffix(lower, ".docx") {
		text, err := extractDOCXText(data)
		if err != nil {
			return "", "docx", 0, "DOCX 读取失败：" + err.Error()
		}
		if strings.TrimSpace(text) == "" {
			return "", "docx", 0, "DOCX 里没有可读取的文字"
		}
		return text, "docx", 0, ""
	}
	if strings.HasSuffix(lower, ".doc") {
		return "", "doc", 0, "旧版 .doc 无法直接解析，请另存为 .docx 或 PDF 后重新上传"
	}
	if dshTextExtension(name) || utf8.Valid(data) {
		if !bytes.ContainsRune(data, '\x00') {
			return strings.TrimSpace(string(data)), "text", 0, ""
		}
	}
	return "", "binary", 0, "该文件类型无法提取正文，可以另存为 PDF 或 DOCX 后上传"
}

func extractDOCXText(data []byte) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	var body *zip.File
	for _, f := range reader.File {
		if f.Name == "word/document.xml" {
			body = f
			break
		}
	}
	if body == nil {
		return "", errors.New("missing word/document.xml")
	}
	rc, err := body.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	decoder := xml.NewDecoder(io.LimitReader(rc, 32<<20))
	var out strings.Builder
	inText := false
	for {
		token, tokenErr := decoder.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			return "", tokenErr
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "t":
				inText = true
			case "p":
				if out.Len() > 0 {
					out.WriteString("\n")
				}
			case "tab":
				out.WriteString("\t")
			case "br":
				out.WriteString("\n")
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inText = false
			}
		case xml.CharData:
			if inText {
				out.Write(t)
			}
		}
	}
	return strings.TrimSpace(out.String()), nil
}

func (s *Service) ingestAssessmentUpload(ctx context.Context, examID, name string, data []byte) (any, error) {
	value, err := s.store.GetAssessment(ctx, examID)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, dshErr("invalid", "文件是空的，传不上来")
	}
	if len(data) > assessmentMaxFileSize {
		return nil, dshErr("too-large", "文件超过 200 MB，太大了，可以拆成几份再上传。")
	}
	dir, err := s.ensureAssessmentWorkDir(examID)
	if err != nil {
		return nil, err
	}
	safeName := safeAssessmentFileName(name)
	stored := uniqueAssessmentWorkName(dir, safeName)
	if err := writeFileAtomic(filepath.Join(dir, stored), data); err != nil {
		return nil, err
	}
	text, kind, pages, warning := extractTextForAssessment(safeName, data)
	extracted := ""
	if kind == "pdf" {
		// A PDF is read through the exam page's pdf.js layout transcription
		// (<stored>.layout.md + assets/fig-*.jpg), never through the lossy Go
		// text extraction: that drops formula glyphs and superscripts. Until the
		// page has transcribed it the file stays unread for authoring, with an
		// explicit notice instead of a misleading "text layer missing".
		text = ""
		warning = "PDF 将在考试页面用 pdf.js 还原版面（公式上下标、原卷图形）后交给智能体读取"
		if pages <= 0 {
			warning = "PDF 读取失败，请确认文件没有损坏后重新上传"
		}
	} else if strings.TrimSpace(text) != "" {
		extracted = stored + ".txt"
		_ = os.WriteFile(filepath.Join(dir, extracted), []byte(text), 0o600)
	}
	info := exam.AssessmentFile{
		Name: safeName, Stored: stored, Kind: kind, SizeBytes: len(data), Pages: pages,
		Source: stored, Extracted: extracted, Warning: warning,
	}
	replaced := false
	for i := range value.Files {
		if value.Files[i].Stored == stored {
			value.Files[i] = info
			replaced = true
			break
		}
	}
	if !replaced {
		value.Files = append(value.Files, info)
	}
	value.Status = "draft"
	if _, err := s.store.UpdateAssessment(ctx, value, s.now()); err != nil {
		return nil, err
	}
	_ = s.writeAssessmentWorkManifest(value)
	return map[string]any{
		"file": info,
		"material": map[string]any{
			"id": info.Stored, "title": info.Name, "kind": info.Kind,
			"content": dshTruncateRunes(text, 800),
			"summary": dshTruncateRunes(strings.Join(strings.Fields(text), " "), 240),
		},
	}, nil
}

func (s *Service) writeAssessmentWorkManifest(value exam.Assessment) error {
	dir, err := s.ensureAssessmentWorkDir(value.ID)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# 考试工作目录\n\n- 考试：%s\n- examId：%s\n- 课程：%s\n- 时长：%d 分钟\n\n", value.Title, value.ID, firstNonEmpty(value.CourseTitle, value.CourseID, "未关联课程"), value.DurationMin)
	if strings.TrimSpace(value.Instructions) != "" {
		fmt.Fprintf(&b, "## 考试说明\n\n%s\n\n", value.Instructions)
	}
	b.WriteString("## 资料文件\n\n")
	if len(value.Files) == 0 {
		b.WriteString("- 暂无上传文件。\n")
	}
	for _, file := range value.Files {
		fmt.Fprintf(&b, "- %s：原始文件 `%s`（%s，%d 字节", file.Name, file.Stored, file.Kind, file.SizeBytes)
		if file.Pages > 0 {
			fmt.Fprintf(&b, "，%d 页", file.Pages)
		}
		b.WriteString("）")
		if file.Layout != "" {
			fmt.Fprintf(&b, "，PDF 版面还原 `%s`（公式上下标与符号已还原；原卷图形在 `assets/`，文中以 `[原卷图 assets/…]` 标出位置）", file.Layout)
			if file.Extracted != "" {
				fmt.Fprintf(&b, "，旧文本抽取 `%s`（内容残缺，仅供了解大意，不得用来做题）", file.Extracted)
			}
		} else if file.Extracted != "" {
			fmt.Fprintf(&b, "，文本 `%s`", file.Extracted)
		}
		if file.Warning != "" {
			fmt.Fprintf(&b, "，注意：%s", file.Warning)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## 读取约定\n\n")
	b.WriteString("- PDF：先读对应的 `*.layout.md`。其中 `x^{2}`、`S_{1}` 是上下标，`\\frac{1}{2}` 是竖排分数，`[原卷图 assets/fig-pN-M.jpg]` 是原卷里的一幅图（已裁成图片）。\n")
	b.WriteString("- 题目中的图形：在 items 的 `media` 里用 `[{\"path\":\"assets/fig-pN-M.jpg\",\"alt\":\"…\"}]` 引用 layout 里出现的原卷图，不要自己重画成可能失真的 SVG。\n")
	b.WriteString("- 表格用 Markdown 表格；公式用 LaTeX（`$...$` / `$$...$$`）；上下标必须写进公式，不能丢。\n")
	return os.WriteFile(filepath.Join(dir, "manifest.md"), []byte(b.String()), 0o600)
}

func listAssessmentWorkFiles(dir string) ([]map[string]any, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []map[string]any{}, nil
		}
		return nil, err
	}
	out := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		name := entry.Name()
		out = append(out, map[string]any{
			"name": name, "sizeBytes": info.Size(),
			"text": dshTextExtension(name) || strings.HasSuffix(strings.ToLower(name), ".md") || strings.HasSuffix(strings.ToLower(name), ".txt"),
		})
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"]) })
	return out, nil
}

func (s *Service) assessmentWorkList(ctx context.Context, examID string) (any, error) {
	if _, err := s.store.GetAssessment(ctx, examID); err != nil {
		return nil, err
	}
	dir, err := s.ensureAssessmentWorkDir(examID)
	if err != nil {
		return nil, err
	}
	files, err := listAssessmentWorkFiles(dir)
	if err != nil {
		return nil, err
	}
	return map[string]any{"examId": examID, "files": files}, nil
}

func rejectAssessmentPathSymlinks(dir, target string) error {
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return dshErr("invalid", "路径必须位于考试工作目录内")
	}
	current := dir
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			return storage.ErrNotFound
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return storage.ErrNotFound
		}
	}
	return nil
}

func (s *Service) assessmentWorkRead(ctx context.Context, examID, relPath string) (any, error) {
	if _, err := s.store.GetAssessment(ctx, examID); err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(s.store.AssessmentWorkDir(examID))
	if err != nil {
		return nil, err
	}
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") || filepath.IsAbs(relPath) {
		return nil, dshErr("invalid", "路径必须位于考试工作目录内")
	}
	target := filepath.Join(dir, filepath.FromSlash(cleaned))
	absolute, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if absolute != dir && !strings.HasPrefix(absolute, dir+string(os.PathSeparator)) {
		return nil, dshErr("invalid", "路径必须位于考试工作目录内")
	}
	if err := rejectAssessmentPathSymlinks(dir, absolute); err != nil {
		return nil, err
	}
	if info, statErr := os.Lstat(absolute); statErr != nil || info.IsDir() {
		return nil, storage.ErrNotFound
	}
	lower := strings.ToLower(cleaned)
	if strings.HasSuffix(lower, ".pdf") {
		value, loadErr := s.store.GetAssessment(ctx, examID)
		if loadErr != nil {
			return nil, loadErr
		}
		layout := cleaned + ".layout.md"
		for _, file := range value.Files {
			if file.Layout != "" && (file.Stored == cleaned || file.Layout == cleaned) {
				layout = file.Layout
				break
			}
		}
		layoutPath := filepath.Join(dir, filepath.FromSlash(layout))
		if strings.HasPrefix(layout, cleaned) || filepath.Base(layout) == layout {
			if data, readErr := os.ReadFile(layoutPath); readErr == nil {
				text := string(data)
				truncated := len(text) > assessmentWorkTextLimit
				if truncated {
					text = string([]byte(text)[:assessmentWorkTextLimit])
				}
				return map[string]any{"path": layout, "text": text, "truncated": truncated, "layout": true}, nil
			}
		}
		return nil, dshErr("invalid", "这份 PDF 还没有版面还原结果。请先在考试页面上传并等待「已还原版面」，再读取 "+cleaned+".layout.md；旧式文本抽取会丢公式，不可用于出题。")
	}
	if strings.HasSuffix(lower, ".docx") || strings.HasSuffix(lower, ".doc") {
		data, readErr := os.ReadFile(absolute)
		if readErr != nil {
			return nil, readErr
		}
		text, _, _, warning := extractTextForAssessment(cleaned, data)
		if warning != "" {
			return nil, dshErr("invalid", warning)
		}
		return map[string]any{"path": cleaned, "text": text, "truncated": len(text) >= assessmentWorkTextLimit}, nil
	}
	file, err := os.Open(absolute)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, assessmentWorkTextLimit))
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, dshErr("invalid", "该文件是二进制文件，请读取对应的 .txt 抽取文本或 PDF")
	}
	return map[string]any{"path": cleaned, "text": string(data), "truncated": len(data) >= assessmentWorkTextLimit}, nil
}

func assessmentReport(value exam.Assessment, attempt exam.AssessmentAttempt) map[string]any {
	results := make([]map[string]any, 0, len(value.Items))
	for _, item := range value.Items {
		grade, hasGrade := attempt.Grades[item.ID]
		if !hasGrade {
			grade = exam.AssessmentGrade{ItemID: item.ID, Max: item.Points}
		}
		public := item
		media := make([]exam.Media, 0, len(item.Media))
		for _, entry := range item.Media {
			if entry.URL != "" || entry.Path != "" {
				media = append(media, exam.Media{Path: firstNonEmpty(entry.Path, entry.URL), URL: entry.URL, Alt: entry.Alt, Caption: entry.Caption})
			}
		}
		if len(media) > 0 {
			public.Media = media
		} else {
			public.Media = nil
		}
		results = append(results, map[string]any{
			"item": public, "answer": attempt.Answers[item.ID], "grade": grade,
			"points": grade.Points, "max": item.Points,
		})
	}
	passed := value.PassScore > 0 && attempt.Score >= value.PassScore
	report := map[string]any{
		"exam": value, "attempt": attempt, "results": results,
		"score": attempt.Score, "maxScore": attempt.MaxScore, "passScore": value.PassScore,
		"passed": passed,
	}
	if attempt.Status == "grading_failed" {
		report["degraded"] = true
		report["notice"] = "智能体判卷未完成，已保留客观题自动评分，主观题待教师复核；可点击“重新判卷”重试。"
		// A failed grading run cannot be a pass. Subjective items are unscored.
		report["passed"] = false
	}
	return report
}

func (s *Service) assessmentStart(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(value.Items) == 0 {
		return nil, errors.New("this exam has no questions yet; generate or add questions before starting")
	}
	now := s.now()
	if existing, getErr := s.store.GetAssessmentAttempt(ctx, id); getErr == nil {
		if existing.Status == "in_progress" && existing.DeadlineAt != nil && !now.Before(*existing.DeadlineAt) {
			existing.AutoSubmitted = true
			existing.Status = "grading"
			submitted := now
			existing.SubmittedAt = &submitted
			if _, saveErr := s.store.SaveAssessmentAttempt(ctx, existing, now); saveErr != nil {
				return nil, saveErr
			}
			return s.assessmentSubmit(ctx, mustRaw(map[string]any{"examId": id}))
		}
		response := map[string]any{"ok": true, "attempt": existing}
		if existing.SubmittedAt != nil {
			response["exam"] = value
			response["report"] = assessmentReport(value, existing)
		} else {
			response["exam"] = sanitizeAssessmentForStudent(value)
		}
		return response, nil
	}
	if value.StartAt != nil && now.Before(*value.StartAt) {
		return nil, fmt.Errorf("exam has not started yet; it opens at %s", value.StartAt.Format(time.RFC3339))
	}
	deadline := now.Add(time.Duration(value.DurationMin) * time.Minute)
	if value.DeadlineAt != nil && value.DeadlineAt.Before(deadline) {
		deadline = *value.DeadlineAt
	}
	if !deadline.After(now) {
		return nil, errors.New("exam deadline has passed")
	}
	attempt := exam.AssessmentAttempt{
		ExamID: id, Status: "in_progress", StartedAt: &now, DeadlineAt: &deadline,
		Answers: map[string]any{}, MaxScore: value.TotalPoints, UpdatedAt: now,
	}
	saved, err := s.store.SaveAssessmentAttempt(ctx, attempt, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "exam": sanitizeAssessmentForStudent(value), "attempt": saved}, nil
}

func (s *Service) assessmentAnswer(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID   string `json:"examId"`
		ItemID   string `json:"itemId"`
		Answer   any    `json:"answer"`
		Response any    `json:"response"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	if attempt.Status != "in_progress" {
		return nil, errors.New("this exam has already been submitted")
	}
	value := request.Answer
	if value == nil {
		value = request.Response
	}
	now := s.now()
	if attempt.DeadlineAt != nil && !now.Before(*attempt.DeadlineAt) {
		attempt.Status = "grading"
		attempt.AutoSubmitted = true
		attempt.SubmittedAt = &now
		attempt.UpdatedAt = now
		if _, saveErr := s.store.SaveAssessmentAttempt(ctx, attempt, now); saveErr != nil {
			return nil, saveErr
		}
		_, gradeErr := s.assessmentGradeWithJob(ctx, id)
		if gradeErr != nil {
			return nil, gradeErr
		}
		return nil, errors.New("time is up; the exam was submitted automatically")
	}
	if attempt.Answers == nil {
		attempt.Answers = map[string]any{}
	}
	attempt.Answers[strings.TrimSpace(request.ItemID)] = value
	saved, err := s.store.SaveAssessmentAttempt(ctx, attempt, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "attempt": saved}, nil
}

func (s *Service) assessmentDeleteAttempt(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	if active := s.activeJobForCourse(id, "exam_grade"); active.ID != "" {
		return nil, errors.New("grading is still running for this attempt; cancel or wait for it before resetting")
	}
	if err := s.store.DeleteAssessmentAttempt(ctx, id); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// assessmentSubmit marks the attempt submitted and starts the agent grading
// job. It is idempotent: an existing graded report is returned directly.
func (s *Service) assessmentSubmit(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID  string         `json:"examId"`
		Answers map[string]any `json:"answers,omitempty"`
		Auto    bool           `json:"auto,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, id)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil, errors.New("start the exam before submitting")
		}
		return nil, err
	}
	if attempt.Status == "graded" {
		value, getErr := s.store.GetAssessment(ctx, id)
		if getErr != nil {
			return nil, getErr
		}
		return map[string]any{"ok": true, "exam": value, "attempt": attempt, "report": assessmentReport(value, attempt)}, nil
	}
	if attempt.SubmittedAt == nil {
		now := s.now()
		if attempt.Answers == nil {
			attempt.Answers = map[string]any{}
		}
		for itemID, answer := range request.Answers {
			attempt.Answers[itemID] = answer
		}
		attempt.AutoSubmitted = request.Auto || (attempt.DeadlineAt != nil && !now.Before(*attempt.DeadlineAt))
		attempt.Status = "grading"
		attempt.SubmittedAt = &now
		attempt.UpdatedAt = now
		if attempt.MaxScore == 0 {
			if value, getErr := s.store.GetAssessment(ctx, id); getErr == nil {
				attempt.MaxScore = value.TotalPoints
			}
		}
		if attempt, err = s.store.SaveAssessmentAttempt(ctx, attempt, now); err != nil {
			return nil, err
		}
	}
	return s.assessmentGradeWithJob(ctx, id)
}

// assessmentGradeWithJob starts (or resumes) the durable agent grading job for
// an already-submitted attempt. The agent reads the workdir and calls
// teacher.exam_submit_grades; if it only returns JSON, that is accepted too.
func (s *Service) assessmentGradeWithJob(ctx context.Context, examID string) (any, error) {
	// A page refresh or a retried submit must attach to the already running
	// grading job instead of starting a duplicate one.
	if active := s.activeJobForCourse(examID, "exam_grade"); active.ID != "" {
		return map[string]any{"ok": true, "job": active}, nil
	}
	return s.withGenericJob(ctx, "exam_grade", examID, map[string]any{"examId": examID}, 1, "智能体判卷中", func(jobCtx context.Context, tracker *jobTracker) (any, error) {
		return s.runAssessmentGrader(jobCtx, tracker, examID)
	})
}

func (s *Service) assessmentRegrade(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		ExamID string `json:"examId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	id, err := s.resolveAssessmentID(ctx, request.ExamID)
	if err != nil {
		return nil, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, id)
	if err != nil {
		return nil, err
	}
	if attempt.SubmittedAt == nil {
		return nil, errors.New("submit the exam before regrading")
	}
	attempt.Status = "grading"
	attempt.Error = ""
	attempt.GradedAt = nil
	attempt.Grades = nil
	attempt.Score = 0
	attempt.GradedBy = ""
	attempt.Feedback = ""
	if _, err := s.store.SaveAssessmentAttempt(ctx, attempt, s.now()); err != nil {
		return nil, err
	}
	return s.assessmentGradeWithJob(ctx, id)
}

func (s *Service) runAssessmentGrader(ctx context.Context, tracker *jobTracker, examID string) (any, error) {
	value, err := s.store.GetAssessment(ctx, examID)
	if err != nil {
		return nil, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, examID)
	if err != nil {
		return nil, err
	}
	if attempt.Status == "graded" {
		return map[string]any{"ok": true, "exam": value, "attempt": attempt, "report": assessmentReport(value, attempt)}, nil
	}
	dir, err := s.ensureAssessmentWorkDir(examID)
	if err != nil {
		return nil, err
	}
	if err := s.writeAssessmentGradingFiles(value, attempt, dir); err != nil {
		return nil, err
	}
	tracker.setPhase("grading", 0, 1, "智能体正在判卷")
	// Pre-fill objective answers deterministically before the agent runs. The
	// agent may review or refine every item, including partial credit on
	// subjective questions, and its persisted callback always wins.
	preGrades := assessmentObjectiveGrades(value, attempt)
	prompt := buildAssessmentGradingPrompt(value, attempt, preGrades)
	if s.hostCaller != nil {
		ctx = pluginruntime.WithHostCaller(ctx, s.hostCaller)
	}
	rawResult, runErr := pluginruntime.AgentRun(ctx, map[string]any{
		"system": assessmentGradingSystemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}, func(event pluginruntime.HostEvent) {
		if event.Event != "delta" {
			return
		}
		var delta struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(event.Data, &delta) != nil || delta.Text == "" {
			return
		}
		tracker.delta(delta.Text)
	})
	// The callback tool may have already persisted the grades while the agent
	// was running. Reload from storage so both paths share one result.
	latest, loadErr := s.store.GetAssessmentAttempt(ctx, examID)
	if loadErr == nil && latest.Status == "graded" {
		value, _ = s.store.GetAssessment(ctx, examID)
		return map[string]any{"ok": true, "exam": value, "attempt": latest, "report": assessmentReport(value, latest)}, nil
	}
	model := ""
	var text string
	fallback := false
	if runErr != nil {
		if !isAgentRunUnavailable(runErr) {
			return s.failAssessmentGrading(ctx, examID, value, attempt, preGrades, runErr)
		}
		fallback = true
		tracker.setPhase("grading", 0, 1, "未绑定 Agent，改用内置单轮模型判卷")
		chatPrompt := buildAssessmentGradingChatPrompt(value, attempt, preGrades)
		text, model, runErr = s.runAssessmentAgentChat(ctx, tracker, assessmentGradingChatSystemPrompt, chatPrompt)
		if runErr != nil {
			return s.failAssessmentGrading(ctx, examID, value, attempt, preGrades, fmt.Errorf("内置单轮模型判卷失败：%w", runErr))
		}
	} else {
		text, model = decodeAgentRunText(rawResult)
	}
	if strings.TrimSpace(text) != "" {
		if grades, feedback, parseErr := parseGradesFromAgentText(text, value); parseErr == nil && len(grades) > 0 {
			graded, saveErr := s.saveAssessmentGrades(ctx, examID, attempt.ID, grades, feedback, "agent")
			if saveErr != nil {
				return s.failAssessmentGrading(ctx, examID, value, attempt, preGrades, saveErr)
			}
			return map[string]any{"ok": true, "exam": value, "attempt": graded, "report": assessmentReport(value, graded), "model": model}, nil
		}
	}
	// The model turn completed but no tool call / parseable payload arrived.
	// Keep the submission and show deterministic objective results; subjective
	// items stay explicitly marked for review. The attempt remains retryable.
	cause := errors.New("智能体没有通过 exam_submit_grades 回写成绩，也没有返回可解析的成绩 JSON；答案已保留，可重试判卷")
	if fallback {
		cause = errors.New("内置单轮模型没有返回可解析的成绩 JSON；答案已保留，可重试判卷")
	}
	return s.failAssessmentGrading(ctx, examID, value, attempt, preGrades, cause)
}

// failAssessmentGrading builds the transparent fallback report instead of
// faking a complete agent grade. Objective items keep their deterministic
// score, every subjective item is marked needsReview, and the attempt stays in
// grading_failed so the learner can retry with assessment_regrade or
// assessment_submit. The job still fails, so callers surface the model error.
func (s *Service) failAssessmentGrading(ctx context.Context, examID string, value exam.Assessment, attempt exam.AssessmentAttempt, preGrades map[string]float64, cause error) (any, error) {
	if fallbackErr := s.saveAssessmentObjectiveFallback(ctx, examID, attempt.ID, preGrades, cause); fallbackErr != nil {
		// Persisting even the fallback failed. The attempt already holds the
		// learner's answers; mark it explicitly so the page never shows a fake score.
		s.failAssessmentAttempt(ctx, examID, cause)
	}
	if cause == nil {
		cause = errors.New("智能体判卷未完成，可重试判卷")
	}
	return nil, cause
}

func (s *Service) saveAssessmentObjectiveFallback(ctx context.Context, examID, attemptID string, preGrades map[string]float64, cause error) error {
	value, err := s.store.GetAssessment(ctx, examID)
	if err != nil {
		return err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, examID)
	if err != nil {
		return err
	}
	if attempt.Status == "graded" {
		return nil
	}
	if attemptID != "" && attempt.ID != attemptID {
		return storage.ErrNotFound
	}
	grades := make(map[string]exam.AssessmentGrade, len(value.Items))
	total := 0.0
	for _, item := range value.Items {
		isObjective := false
		switch item.Kind {
		case "choice", "multi", "order", "blank", "number":
			isObjective = true
		}
		if isObjective {
			points, ok := preGrades[item.ID]
			if !ok {
				points = 0
			}
			correct := points >= item.Points-0.0001
			partial := points > 0.0001 && points < item.Points-0.0001
			feedback := "模型判卷不可用，已保留客观题自动评分，请等待智能体重新判卷。"
			if correct {
				feedback = "模型判卷不可用，客观题自动判分为正确；请等待智能体重新判卷。"
			}
			grades[item.ID] = exam.AssessmentGrade{
				ItemID: item.ID, Points: points, Max: item.Points, Correct: correct, Partial: partial,
				Feedback: feedback, GradedBy: "auto",
			}
			total += points
			continue
		}
		grades[item.ID] = exam.AssessmentGrade{
			ItemID: item.ID, Points: 0, Max: item.Points,
			Feedback: "模型判卷不可用，本题尚未评分；答案已保留，请教师复核或重新判卷。", NeedsReview: true, GradedBy: "auto",
		}
	}
	now := s.now()
	attempt.Grades = grades
	attempt.Score = math.Round(total*100) / 100
	attempt.MaxScore = value.TotalPoints
	attempt.GradedBy = "auto"
	attempt.GradedAt = &now
	attempt.Status = "grading_failed"
	if cause != nil {
		attempt.Error = bounded(cause.Error(), 600)
	}
	if attempt.Feedback == "" {
		attempt.Feedback = "智能体判卷未完成。以下为客观题自动评分；主观题尚未评分并标记为待复核，请点击“重新判卷”重试。"
	}
	_, saveErr := s.store.SaveAssessmentAttempt(ctx, attempt, now)
	return saveErr
}

func (s *Service) failAssessmentAttempt(ctx context.Context, examID string, cause error) {
	attempt, err := s.store.GetAssessmentAttempt(ctx, examID)
	if err != nil || attempt.Status == "graded" {
		return
	}
	attempt.Status = "grading_failed"
	if cause != nil {
		attempt.Error = bounded(cause.Error(), 600)
	}
	_, _ = s.store.SaveAssessmentAttempt(ctx, attempt, s.now())
}

func (s *Service) writeAssessmentGradingFiles(value exam.Assessment, attempt exam.AssessmentAttempt, dir string) error {
	questions := make([]map[string]any, 0, len(value.Items))
	for _, item := range value.Items {
		questions = append(questions, map[string]any{
			"id": item.ID, "number": item.Number, "kind": item.Kind, "prompt": item.Prompt,
			"options": item.Options, "points": item.Points, "answer": item.Answer,
			"tolerance": item.Tolerance, "unit": item.Unit, "rubric": item.Rubric,
			"explanation": item.Explanation, "svg": item.SVG, "plot": item.Plot,
		})
	}
	writeJSON := func(name string, data any) error {
		encoded, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, name), encoded, 0o600)
	}
	if err := writeJSON("questions.json", map[string]any{"examId": value.ID, "title": value.Title, "totalPoints": value.TotalPoints, "items": questions}); err != nil {
		return err
	}
	if err := writeJSON("answers.json", map[string]any{"examId": value.ID, "attemptId": attempt.ID, "answers": attempt.Answers}); err != nil {
		return err
	}
	var guide strings.Builder
	fmt.Fprintf(&guide, "# 判卷任务\n\n考试：%s\n总分：%.2f\n\n", value.Title, value.TotalPoints)
	guide.WriteString("请阅读同目录的 questions.json、answers.json，并可用 teacher.exam_workdir_read 读取资料。\n\n")
	guide.WriteString("每道题的评分要点：\n")
	for _, item := range value.Items {
		fmt.Fprintf(&guide, "- %s（%s，%.2f 分）", item.ID, item.Kind, item.Points)
		if item.Explanation != "" {
			fmt.Fprintf(&guide, "：%s", item.Explanation)
		}
		guide.WriteString("\n")
	}
	return os.WriteFile(filepath.Join(dir, "grading.md"), []byte(guide.String()), 0o600)
}

func parseGradesFromAgentText(text string, value exam.Assessment) ([]exam.AssessmentGrade, string, error) {
	raw, err := extractJSONObject(text)
	if err != nil {
		return nil, "", err
	}
	grades, feedback, err := decodeGradesFlexibly(raw, value)
	if err != nil {
		return nil, feedback, err
	}
	if len(grades) == 0 {
		return nil, feedback, errors.New("no grades returned")
	}
	return grades, feedback, nil
}

// decodeGradesFlexibly reads the grading payload the way real models write it.
// Models commonly use {"itemId":"q-1","score":3,"comment":"..."} (score and
// comment) instead of the documented points/feedback, or omit feedback for
// full marks. Unmarshalling straight into exam.AssessmentGrade silently turned
// every score into 0 and every comment into "" — a correct paper was graded
// 0/120. Aliases are matched case-insensitively; points may be a number or a
// string like "3分" / "3/3"; itemId may be "q-3", "3" or number 3.
func decodeGradesFlexibly(raw []byte, value exam.Assessment) ([]exam.AssessmentGrade, string, error) {
	var payload struct {
		Grades   []map[string]json.RawMessage `json:"grades"`
		Results  []map[string]json.RawMessage `json:"results"`
		Feedback string                       `json:"feedback"`
		Summary  string                       `json:"summary"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, "", err
	}
	entries := payload.Grades
	if len(entries) == 0 {
		entries = payload.Results
	}
	feedback := strings.TrimSpace(payload.Feedback)
	if feedback == "" {
		feedback = strings.TrimSpace(payload.Summary)
	}
	if len(entries) == 0 {
		// A bare array: [{"itemId":...}, ...]
		var list []map[string]json.RawMessage
		if json.Unmarshal(raw, &list) == nil {
			entries = list
		}
	}
	byID := map[string]exam.AssessmentItem{}
	for _, item := range value.Items {
		byID[item.ID] = item
	}
	resolve := func(text string) (string, bool) {
		text = strings.TrimSpace(text)
		if text == "" {
			return "", false
		}
		if _, ok := byID[text]; ok {
			return text, true
		}
		lower := strings.ToLower(text)
		if _, ok := byID[lower]; ok {
			return lower, true
		}
		for _, prefix := range []string{"q-", "q_", "question-", "question_", "item-", "item_", "#"} {
			if strings.HasPrefix(lower, prefix) {
				candidate := "q-" + strings.TrimPrefix(lower, prefix)
				if _, ok := byID[candidate]; ok {
					return candidate, true
				}
			}
		}
		digits := strings.TrimRight(text, ".、） )")
		for _, prefix := range []string{"q-", "q_", "#", "第"} {
			digits = strings.TrimPrefix(digits, prefix)
		}
		digits = strings.TrimSuffix(digits, "题")
		if n, convErr := strconv.Atoi(strings.TrimSpace(digits)); convErr == nil {
			candidate := fmt.Sprintf("q-%d", n)
			if _, ok := byID[candidate]; ok {
				return candidate, true
			}
			for id, item := range byID {
				if item.Number == n {
					return id, true
				}
			}
		}
		return "", false
	}
	out := make([]exam.AssessmentGrade, 0, len(entries))
	for _, rawEntry := range entries {
		entry := make(map[string]json.RawMessage, len(rawEntry))
		for key, v := range rawEntry {
			entry[strings.ToLower(strings.TrimSpace(key))] = v
		}
		first := func(keys ...string) (json.RawMessage, bool) {
			for _, key := range keys {
				if v, ok := entry[key]; ok && len(v) > 0 && string(v) != "null" {
					return v, true
				}
			}
			return nil, false
		}
		text := func(keys ...string) string {
			for _, key := range keys {
				v, ok := entry[key]
				if !ok || len(v) == 0 {
					continue
				}
				var s string
				if json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
			return ""
		}
		idText := text("itemid", "item_id", "id", "qid", "questionid", "question_id", "number", "no", "index", "question")
		if idText == "" {
			if v, ok := first("itemid", "item_id", "id", "questionid", "question_id", "number", "no", "index"); ok {
				var num float64
				if json.Unmarshal(v, &num) == nil {
					idText = strconv.FormatFloat(num, 'f', -1, 64)
				}
			}
		}
		id, ok := resolve(idText)
		if !ok {
			continue
		}
		item := byID[id]
		pointsSet := false
		points := 0.0
		if v, ok := first("points", "point", "score", "marks", "mark", "grade", "awarded", "awardedpoints", "awarded_points", "value", "result"); ok {
			points, pointsSet = flexibleGradePoints(v)
		}
		correctFlag := false
		if v, ok := first("correct", "full", "fullmarks", "full_marks", "is_correct", "iscorrect"); ok {
			var flag bool
			if json.Unmarshal(v, &flag) == nil {
				correctFlag = flag
			}
		}
		if !pointsSet {
			if correctFlag {
				points = item.Points
			} else {
				points = 0
			}
		}
		feedbackText := text("feedback", "comment", "comments", "reason", "remark", "remarks", "note", "notes", "explanation", "analysis", "message")
		if feedbackText == "" && correctFlag && points >= item.Points-0.0001 {
			feedbackText = "回答正确，得满分。"
		}
		if feedbackText == "" {
			feedbackText = fmt.Sprintf("得分 %.2f / %.2f。", points, item.Points)
		}
		reference := text("reference", "referenceanswer", "reference_answer", "correctanswer", "correct_answer", "answer", "standardanswer", "modelanswer", "solution")
		grade := exam.AssessmentGrade{
			ItemID: id, Points: points, Max: item.Points, Feedback: feedbackText, Reference: reference,
			Correct: correctFlag || points >= item.Points-0.0001,
			Partial: points > 0.0001 && points < item.Points-0.0001,
		}
		if v, ok := first("keypoints", "key_points", "keypoints", "scoringpoints", "scoring_points", "criteria", "steps", "rubric"); ok {
			grade.KeyPoints = flexibleGradeStringList(v)
		}
		if v, ok := first("needsreview", "needs_review", "review", "flagged", "needreview"); ok {
			var flag bool
			if json.Unmarshal(v, &flag) == nil {
				grade.NeedsReview = flag
			}
		}
		out = append(out, grade)
	}
	return out, feedback, nil
}

// flexibleGradePoints reads a numeric score, a numeric string, "3分", "3/3"
// or {"score":3}.
func flexibleGradePoints(raw json.RawMessage) (float64, bool) {
	var num float64
	if json.Unmarshal(raw, &num) == nil {
		return num, true
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		text = strings.TrimSpace(text)
		if text == "" {
			return 0, false
		}
		// "3/3": award the numerator.
		if idx := strings.Index(text, "/"); idx > 0 {
			text = strings.TrimSpace(text[:idx])
		}
		text = strings.TrimSuffix(text, "分")
		text = strings.TrimSpace(strings.TrimLeft(text, "+"))
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f, true
		}
		return 0, false
	}
	var nested map[string]json.RawMessage
	if json.Unmarshal(raw, &nested) == nil {
		for _, key := range []string{"points", "point", "score", "marks", "value"} {
			if v, ok := nested[key]; ok {
				return flexibleGradePoints(v)
			}
		}
	}
	return 0, false
}

func flexibleGradeStringList(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		out := make([]string, 0, len(list))
		for _, entry := range list {
			if trimmed := strings.TrimSpace(entry); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && strings.TrimSpace(text) != "" {
		out := []string{}
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			line = strings.TrimSpace(strings.TrimLeft(line, "-*•·"))
			line = strings.TrimSpace(strings.TrimLeft(line, "0123456789.、)）"))
			if line != "" {
				out = append(out, line)
			}
		}
		return out
	}
	return nil
}

func (s *Service) saveAssessmentGrades(ctx context.Context, examID, attemptID string, grades []exam.AssessmentGrade, feedback, gradedBy string) (exam.AssessmentAttempt, error) {
	value, err := s.store.GetAssessment(ctx, examID)
	if err != nil {
		return exam.AssessmentAttempt{}, err
	}
	attempt, err := s.store.GetAssessmentAttempt(ctx, examID)
	if err != nil {
		return exam.AssessmentAttempt{}, err
	}
	if attemptID != "" && attempt.ID != attemptID {
		return exam.AssessmentAttempt{}, storage.ErrNotFound
	}
	items := map[string]exam.AssessmentItem{}
	for _, item := range value.Items {
		items[item.ID] = item
	}
	normalized := map[string]exam.AssessmentGrade{}
	for _, grade := range grades {
		itemID := strings.TrimSpace(grade.ItemID)
		item, ok := items[itemID]
		if !ok {
			continue
		}
		points := grade.Points
		if math.IsNaN(points) || math.IsInf(points, 0) {
			points = 0
		}
		if points < 0 {
			points = 0
		}
		if points > item.Points {
			points = item.Points
		}
		points = math.Round(points*100) / 100
		normalized[itemID] = exam.AssessmentGrade{
			ItemID: itemID, Points: points, Max: item.Points,
			Correct:  grade.Correct || points >= item.Points-0.0001,
			Partial:  grade.Partial || (points > 0.0001 && points < item.Points-0.0001),
			Feedback: strings.TrimSpace(grade.Feedback), Reference: strings.TrimSpace(grade.Reference),
			KeyPoints: grade.KeyPoints, NeedsReview: grade.NeedsReview, GradedBy: firstNonEmpty(gradedBy, grade.GradedBy, "agent"),
		}
	}
	total := 0.0
	for _, item := range value.Items {
		if grade, ok := normalized[item.ID]; ok {
			total += grade.Points
		}
	}
	// Grade every item the agent skipped as zero with an explicit review flag,
	// so the total always covers the entire paper.
	for _, item := range value.Items {
		if _, ok := normalized[item.ID]; ok {
			continue
		}
		normalized[item.ID] = exam.AssessmentGrade{
			ItemID: item.ID, Points: 0, Max: item.Points, NeedsReview: true,
			Feedback: "智能体未返回该题评分，请复核或重新判卷。", GradedBy: firstNonEmpty(gradedBy, "agent"),
		}
	}
	now := s.now()
	attempt.Grades = normalized
	attempt.Score = math.Round(total*100) / 100
	attempt.MaxScore = value.TotalPoints
	attempt.Feedback = strings.TrimSpace(feedback)
	attempt.GradedBy = firstNonEmpty(gradedBy, "agent")
	attempt.GradedAt = &now
	attempt.Status = "graded"
	attempt.Error = ""
	saved, err := s.store.SaveAssessmentAttempt(ctx, attempt, now)
	if err != nil {
		return exam.AssessmentAttempt{}, err
	}
	return saved, nil
}

func decodeAgentRunText(raw json.RawMessage) (string, string) {
	if len(raw) == 0 {
		return "", ""
	}
	var payload struct {
		Text  string `json:"text"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil {
		return payload.Text, payload.Model
	}
	return string(raw), ""
}

// assessmentObjectiveGrades computes deterministic grades for objective items
// (choice, multi, order, blank, number). Subjective items are left to the
// grading agent. These pre-grades let the agent focus on partial credit and
// feedback while keeping objective scoring exact.
func assessmentObjectiveGrades(value exam.Assessment, attempt exam.AssessmentAttempt) map[string]float64 {
	out := map[string]float64{}
	for _, item := range value.Items {
		switch item.Kind {
		case "choice":
			got := strings.ToUpper(strings.TrimSpace(fmt.Sprint(attempt.Answers[item.ID])))
			want := strings.ToUpper(strings.TrimSpace(fmt.Sprint(item.Answer)))
			if got != "" && got == want {
				out[item.ID] = item.Points
			} else {
				out[item.ID] = 0
			}
		case "multi":
			want := toStringSlice(item.Answer)
			got := toStringSlice(attempt.Answers[item.ID])
			wantSet := map[string]bool{}
			for _, entry := range want {
				wantSet[strings.ToUpper(entry)] = true
			}
			correct := 0
			for _, entry := range got {
				if wantSet[strings.ToUpper(entry)] {
					correct++
				}
			}
			if len(got) == len(want) && correct == len(want) && len(want) > 0 {
				out[item.ID] = item.Points
			} else if len(got) > 0 && len(want) > 0 {
				ratio := float64(correct) / float64(len(want))
				if correct < len(got) {
					ratio -= float64(len(got)-correct) * 0.25
				}
				if ratio < 0 {
					ratio = 0
				}
				out[item.ID] = math.Round(item.Points*ratio*100) / 100
			} else {
				out[item.ID] = 0
			}
		case "order":
			want := toStringSlice(item.Answer)
			got := toStringSlice(attempt.Answers[item.ID])
			if len(want) > 0 && strings.EqualFold(strings.Join(got, ","), strings.Join(want, ",")) {
				out[item.ID] = item.Points
			} else {
				out[item.ID] = 0
			}
		case "blank":
			accepted := toStringSlice(item.Answer)
			got := strings.ToLower(strings.TrimSpace(fmt.Sprint(attempt.Answers[item.ID])))
			matched := false
			for _, candidate := range accepted {
				if strings.TrimSpace(candidate) != "" && strings.EqualFold(strings.TrimSpace(candidate), got) {
					matched = true
					break
				}
			}
			if matched && got != "" {
				out[item.ID] = item.Points
			} else {
				out[item.ID] = 0
			}
		case "number":
			expected, okExpected := anyToFloat(item.Answer)
			got, okGot := anyToFloat(attempt.Answers[item.ID])
			if okExpected && okGot && math.Abs(got-expected) <= item.Tolerance+1e-9 {
				out[item.ID] = item.Points
			} else {
				out[item.ID] = 0
			}
		}
	}
	return out
}

func toStringSlice(value any) []string {
	switch v := value.(type) {
	case []string:
		out := make([]string, 0, len(v))
		for _, entry := range v {
			out = append(out, strings.TrimSpace(entry))
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, entry := range v {
			out = append(out, strings.TrimSpace(fmt.Sprint(entry)))
		}
		return out
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []string{strings.TrimSpace(v)}
	}
	return nil
}

func anyToFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(v, ",", "")), 64)
		return f, err == nil
	}
	return 0, false
}
