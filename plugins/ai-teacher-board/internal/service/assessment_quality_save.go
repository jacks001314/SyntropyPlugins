package service

import (
	"context"

	"ai_teacher_board/internal/exam"
)

// repairAndSaveAssessment runs the reference-answer/rubric repair pass over
// an authored paper and persists the result. The paper is already saved with
// status ready; the repair only improves written-response pedagogy fields and
// never touches prompts, options, points, media or the question count. A
// failure of the repair pass keeps the original paper intact.
func (s *Service) repairAndSaveAssessment(ctx context.Context, tracker *jobTracker, value exam.Assessment) (exam.Assessment, map[string]any) {
	items := append([]exam.AssessmentItem(nil), value.Items...)
	repaired, report := s.repairAssessmentQuality(ctx, tracker, items, value.Title)
	remaining, _ := report["remaining"].([]string)
	if len(remaining) == 0 && report["found"] == 0 {
		return value, report
	}
	value.Items = repaired
	value.TotalPoints = assessmentTotalPoints(repaired)
	if _, err := s.store.UpdateAssessment(ctx, value, s.now()); err != nil {
		report["saveError"] = err.Error()
		return value, report
	}
	_ = writeAssessmentItemsBackup(value, s.store.AssessmentWorkDir(value.ID))
	_ = s.writeAssessmentWorkManifest(value)
	return value, report
}
