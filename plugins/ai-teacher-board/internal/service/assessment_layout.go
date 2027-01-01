package service

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"ai_teacher_board/internal/exam"
)

// PDF layout transcription produced by the exam page (pdf.js in the browser).
//
// The authoring agent has no PDF viewer, so the page transcribes the uploaded
// PDF with pdf.js: per-glyph positions are turned back into formulas with
// super/subscripts (pdf-layout.js), and embedded figures are cropped from the
// rendered page into <workdir>/assets/. The raw PDF stays untouched in the work
// directory. The agent reads the .layout.md through teacher.exam_workdir_read;
// media.path on a question points at assets/<name> and is served back to the
// page (setup preview, sitting and report) through assessment/asset.

const (
	assessmentLayoutMaxBytes = 4 << 20
	assessmentAssetMaxBytes  = 512 << 10
	assessmentAssetReadMax   = 4 << 20
)

var assessmentAssetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,80}\.(?:jpg|jpeg|png|webp)$`)

// assessmentPDFFile returns the uploaded PDF record matching stored (the
// work-directory file name or the original display name).
func assessmentPDFFile(value exam.Assessment, stored string) (exam.AssessmentFile, bool) {
	stored = strings.TrimSpace(stored)
	for _, file := range value.Files {
		if file.Stored == stored || file.Name == stored {
			if file.Kind == "pdf" || strings.HasSuffix(strings.ToLower(file.Stored), ".pdf") {
				return file, true
			}
			return exam.AssessmentFile{}, false
		}
	}
	return exam.AssessmentFile{}, false
}

func cleanAssessmentAssetName(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimPrefix(name, "assets/")
	if !assessmentAssetName.MatchString(name) {
		return "", dshErr("invalid", "图形文件名不合法")
	}
	return name, nil
}

// dshAssessmentFilePart streams one PDF range as base64, the same transport
// the library's page reader uses (material/original-part).
func (s *Service) dshAssessmentFilePart(ctx context.Context, payload map[string]any) (any, error) {
	id, err := s.resolveAssessmentID(ctx, dshString(payload, "examId"))
	if err != nil {
		return nil, dshErr("not-found", "考试不存在或已被删除")
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	file, ok := assessmentPDFFile(value, dshString(payload, "stored"))
	if !ok {
		return nil, dshErr("not-found", "该 PDF 不在本次考试的上传资料中")
	}
	dir, err := filepath.Abs(s.store.AssessmentWorkDir(id))
	if err != nil {
		return nil, err
	}
	target := filepath.Join(dir, filepath.Base(file.Stored))
	info, statErr := os.Lstat(target)
	if statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, storageNotFound()
	}
	total := info.Size()
	from := dshInt64(payload, "from")
	to := dshInt64(payload, "to")
	if from < 0 {
		from = 0
	}
	if to <= from {
		to = from + originalPartDefault
	}
	if to > total {
		to = total
	}
	if from >= total {
		return map[string]any{"data": "", "from": from, "to": from, "total": total, "mime": "application/pdf"}, nil
	}
	if to-from > originalPartMax {
		to = from + originalPartMax
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, err
	}
	buf := make([]byte, to-from)
	if _, err := io.ReadFull(f, buf); err != nil {
		return nil, err
	}
	return map[string]any{
		"data": dshEncodeBase64(buf), "from": from, "to": from + int64(len(buf)),
		"total": total, "mime": "application/pdf",
	}, nil
}

func storageNotFound() error { return dshErr("not-found", "文件不存在或已被移除") }

// dshAssessmentSaveLayout stores the layout transcript next to the PDF and
// records it on the exam file so prompts and workdir reads pick it up.
func (s *Service) dshAssessmentSaveLayout(ctx context.Context, payload map[string]any) (any, error) {
	id, err := s.resolveAssessmentID(ctx, dshString(payload, "examId"))
	if err != nil {
		return nil, dshErr("not-found", "考试不存在或已被删除")
	}
	value, err := s.store.GetAssessment(ctx, id)
	if err != nil {
		return nil, err
	}
	if attempt, attemptErr := s.store.GetAssessmentAttempt(ctx, id); attemptErr == nil && (attempt.SubmittedAt != nil || attempt.Status == "in_progress" || attempt.Status == "grading") {
		return nil, dshErr("invalid", "考试已开始或已交卷，不能再重写资料版面")
	}
	file, ok := assessmentPDFFile(value, dshString(payload, "stored"))
	if !ok {
		return nil, dshErr("not-found", "该 PDF 不在本次考试的上传资料中")
	}
	text := strings.TrimSpace(dshString(payload, "text"))
	if text == "" {
		return nil, dshErr("invalid", "版面还原结果为空")
	}
	if len(text) > assessmentLayoutMaxBytes {
		return nil, dshErr("too-large", "版面还原结果过大")
	}
	dir, err := s.ensureAssessmentWorkDir(id)
	if err != nil {
		return nil, err
	}
	layoutName := file.Stored + ".layout.md"
	if err := writeFileAtomic(filepath.Join(dir, layoutName), []byte(text+"\n")); err != nil {
		return nil, err
	}
	updatedFile := file
	updatedFile.Layout = layoutName
	updatedFile.Extracted = ""
	if strings.TrimSpace(text) != "" {
		updatedFile.Warning = ""
	}
	for i := range value.Files {
		if value.Files[i].Stored == file.Stored {
			value.Files[i] = updatedFile
			break
		}
	}
	if _, err := s.store.UpdateAssessment(ctx, value, s.now()); err != nil {
		return nil, err
	}
	_ = s.writeAssessmentWorkManifest(value)
	return map[string]any{"ok": true, "file": updatedFile, "layout": layoutName, "bytes": len(text)}, nil
}

func (s *Service) assessmentAssetsDir(examID string) (string, error) {
	dir, err := s.ensureAssessmentWorkDir(examID)
	if err != nil {
		return "", err
	}
	assets := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assets, 0o700); err != nil {
		return "", err
	}
	return assets, nil
}

// dshAssessmentSaveAsset stores one original figure cropped from a PDF page.
// Each call carries a single JPEG/PNG under assessmentAssetMaxBytes so the
// base64 request stays below the platform bridge's 1 MiB cap.
func (s *Service) dshAssessmentSaveAsset(ctx context.Context, payload map[string]any) (any, error) {
	id, err := s.resolveAssessmentID(ctx, dshString(payload, "examId"))
	if err != nil {
		return nil, dshErr("not-found", "考试不存在或已被删除")
	}
	if attempt, attemptErr := s.store.GetAssessmentAttempt(ctx, id); attemptErr == nil && (attempt.SubmittedAt != nil || attempt.Status == "in_progress" || attempt.Status == "grading") {
		return nil, dshErr("invalid", "考试已开始或已交卷，不能再写入图形")
	}
	name, err := cleanAssessmentAssetName(dshString(payload, "name"))
	if err != nil {
		return nil, err
	}
	data, err := dshDecodeBase64(dshString(payload, "base64"))
	if err != nil || len(data) == 0 {
		return nil, dshErr("invalid", "图形数据不是有效的 base64")
	}
	if len(data) > assessmentAssetMaxBytes {
		return nil, dshErr("too-large", "单张原卷图形超过 512 KB 上限")
	}
	assets, err := s.assessmentAssetsDir(id)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(assets, name), data); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "path": "assets/" + name, "bytes": len(data)}, nil
}

// bindAssessmentItemAssets keeps only media references that point at figures
// really stored in <workdir>/assets/. Model output is untrusted: absolute
// paths, URL schemes and ../ are dropped rather than persisted. When items
// reference figures a template such as "assets/fig-p2-1.jpg" was not stripped
// to "fig-p2-1.jpg" (already handled by cleanAssessmentAssetName).
func bindAssessmentItemAssets(value exam.Assessment, workDir string, items []exam.AssessmentItem) error {
	if strings.TrimSpace(workDir) == "" || len(items) == 0 {
		return nil
	}
	dir, err := filepath.Abs(workDir)
	if err != nil {
		return err
	}
	marker := regexp.MustCompile(`\[原卷图\s+(assets/[A-Za-z0-9._-]+)\]`)
	for i := range items {
		if len(items[i].Media) == 0 {
			continue
		}
		var markers map[string]bool
		kept := make([]exam.Media, 0, len(items[i].Media))
		for _, media := range items[i].Media {
			name, nameErr := cleanAssessmentAssetName(firstNonEmpty(media.Path, media.URL))
			if nameErr != nil {
				continue
			}
			if markers == nil {
				markers = map[string]bool{}
				for _, file := range value.Files {
					if file.Layout == "" {
						continue
					}
					data, readErr := os.ReadFile(filepath.Join(dir, filepath.Base(file.Layout)))
					if readErr != nil {
						continue
					}
					for _, match := range marker.FindAllStringSubmatch(string(data), -1) {
						markers[match[1]] = true
					}
				}
			}
			if !markers["assets/"+name] {
				continue
			}
			target := filepath.Join(dir, "assets", name)
			if info, statErr := os.Lstat(target); statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			} else {
				_ = info
			}
			kept = append(kept, exam.Media{Path: "assets/" + name, Alt: strings.TrimSpace(media.Alt), Caption: strings.TrimSpace(media.Caption)})
		}
		items[i].Media = kept
	}
	return nil
}

// dshAssessmentAsset returns one stored original figure as base64 for <img>.
func (s *Service) dshAssessmentAsset(ctx context.Context, payload map[string]any) (any, error) {
	id, err := s.resolveAssessmentID(ctx, dshString(payload, "examId"))
	if err != nil {
		return nil, dshErr("not-found", "考试不存在或已被删除")
	}
	name, err := cleanAssessmentAssetName(dshString(payload, "name"))
	if err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(s.store.AssessmentWorkDir(id))
	if err != nil {
		return nil, err
	}
	target := filepath.Join(dir, "assets", name)
	info, statErr := os.Lstat(target)
	if statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, storageNotFound()
	}
	if info.Size() > assessmentAssetReadMax {
		return nil, dshErr("too-large", "图形文件过大")
	}
	if err := rejectAssessmentPathSymlinks(dir, target); err != nil {
		return nil, storageNotFound()
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	mime := "image/jpeg"
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		mime = "image/png"
	case ".webp":
		mime = "image/webp"
	}
	return map[string]any{"data": dshEncodeBase64(data), "mime": mime, "bytes": len(data), "path": "assets/" + name}, nil
}
