package course

import (
	"testing"
)

func TestNormalizeCourseAssignsStableOutlineIDs(t *testing.T) {
	value := Course{
		Title: "线性代数",
		Units: []Unit{{
			Title: "向量",
			Lectures: []Lecture{{
				Title: "基础",
				Lessons: []OutlineLesson{
					{Title: "线性组合"},
					{Title: "基与维数"},
				},
			}},
		}},
	}
	if err := value.Normalize(); err != nil {
		t.Fatal(err)
	}
	if got := value.TotalLessons(); got != 2 {
		t.Fatalf("TotalLessons() = %d, want 2", got)
	}
	if value.Units[0].ID != "unt-1" {
		t.Fatalf("unit ID = %q, want unt-1", value.Units[0].ID)
	}
	if value.Units[0].Lectures[0].Lessons[0].ID == value.Units[0].Lectures[0].Lessons[1].ID {
		t.Fatal("outline lesson IDs must be unique")
	}
}

func TestNormalizeCourseRejectsUnknownDepth(t *testing.T) {
	value := Course{
		Title: "课程",
		Units: []Unit{{
			Title: "单元",
			Lectures: []Lecture{{
				Title:   "讲",
				Lessons: []OutlineLesson{{Title: "课", Depth: "mystery"}},
			}},
		}},
	}
	if err := value.Normalize(); err == nil {
		t.Fatal("expected unknown depth to fail")
	}
}

func TestAttachLessonOnlyChangesMatchingOutline(t *testing.T) {
	value := Course{
		Title: "课程",
		Units: []Unit{{
			Title: "单元",
			Lectures: []Lecture{{
				Title:   "讲",
				Lessons: []OutlineLesson{{ID: "outline-1", Title: "课"}},
			}},
		}},
	}
	if !value.AttachLesson("outline-1", "les-1") {
		t.Fatal("expected matching outline lesson to be attached")
	}
	if got := value.Units[0].Lectures[0].Lessons[0].LessonID; got != "les-1" {
		t.Fatalf("lesson ID = %q, want les-1", got)
	}
	if value.AttachLesson("missing", "les-2") {
		t.Fatal("unexpected attachment for missing outline lesson")
	}
}
