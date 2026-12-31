package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"

	"ai_teacher_board/internal/course"
	storage "ai_teacher_board/internal/storage/sqlite"
)

var dshAllowedID = regexp.MustCompile(`^[a-z]{2,6}_[a-z0-9]{6,40}$`)

func dshPrefixForKind(kind string) string {
	switch kind {
	case "course":
		return "crs"
	case "lesson", "outline":
		return "les"
	case "unit":
		return "unt"
	case "lecture":
		return "lec"
	case "project":
		return "prj"
	case "concept":
		return "cpt"
	case "material":
		return "mat"
	case "job":
		return "job"
	case "thread":
		return "thd"
	case "short":
		return "sht"
	case "sheet":
		return "chs"
	case "deck":
		return "dck"
	case "exam":
		return "exm"
	case "paper":
		return "ppr"
	case "picture":
		return "pic"
	case "evidence":
		return "evd"
	case "aside":
		return "asd"
	case "folder":
		return "fld"
	case "note":
		return "nte"
	default:
		return ""
	}
}

// dshID converts a Go identifier into the DSH pattern prefix_[a-z0-9]{6,40}.
// Existing DSH-compatible IDs are kept untouched. Go's prefix-hex IDs become
// prefix_hex. Anything else gets a deterministic short hash under its prefix.
func dshID(kind, goID string) string {
	goID = strings.TrimSpace(goID)
	if goID == "" {
		return ""
	}
	if dshAllowedID.MatchString(goID) {
		return goID
	}
	prefix := dshPrefixForKind(kind)
	if prefix == "" {
		prefix = "id"
	}
	if trimmed := strings.TrimPrefix(goID, prefix+"-"); trimmed != goID && len(trimmed) >= 6 && len(trimmed) <= 40 && isLowerAlnum(trimmed) {
		return prefix + "_" + trimmed
	}
	if strings.HasPrefix(goID, prefix+"_") && len(goID) >= len(prefix)+7 {
		rest := goID[len(prefix)+1:]
		if len(rest) <= 40 && isLowerAlnum(rest) {
			return goID
		}
	}
	sum := sha256.Sum256([]byte(kind + "\x00" + goID))
	return prefix + "_" + hex.EncodeToString(sum[:12])
}

func isLowerAlnum(value string) bool {
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return value != ""
}

func dshDirectGoCandidates(kind, dshValue string) []string {
	prefix := dshPrefixForKind(kind)
	candidates := []string{dshValue}
	if prefix != "" && strings.HasPrefix(dshValue, prefix+"_") {
		candidates = append(candidates, prefix+"-"+strings.TrimPrefix(dshValue, prefix+"_"))
	}
	return candidates
}

// resolveGoID maps a DSH id back to the stored Go id. For deterministic hashes
// it scans the collection with the same dshID function, so IDs survive edits.
func (s *Service) resolveGoID(ctx context.Context, kind, dshValue string, exists func(string) (bool, error)) (string, bool) {
	dshValue = strings.TrimSpace(dshValue)
	if dshValue == "" {
		return "", false
	}
	for _, candidate := range dshDirectGoCandidates(kind, dshValue) {
		if ok, err := exists(candidate); err == nil && ok {
			return candidate, true
		}
	}
	return "", false
}

