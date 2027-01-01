package service

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Real model reply captured from the live run on the 29-page math paper
// (testdata/real_model_29_v3.json): options are {"label":"A","text":"实"}
// objects, media uses path, and the text is wrapped in no code fence. None of
// the earlier fixtures covered object options, so generation failed with
// "question 1 (choice) requires at least two options".
func TestRealModelObjectOptionsParseIntoUsableExam(t *testing.T) {
	data, err := os.ReadFile("testdata/real_model_29_v3.json")
	if err != nil {
		t.Fatal(err)
	}
	// The captured reply is the model's visible text; it starts directly with
	// the JSON object and ends with feedback.
	items, feedback, err := parseAssessmentGeneratedTextLimit(string(data), 0)
	if err != nil {
		t.Fatalf("real model reply rejected: %v", err)
	}
	if len(items) != 29 {
		t.Fatalf("parsed %d items, want 29", len(items))
	}
	if feedback == "" {
		t.Fatal("feedback lost")
	}
	q1 := items[0]
	if q1.Kind != "choice" || len(q1.Options) != 4 || q1.Options[0] != "实" || q1.Options[2] != "中" || q1.Answer != "C" {
		t.Fatalf("Q1 = %+v", q1)
	}
	q2 := items[1]
	if !strings.Contains(q2.Prompt, "(5,-3)") || !strings.Contains(q2.Prompt, "y") || q2.Answer != "A" {
		t.Fatalf("Q2 = %s / %v", q2.Prompt, q2.Answer)
	}
	q6 := items[5]
	if len(q6.Options) != 4 || !strings.Contains(q6.Options[0], "x^{2}") || !strings.Contains(q6.Options[0], "(x-y)^{2}") || q6.Answer != "D" {
		t.Fatalf("Q6 = %#v", q6.Options)
	}
	withMedia := 0
	for _, item := range items {
		if len(item.Media) > 0 {
			withMedia++
			for _, m := range item.Media {
				if !strings.HasPrefix(m.Path, "assets/fig-p") || m.Path != m.URL && m.URL != "" {
					t.Fatalf("media path = %#v", m)
				}
			}
		}
	}
	if withMedia < 15 {
		t.Fatalf("only %d items carried original figures", withMedia)
	}
	encoded, _ := json.Marshal(items)
	if strings.Contains(string(encoded), "无法还原") || strings.Contains(string(encoded), `{"label"`) {
		t.Fatalf("placeholder or raw option objects leaked: %.300s", encoded)
	}
}

func TestFlexibleOptionTextsVariants(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{`["a","b"]`, []string{"a", "b"}},
		{`[{"label":"A","text":"实"},{"label":"B","text":"B. 验"},{"C":"中"},{"key":"D","value":"$x^2$"}]`, []string{"实", "验", "中", "$x^2$"}},
		{`["A. 三角形",{"label":"B","text":"B．四边形"}]`, []string{"三角形", "四边形"}},
	}
	for _, tc := range cases {
		got := normalizeFlexibleOptions(flexibleOptionTexts(json.RawMessage(tc.raw)))
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Fatalf("raw %s => %#v, want %#v", tc.raw, got, tc.want)
		}
	}
}

// Second live run on the same paper: the model capitalised keys ("Media",
// "Rubric", "Explanation") and wrote option objects with "content". The
// flexible map decoder used exact-match keys, so rubric/explanation/answer
// disappeared while a strict decode would have kept them. Every field must
// survive regardless of the key's case.
func TestRealModelCapitalisedFieldsSurviveFlexibleDecode(t *testing.T) {
	sample := `{"items":[{"Number":19,"Type":"解答题","Points":4,"Prompt":"计算：$(-2m^2)^3\\cdot m^2\\div(m^4)^2$。","Options":[{"Label":"A","Content":"$x$"},{"Label":"B","Content":"$y$"}],"Answer":"$-8$","Explanation":"原式先算幂的乘方，再乘除同底数幂。","Rubric":["幂的乘方","同底数幂相乘","同底数幂相除"],"Media":[{"Path":"assets/fig-p3-1.jpg","Alt":"图"}]}],"feedback":"ok"}`
	items, _, err := parseAssessmentGeneratedTextLimit(sample, 0)
	if err != nil {
		t.Fatalf("capitalised reply rejected: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %#v", items)
	}
	it := items[0]
	if it.Answer != "$-8$" || !strings.Contains(it.Explanation, "幂的乘方") || len(it.Rubric) < 2 {
		t.Fatalf("capitalised answer/explanation/rubric lost: %+v", it)
	}
	if len(it.Media) != 1 || it.Media[0].Path != "assets/fig-p3-1.jpg" || it.Media[0].Alt != "图" {
		t.Fatalf("capitalised media lost: %+v", it.Media)
	}
}
