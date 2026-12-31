package service

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"ai_teacher_board/internal/course"
)

// A course document addresses its outline rows by position (ol-1-1-1,
// cpt-001, unt-1, lec-1-1), so the same Go id names different rows in
// different courses. Everything the DSH compatibility layer exposes or stores
// about an outline row is therefore scoped to its course: the DSH id is
// derived from both the course id and the Go id, keeping ids stable across
// saves and edits while never colliding between courses.
//
// The scope helper functions return the original id for empty course ids so
// unit tests and standalone calls without a course keep working.

func dshScopedHex(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:12])
}

func dshScopedGoID(prefix, courseID, goID string) string {
	courseID = strings.TrimSpace(courseID)
	goID = strings.TrimSpace(goID)
	if courseID == "" || goID == "" {
		return goID
	}
	return prefix + "-" + dshScopedHex(prefix, courseID, goID)
}

// dshOutlineID is the DSH id of one outline lesson inside a course.
func dshOutlineID(courseID, goOutlineID string) string {
	return dshID("outline", dshScopedGoID("ol", courseID, goOutlineID))
}

// dshOutlineKey is the Go-shaped key stored in dshCompatState maps for one
// outline lesson inside a course.
func dshOutlineKey(courseID, goOutlineID string) string {
	return dshScopedGoID("ol", courseID, goOutlineID)
}

// dshUnitDSHID is the DSH id of a unit (or planned skeleton unit).
func dshUnitDSHID(courseID, goUnitID string) string {
	return dshID("unit", dshScopedGoID("unt", courseID, goUnitID))
}

// dshLectureDSHID is the DSH id of a lecture inside a course.
func dshLectureDSHID(courseID, goLectureID string) string {
	return dshID("lecture", dshScopedGoID("lec", courseID, goLectureID))
}

// dshConceptKey is the storage key under concept_mastery for one concept of
// one course. It is Go-shaped so dshID("concept", key) round-trips to the DSH
// id the page shows for that concept.
func dshConceptKey(courseID, goConceptID string) string {
	return dshScopedGoID("cpt", courseID, goConceptID)
}

// dshConceptDSHID is the DSH id of one concept inside a course.
func dshConceptDSHID(courseID, goConceptID string) string {
	return dshID("concept", dshConceptKey(courseID, goConceptID))
}

// dshCompletedKey scopes a completed-lesson marker to its course. Older builds
// stored bare lesson ids in state.Completed, which let one course's completion
// mark lessons in every other course that reused the same positional id.
func dshCompletedKey(courseID, lessonKey string) string {
	return courseID + "\x00" + lessonKey
}

// dshIsCompleted reports whether a lesson was completed in this course.
// Markers are stored per course; bare legacy keys are ignored because they
// cannot be attributed to one course and leaked progress across courses.
func dshIsCompleted(state *dshCompatState, courseID, lessonKey, legacyKey string, hasLesson bool) bool {
	if state == nil || state.Completed == nil {
		return false
	}
	return state.Completed[dshCompletedKey(courseID, lessonKey)]
}

// dshLessonPosition reads the step index a learner last reached in one lesson
// of one course. Positions written before ids were course-scoped used the bare
// lesson id, so the legacy key is accepted as a fallback.
func dshLessonPosition(state *dshCompatState, courseID, lessonKey, legacyKey string) (int, bool) {
	if state == nil || state.Positions == nil {
		return 0, false
	}
	if pos, ok := state.Positions[courseID+"\x00"+lessonKey]; ok {
		return pos, true
	}
	if legacyKey != "" && legacyKey != lessonKey {
		if pos, ok := state.Positions[courseID+"\x00"+legacyKey]; ok {
			return pos, true
		}
	}
	return 0, false
}

// dshScopedConceptDSHID maps a concept_mastery key (already course-scoped, or
// a legacy unscoped "cpt-001") to the DSH id the page shows for it.
func dshScopedConceptDSHID(conceptKey string) string {
	return dshID("concept", conceptKey)
}

// dshPracticeConceptDSHID maps a concept id carried by a practice item or an
// exam item to the DSH id the page shows. Stored items may carry a bare Go id
// ("cpt-001", ambiguous across courses) or an already course-scoped id; both
// go through the same deterministic dshID so a scoped id round-trips.
func dshPracticeConceptDSHID(conceptID string) string {
	return dshID("concept", conceptID)
}

// dshPracticeSetOutlineKey maps the lesson id a practice set was generated
// against (outline entry id, attached lesson id, or DSH lesson id) to the
// course-scoped outline lesson id DSH exposes for practice-ready checks.
// Unknown ids are skipped so a stale set from an older outline never invents
// a ready marker on a lesson that no longer exists.
func dshPracticeSetOutlineKey(raw course.Course, lessonValue string) string {
	lessonValue = strings.TrimSpace(lessonValue)
	if lessonValue == "" {
		return ""
	}
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				switch {
				case entry.ID == lessonValue, dshOutlineKey(raw.ID, entry.ID) == lessonValue:
					return dshOutlineID(raw.ID, entry.ID)
				case entry.LessonID != "" && entry.LessonID == lessonValue:
					return dshOutlineID(raw.ID, entry.ID)
				case dshOutlineID(raw.ID, entry.ID) == lessonValue:
					return lessonValue
				case entry.LessonID != "" && dshOutlineID(raw.ID, entry.LessonID) == lessonValue:
					return dshOutlineID(raw.ID, entry.ID)
				}
			}
		}
	}
	return ""
}