func (s *Service) resolveCourseID(ctx context.Context, value string) (string, error) {
	id, ok := s.resolveGoID(ctx, "course", value, func(candidate string) (bool, error) {
		_, err := s.store.GetCourse(ctx, candidate)
		return err == nil, nil
	})
	if ok {
		return id, nil
	}
	courses, err := s.store.ListCourses(ctx)
	if err != nil {
		return "", err
	}
	for _, item := range courses {
		if dshID("course", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

func (s *Service) resolveMaterialID(ctx context.Context, value string) (string, error) {
	id, ok := s.resolveGoID(ctx, "material", value, func(candidate string) (bool, error) {
		_, err := s.store.GetMaterial(ctx, candidate)
		return err == nil, nil
	})
	if ok {
		return id, nil
	}
	items, err := s.store.ListMaterials(ctx)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if dshID("material", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

func (s *Service) resolveLessonID(ctx context.Context, value string) (string, error) {
	id, ok := s.resolveGoID(ctx, "lesson", value, func(candidate string) (bool, error) {
		_, err := s.store.GetLesson(ctx, candidate)
		return err == nil, nil
	})
	if ok {
		return id, nil
	}
	items, err := s.store.ListLessons(ctx, "")
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if dshID("lesson", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

func (s *Service) resolveJobID(ctx context.Context, value string) (string, error) {
	id, ok := s.resolveGoID(ctx, "job", value, func(candidate string) (bool, error) {
		_, err := s.store.GetJob(ctx, candidate)
		return err == nil, nil
	})
	if ok {
		return id, nil
	}
	jobs, err := s.store.ListJobs(ctx, "", 200)
	if err != nil {
		return "", err
	}
	for _, item := range jobs {
		if dshID("job", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

func (s *Service) resolveExamID(ctx context.Context, value string) (string, error) {
	items, err := s.store.ListExams(ctx)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if item.ID == value || dshID("exam", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

func (s *Service) resolvePaperID(ctx context.Context, value string) (string, error) {
	id, ok := s.resolveGoID(ctx, "paper", value, func(candidate string) (bool, error) {
		_, err := s.store.GetPaper(ctx, candidate)
		return err == nil, nil
	})
	if ok {
		return id, nil
	}
	items, err := s.store.ListPapers(ctx, "")
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if dshID("paper", item.ID) == value {
			return item.ID, nil
		}
	}
	return "", storage.ErrNotFound
}

// dshUnitKey returns one deterministic DSH unit id. Skeleton units and the
// expanded units are paired by position so DSH's "unit written" marker works.
func dshUnitKey(raw course.Course, unit course.Unit, index int) string {
	if raw.Scope == "system" || raw.Settings.Size == "system" || len(raw.Skeleton) > 0 {
		if index >= 0 && index < len(raw.Skeleton) {
			return dshUnitDSHID(raw.ID, raw.Skeleton[index].ID)
		}
	}
	if unit.ID != "" {
		return dshUnitDSHID(raw.ID, unit.ID)
	}
	return dshUnitDSHID(raw.ID, "index-"+itoa(index+1))
}

func (s *Service) resolveUnitID(ctx context.Context, courseID, value string) (string, error) {
	raw, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return "", err
	}
	for index, unit := range raw.Units {
		if unit.ID == value || dshUnitKey(raw, unit, index) == value {
			return unit.ID, nil
		}
	}
	for index, planned := range raw.Skeleton {
		if planned.ID == value || dshUnitDSHID(raw.ID, planned.ID) == value {
			if index < len(raw.Units) {
				return raw.Units[index].ID, nil
			}
			return value, nil
		}
	}
	return "", storage.ErrNotFound
}

func (s *Service) resolveOutlineLesson(ctx context.Context, courseID, value string) (course.Course, int, int, int, error) {
	raw, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return raw, -1, -1, -1, err
	}
	for ui := range raw.Units {
		for li := range raw.Units[ui].Lectures {
			for oi, entry := range raw.Units[ui].Lectures[li].Lessons {
				if entry.ID == value || dshOutlineID(raw.ID, entry.ID) == value || dshID("outline", entry.ID) == value || (entry.LessonID != "" && (entry.LessonID == value || dshOutlineID(raw.ID, entry.LessonID) == value || dshID("lesson", entry.LessonID) == value)) {
					return raw, ui, li, oi, nil
				}
			}
		}
	}
	return raw, -1, -1, -1, storage.ErrNotFound
}

// resolveLessonRow accepts a course id plus a DSH lesson id that may refer to
// an outline lesson or to a generated lesson, returning the outline row.
func (s *Service) resolveLessonRow(ctx context.Context, courseID, lessonValue string) (course.Course, int, int, int, error) {
	raw, ui, li, oi, err := s.resolveOutlineLesson(ctx, courseID, lessonValue)
	if err == nil {
		return raw, ui, li, oi, nil
	}
	return raw, -1, -1, -1, err
}

func (s *Service) resolveConcept(ctx context.Context, courseID, value string) (course.Course, int, int, int, int, error) {
	raw, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return raw, -1, -1, -1, -1, err
	}
	for ui := range raw.Units {
		for li := range raw.Units[ui].Lectures {
			for oi, entry := range raw.Units[ui].Lectures[li].Lessons {
				for ci, concept := range entry.Concepts {
					if concept.ID == value || dshConceptDSHID(raw.ID, concept.ID) == value || dshID("concept", concept.ID) == value {
						return raw, ui, li, oi, ci, nil
					}
				}
			}
		}
	}
	return raw, -1, -1, -1, -1, storage.ErrNotFound
}

func (s *Service) findConceptLabel(raw course.Course, conceptID string) string {
	for _, unit := range raw.Units {
		for _, lecture := range unit.Lectures {
			for _, entry := range lecture.Lessons {
				for _, concept := range entry.Concepts {
					if concept.ID == conceptID || dshConceptDSHID(raw.ID, concept.ID) == conceptID || dshID("concept", concept.ID) == conceptID {
						return concept.Label
					}
				}
			}
		}
	}
	return conceptID
}

func (s *Service) resolveProject(ctx context.Context, courseID, value string) (course.Course, course.Project, error) {
	raw, err := s.store.GetCourse(ctx, courseID)
	if err != nil {
		return raw, course.Project{}, err
	}
	for _, project := range raw.Projects {
		if project.ID == value || dshID("project", project.ID) == value {
			return raw, project, nil
		}
	}
	return raw, course.Project{}, storage.ErrNotFound
}

func (s *Service) resolvePictureID(ctx context.Context, value string) (string, error) {
	state, err := s.getDSHState(ctx)
	if err != nil {
		return "", err
	}
	for id := range state.Pictures {
		if id == value || dshID("picture", id) == value {
			return id, nil
		}
	}
	return value, nil
}

func (s *Service) resolveStudyItemID(ctx context.Context, kinds []string, value string) (storage.StudyItem, error) {
	for _, kind := range kinds {
		items, err := s.store.ListStudyItems(ctx, kind)
		if err != nil {
			return storage.StudyItem{}, err
		}
		for _, item := range items {
			if item.ID == value || dshID(kind, item.ID) == value {
				return item, nil
			}
		}
	}
	if items, err := s.store.ListStudyItems(ctx, ""); err == nil {
		for _, item := range items {
			if item.ID == value {
				return item, nil
			}
		}
	}
	return storage.StudyItem{}, storage.ErrNotFound
}

func isNotFound(err error) bool { return errors.Is(err, storage.ErrNotFound) }
