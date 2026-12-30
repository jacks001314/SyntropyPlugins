package lesson

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSampleParsesAndNormalizes(t *testing.T) {
	value, err := Sample()
	if err != nil {
		t.Fatal(err)
	}
	if len(value.Steps) != 5 || value.CourseTitle != "初中几何" || value.UnitTitle != "三角形" {
		t.Fatalf("unexpected sample: %#v", value)
	}
	if value.Steps[1].Ops[0].Type != "svg" || value.Steps[3].Check == nil || value.Steps[3].Check.Kind != "number" {
		t.Fatalf("operations or checks did not normalize: %#v", value.Steps)
	}
	if value.SourceFormat != "syntropy.ai-teacher-board/structured-v1" {
		t.Fatalf("source format = %q", value.SourceFormat)
	}
}

func TestGradeKinds(t *testing.T) {
	choice := Check{Kind: "choice", Options: []string{"直接相加", "平方和", "相减"}, Answer: 1.0}
	if result := Grade(choice, 0); result.Correct {
		t.Fatal("wrong choice accepted")
	}
	if result := Grade(choice, 1); !result.Correct {
		t.Fatalf("choice index rejected: %#v", result)
	}
	if result := Grade(choice, "B"); !result.Correct {
		t.Fatalf("choice letter rejected: %#v", result)
	}

	number := Check{Kind: "number", Answer: 50.0, Tolerance: 1}
	if result := Grade(number, "约 50 cm"); !result.Correct {
		t.Fatalf("number with unit rejected: %#v", result)
	}
	if result := Grade(number, "48.5"); result.Correct {
		t.Fatalf("outside tolerance accepted: %#v", result)
	}
	if result := Grade(Check{Kind: "number", Answer: 0.5}, "1/2"); !result.Correct {
		t.Fatal("fraction rejected")
	}

	blank := Check{Kind: "blank", Answer: []any{"P(B)", "P（B）"}}
	if result := Grade(blank, " p(b) "); !result.Correct {
		t.Fatalf("blank alternative rejected: %#v", result)
	}

	short := Check{Kind: "short", Answer: "标准答案"}
	if result := Grade(short, "另一种正确表达"); !result.NeedsReview || result.Correct {
		t.Fatalf("short answer should wait for review: %#v", result)
	}
	work := Check{Kind: "work"}
	if result := Grade(work, "推导过程"); !result.NeedsReview {
		t.Fatalf("work should wait for review: %#v", result)
	}
}

func TestPlaybackPlacesAsideAfterAnchor(t *testing.T) {
	value := Lesson{Title: "t", Steps: []Step{
		{ID: "s1", Say: "one"},
		{ID: "s2", Say: "two"},
		{ID: "a1", Say: "aside", Aside: &Aside{AnchorStepID: "s1"}},
		{ID: "s3", Say: "three"},
	}}
	if err := value.Normalize(); err != nil {
		t.Fatal(err)
	}
	sequence := value.PlaybackSteps()
	got := []string{sequence[0].ID, sequence[1].ID, sequence[2].ID, sequence[3].ID}
	want := []string{"s1", "a1", "s2", "s3"}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("playback order = %v, want %v", got, want)
		}
	}
}

func TestSVGValidationRejectsActiveContent(t *testing.T) {
	base := Lesson{Title: "t", Steps: []Step{{ID: "s", Say: "x", Ops: []Op{{Type: "svg", SVG: `<svg xmlns='http://www.w3.org/2000/svg'><polygon points='0,0 10,0 0,10'/></svg>`}}}}}
	if err := base.Normalize(); err != nil {
		t.Fatalf("safe SVG rejected: %v", err)
	}
	for _, svg := range []string{
		`<svg><script>alert(1)</script></svg>`,
		`<svg><rect onload="alert(1)"/></svg>`,
		`<svg><image href="https://example.com/a.png"/></svg>`,
		`<svg><path d="M0 0 javascript:alert(1)"/></svg>`,
	} {
		value := Lesson{Title: "t", Steps: []Step{{ID: "s", Say: "x", Ops: []Op{{Type: "svg", SVG: svg}}}}}
		if err := value.Normalize(); err == nil {
			t.Fatalf("unsafe SVG accepted: %s", svg)
		}
	}
}

func TestMarkdownIncludesContentAndAnswers(t *testing.T) {
	value, err := Sample()
	if err != nil {
		t.Fatal(err)
	}
	markdown := Markdown(value)
	for _, expected := range []string{"# 勾股定理", "$$", "随堂检查", "答案：10", "示意图"} {
		if !strings.Contains(markdown, expected) {
			t.Fatalf("markdown missing %q:\n%s", expected, markdown)
		}
	}
}

func TestNormalizeRejectsDuplicateChecks(t *testing.T) {
	value := Lesson{Title: "t", Steps: []Step{
		{ID: "s1", Say: "one", Check: &Check{ID: "same", Kind: "number", Prompt: "p", Answer: 1}},
		{ID: "s2", Say: "two", Check: &Check{ID: "same", Kind: "number", Prompt: "p", Answer: 2}},
	}}
	if err := value.Normalize(); err == nil {
		t.Fatal("duplicate check ids were accepted")
	}
}

func TestDSHStyleFigureOpsRoundTrip(t *testing.T) {
	raw := `{"steps":[{"id":"s1","title":"图像","say":"看抛物线","ops":[
		{"t":"plot","fns":[{"y":"x^2"}],"x":[-3,3],"y":[0,9],"title":"y=x^2"},
		{"type":"chart","kind":"bar","data":[{"label":"A","value":3}],"title":"分布"},
		{"t":"math"},
		{"t":"math","tex":"y=x^2"}
	]}]}`
	var wire struct {
		Steps []struct {
			ID  string `json:"id"`
			Ops []Op   `json:"ops"`
		} `json:"steps"`
	}
	if err := json.Unmarshal([]byte(raw), &wire); err != nil {
		t.Fatal(err)
	}
	value := Lesson{Title: "t", Steps: []Step{{ID: "s1", Say: "看抛物线", Ops: wire.Steps[0].Ops}}}
	if err := value.Normalize(); err != nil {
		t.Fatal(err)
	}
	ops := value.Steps[0].Ops
	if ops[0].Type != "plot" || len(ops[0].Plot) == 0 {
		t.Fatalf("DSH plot not kept: %#v", ops[0])
	}
	if ops[1].Type != "chart" || len(ops[1].Chart) == 0 {
		t.Fatalf("chart not kept: %#v", ops[1])
	}
	// An empty math op is dropped instead of leaving a blank formula block.
	if len(ops) != 3 {
		t.Fatalf("expected empty math to be dropped, got %d ops: %#v", len(ops), ops)
	}
	if ops[2].Type != "math" || ops[2].TeX != "y=x^2" {
		t.Fatalf("real math lost: %#v", ops[2])
	}
}
