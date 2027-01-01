package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"ai_teacher_board/internal/exam"
)

// dshAssessmentEndpoint exposes the standalone exam system to the ported
// aha-tutor frontend through the single teacher.dsh app gateway. Payloads use
// the same Go method names for ids (examId) and plain JSON values for fields.
func (s *Service) dshAssessmentEndpoint(ctx context.Context, endpoint string, payload map[string]any) (any, error) {
	switch endpoint {
	case "assessment/list":
		result, err := s.dshCallGo(ctx, "teacher.assessment_list", map[string]any{})
		if err != nil {
			return nil, err
		}
		object := dshMap(result)
		list := make([]any, 0)
		for _, item := range dshSlice(object["exams"]) {
			row := dshMap(item)
			if row == nil {
				continue
			}
			row["id"] = dshID("exam", dshString(row, "id"))
			row["courseId"] = dshID("course", dshString(row, "courseId"))
			list = append(list, row)
		}
		return map[string]any{"exams": list, "count": len(list)}, nil
	case "assessment/get":
		result, err := s.dshCallGo(ctx, "teacher.assessment_get", map[string]any{"examId": dshString(payload, "examId")})
		if err != nil {
			return nil, err
		}
		view := dshAssessmentView(dshMap(result))
		if report := dshMap(view["report"]); report != nil {
			view["report"] = dshAssessmentReportView(report)
		}
		if attempt := dshMap(view["attempt"]); attempt != nil && dshString(attempt, "status") == "grading_failed" {
			view["degraded"] = true
		}
		return view, nil
	case "assessment/create":
		result, err := s.dshCallGo(ctx, "teacher.assessment_create", payload)
		if err != nil {
			return nil, err
		}
		return dshAssessmentMutationView(dshMap(result)), nil
	case "assessment/update":
		result, err := s.dshCallGo(ctx, "teacher.assessment_update", payload)
		if err != nil {
			return nil, err
		}
		return dshAssessmentView(dshMap(result)), nil
	case "assessment/delete", "assessment/remove":
		return s.dshCallGo(ctx, "teacher.assessment_delete", map[string]any{"examId": dshString(payload, "examId")})
	case "assessment/generate":
		// Uploaded papers are always processed in full: ignore any count,
		// focus, difficulty or kind filters when the exam has source files,
		// even if an older client still sends them.
		request := map[string]any{"examId": dshString(payload, "examId")}
		hasDocuments := false
		if id, resolveErr := s.resolveAssessmentID(ctx, dshString(payload, "examId")); resolveErr == nil {
			if value, getErr := s.store.GetAssessment(ctx, id); getErr == nil && len(value.Files) > 0 {
				hasDocuments = true
			}
		}
		if count := dshInt(payload, "count"); count > 0 && !hasDocuments {
			request["count"] = count
		}
		if focus := strings.TrimSpace(dshString(payload, "focus")); focus != "" && !hasDocuments {
			request["focus"] = focus
		}
		if difficulty := strings.TrimSpace(dshString(payload, "difficulty")); difficulty != "" && !hasDocuments {
			request["difficulty"] = difficulty
		}
		if kinds := dshStrings(payload["kinds"]); len(kinds) > 0 && !hasDocuments {
			request["kinds"] = kinds
		}
		if options := dshMap(payload["options"]); len(options) > 0 && !hasDocuments {
			request["options"] = options
		}
		response, err := s.callTeacher(ctx, "teacher.assessment_generate", request)
		if err != nil {
			return nil, err
		}
		return s.dshAssessmentJob(ctx, response, "assessment/generate", dshAssessmentResultView)
	case "assessment/start":
		result, err := s.dshCallGo(ctx, "teacher.assessment_start", map[string]any{"examId": dshString(payload, "examId")})
		if err != nil {
			return nil, err
		}
		return dshAssessmentView(dshMap(result)), nil
	case "assessment/answer":
		request := map[string]any{
			"examId": dshString(payload, "examId"),
			"itemId": dshString(payload, "itemId"),
			"answer": payload["answer"],
		}
		if request["answer"] == nil {
			request["answer"] = payload["response"]
		}
		return s.dshCallGo(ctx, "teacher.assessment_answer", request)
	case "assessment/submit":
		request := map[string]any{"examId": dshString(payload, "examId")}
		if answers := dshMap(payload["answers"]); len(answers) > 0 {
			request["answers"] = answers
		}
		if dshBool(payload, "auto") {
			request["auto"] = true
		}
		response, err := s.callTeacher(ctx, "teacher.assessment_submit", request)
		if err != nil {
			return nil, err
		}
		return s.dshAssessmentJob(ctx, response, "assessment/submit", dshAssessmentResultView)
	case "assessment/regrade":
		response, err := s.callTeacher(ctx, "teacher.assessment_regrade", map[string]any{"examId": dshString(payload, "examId")})
		if err != nil {
			return nil, err
		}
		return s.dshAssessmentJob(ctx, response, "assessment/regrade", dshAssessmentResultView)
	case "assessment/reset":
		return s.dshCallGo(ctx, "teacher.assessment_reset", map[string]any{"examId": dshString(payload, "examId")})
	case "assessment/file-part":
		return s.dshAssessmentFilePart(ctx, payload)
	case "assessment/save-layout":
		return s.dshAssessmentSaveLayout(ctx, payload)
	case "assessment/save-asset":
		return s.dshAssessmentSaveAsset(ctx, payload)
	case "assessment/asset":
		return s.dshAssessmentAsset(ctx, payload)
	}
	return nil, dshUnsupported(endpoint)
}

