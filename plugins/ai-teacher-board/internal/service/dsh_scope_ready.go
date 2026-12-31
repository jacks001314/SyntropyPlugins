package service

import (
	"context"
	"strings"

	"ai_teacher_board/internal/course"
	"ai_teacher_board/internal/mastery"
)

// dshPracticeReady lists the outline lesson ids that already have a practice
// set, the same "ready" array DSH's course/get exposes for practice.
func (s *Service) dshPracticeReady(ctx context.Context, raw course.Course) []any {
	out := make([]any, 0)
	sets, err := s.store.ListPracticeSets(ctx)
	if err != nil {
		return out
	}
	ready := map[string]bool{}
	for _, set := range sets {
		if set.CourseID != raw.ID || len(set.Items) == 0 || strings.TrimSpace(set.LessonID) == "" {
			continue
		}
		if key := dshPracticeSetOutlineKey(raw, set.LessonID); key != "" {
			ready[key] = true
		}
	}
	seen := map[string]bool{}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				key := dshOutlineID(raw.ID, entry.ID)
				if !ready[key] || seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	return out
}

// dshCourseMasteryStates returns the mastery states that belong to one course.
// concept_mastery keys are course-scoped since issue #41, so states written by
// other courses never count toward this course's recommendation.
func (s *Service) dshCourseMasteryStates(ctx context.Context, courseID string) []mastery.State {
	all, err := s.store.ListMastery(ctx)
	if err != nil {
		return nil
	}
	raw, courseErr := s.store.GetCourse(ctx, courseID)
	if courseErr != nil {
		return nil
	}
	known := map[string]bool{}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				for _, concept := range entry.Concepts {
					known[dshConceptKey(courseID, concept.ID)] = true
				}
			}
		}
	}
	if len(known) == 0 {
		return nil
	}
	out := make([]mastery.State, 0, len(known))
	for _, item := range all {
		if known[item.ConceptID] {
			out = append(out, item)
		}
	}
	return out
}