// dshCallGo calls a Go method and returns its raw object result. Method
// errors become aha-tutor errors with their readable message intact.
func (s *Service) dshCallGo(ctx context.Context, method string, params any) (any, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	result, err := s.Handle(ctx, method, raw)
	if err != nil {
		return nil, dshErr(dshCodeForError(err), err.Error())
	}
	object := dshMap(result)
	if object == nil {
		return result, nil
	}
	if ok, has := object["ok"].(bool); has && !ok {
		message, _ := object["error"].(string)
		if strings.TrimSpace(message) == "" {
			message = "考试操作失败"
		}
		return nil, dshErr("failed", message)
	}
	return object, nil
}

func (s *Service) dshAssessmentSummary(value exam.Assessment) map[string]any {
	return map[string]any{
		"id": dshID("exam", value.ID), "title": value.Title, "source": value.Source,
		"status": value.Status, "questionCount": len(value.Items), "totalPoints": value.TotalPoints,
		"durationMinutes": value.DurationMin, "passScore": value.PassScore,
	}
}

var _ = fmt.Sprintf

// dshAssessmentView converts Go-shaped assessment payloads to the DSH id
// convention while leaving attempt progress untouched (the frontend uses the
// raw exam id in subsequent calls, which the resolver accepts in both forms).
func dshAssessmentView(object map[string]any) map[string]any {
	if object == nil {
		return nil
	}
	ifExam := dshMap(object["exam"])
	if ifExam != nil {
		ifExam["id"] = dshID("exam", dshString(ifExam, "id"))
		ifExam["courseId"] = dshID("course", dshString(ifExam, "courseId"))
		object["exam"] = ifExam
	}
	ifAttempt := dshMap(object["attempt"])
	if ifAttempt != nil {
		ifAttempt["examId"] = dshID("exam", dshString(ifAttempt, "examId"))
		object["attempt"] = ifAttempt
	}
	ifReport := dshMap(object["report"])
	if ifReport != nil {
		if ifExam != nil {
			ifReport["exam"] = ifExam
		}
		if reportExam := dshMap(ifReport["exam"]); reportExam != nil {
			reportExam["id"] = dshID("exam", dshString(reportExam, "id"))
			reportExam["courseId"] = dshID("course", dshString(reportExam, "courseId"))
			ifReport["exam"] = reportExam
		}
		if reportAttempt := dshMap(ifReport["attempt"]); reportAttempt != nil {
			reportAttempt["examId"] = dshID("exam", dshString(reportAttempt, "examId"))
			ifReport["attempt"] = reportAttempt
		}
		object["report"] = ifReport
	}
	return object
}

// dshAssessmentMutationView converts the {exam} returned by create/update/start
// into the DSH id convention. Those Go handlers return the exam directly rather
// than under a nested view, so they need the same id mapping as assessment/get.
func dshAssessmentMutationView(object map[string]any) map[string]any {
	if object == nil {
		return nil
	}
	if exam := dshMap(object["exam"]); exam != nil {
		exam["id"] = dshID("exam", dshString(exam, "id"))
		exam["courseId"] = dshID("course", dshString(exam, "courseId"))
		object["exam"] = exam
	}
	return object
}

// dshAssessmentJob normalises the Go job response to the DSH polling shape.
// When the Go call returns an explicit ok:false envelope (for example a
// grading failure with a background retry recommendation), the DSH caller
// receives a typed error instead of a completed job carrying stale data.
func (s *Service) dshAssessmentJob(ctx context.Context, response map[string]any, kind string, transform func(any) any) (any, error) {
	if response != nil {
		if ok, has := response["ok"].(bool); has && !ok {
			message := strings.TrimSpace(dshString(response, "error"))
			if message == "" {
				message = "考试任务失败"
			}
			return nil, dshErr("failed", message)
		}
	}
	return s.dshJobOrCompleted(ctx, response, kind, transform)
}

// dshAssessmentResultView turns a persisted exam_generate / exam_grade job
// result into the object the exam pages need after a refresh. The generic
// job poller also calls this for persisted results of these kinds.
func dshAssessmentResultView(raw any) any {
	object := dshMap(raw)
	if object == nil {
		return raw
	}
	if mirror := dshMap(object["fallbackReport"]); mirror != nil {
		object["fallbackReport"] = dshAssessmentReportView(mirror)
	}
	if exam := dshMap(object["exam"]); exam != nil {
		exam["id"] = dshID("exam", dshString(exam, "id"))
		exam["courseId"] = dshID("course", dshString(exam, "courseId"))
		object["exam"] = exam
	}
	if attempt := dshMap(object["attempt"]); attempt != nil {
		attempt["examId"] = dshID("exam", dshString(attempt, "examId"))
		object["attempt"] = attempt
	}
	report := dshMap(object["report"])
	if report == nil {
		if mirror := dshMap(object["fallbackReport"]); mirror != nil {
			report = mirror
		}
	}
	if report != nil {
		if exam := dshMap(report["exam"]); exam != nil {
			exam["id"] = dshID("exam", dshString(exam, "id"))
			exam["courseId"] = dshID("course", dshString(exam, "courseId"))
			report["exam"] = exam
		}
		if attempt := dshMap(report["attempt"]); attempt != nil {
			attempt["examId"] = dshID("exam", dshString(attempt, "examId"))
			report["attempt"] = attempt
		}
		if results := dshSlice(report["results"]); len(results) > 0 {
			report["results"] = dshAssessmentResultsView(results)
			object["results"] = report["results"]
		}
		if strings.TrimSpace(dshString(report, "notice")) != "" {
			object["degraded"] = true
			object["notice"] = dshString(report, "notice")
		}
		if _, has := object["report"]; !has {
			object["fallbackReport"] = report
		} else {
			object["report"] = report
		}
	}
	if attempt := dshMap(object["attempt"]); attempt != nil && dshString(attempt, "status") == "grading_failed" {
		object["degraded"] = true
	}
	return object
}

func dshAssessmentResultsView(results []any) []any {
	out := make([]any, 0, len(results))
	for _, entry := range results {
		item := dshMap(entry)
		if item == nil {
			out = append(out, entry)
			continue
		}
		if media := dshSlice(item["media"]); len(media) > 0 {
			mapped := make([]any, 0, len(media))
			for _, raw := range media {
				m := dshMap(raw)
				if m == nil {
					mapped = append(mapped, raw)
					continue
				}
				mapped = append(mapped, map[string]any{
					"url": dshString(m, "url"), "path": firstNonEmpty(dshString(m, "path"), dshString(m, "url")),
					"alt": dshString(m, "alt"), "caption": dshString(m, "caption"),
				})
			}
			item["media"] = mapped
		}
		out = append(out, item)
	}
	return out
}

func dshAssessmentReportView(report map[string]any) map[string]any {
	if report == nil {
		return nil
	}
	if exam := dshMap(report["exam"]); exam != nil {
		exam["id"] = dshID("exam", dshString(exam, "id"))
		exam["courseId"] = dshID("course", dshString(exam, "courseId"))
		report["exam"] = exam
	}
	if attempt := dshMap(report["attempt"]); attempt != nil {
		attempt["examId"] = dshID("exam", dshString(attempt, "examId"))
		report["attempt"] = attempt
	}
	if results := dshSlice(report["results"]); len(results) > 0 {
		report["results"] = dshAssessmentResultsView(results)
	}
	return report
}
