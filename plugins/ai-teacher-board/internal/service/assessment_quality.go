package service

import (
	"fmt"
	"regexp"
	"strings"

	"ai_teacher_board/internal/exam"
)

// assessmentPlaceholderFinding is one concrete defect of an authored paper
// that the model can repair from the uploaded source: a placeholder instead of
// an answer ("作图略", "证明见解析"), a reference answer that only repeats the
// conclusion without proof steps, or a rubric with a single all-or-nothing
// line instead of scoring points.
type assessmentPlaceholderFinding struct {
	ItemID   string
	Number   int
	Field    string
	Excerpt  string
	Problem  string
	Guidance string
}

var (
	// Placeholder phrases embedded in a longer answer: "（1）作图略，B′(-2,2)…".
	// Embedded placeholder phrases copied from answer pages: "证明见解析",
	// "拼图见解析", "作图略", "（略）". The prefix before 见解析 varies by
	// subject (拼图/画图/证明/解答…), so match 见解析 as a phrase of its own.
	assessmentPlaceholderRe = regexp.MustCompile(`见解析|见详解|见答案|见解答|见过程|见附图|见上图|见原卷|证明略|作图略|拼图略|画图略|解答略|过程略|解析略|计算略|答案略|此处省略|无法还原|无法抽取|（略）|\(略\)`)
	// A value that is only a placeholder once punctuation/whitespace is trimmed.
	assessmentPlaceholderWhole = map[string]bool{
		"略": true, "略作": true, "见解析": true, "见答案": true, "见详解": true, "见过程": true,
		"证明见解析": true, "作图见解析": true, "解答见解析": true, "解析见解析": true,
		"见图": true, "如图": true, "见原卷": true, "自行作图": true, "画图略": true,
	}
	// Words that mark real proof / construction reasoning in a reference answer.
	assessmentProofReasoningRe = regexp.MustCompile(`证明|证得|得证|推导|求得|可得|得出|从而|所以|因此|故|设|作|取|连接|延长|截取|旋转|平移|构造|画出|对称|垂直平分|角平分|全等|相似|代入|化简|展开|合并|移项|因为|由.{0,20}得`)
)

// assessmentPlaceholderPattern returns the matching placeholder in text, if any.
func assessmentPlaceholderPattern(text string) string {
	if m := assessmentPlaceholderRe.FindString(text); strings.TrimSpace(m) != "" {
		return strings.TrimSpace(m)
	}
	trimmed := strings.TrimSpace(strings.Trim(text, "。.；;，,、 　\t\r\n"))
	if assessmentPlaceholderWhole[trimmed] {
		return trimmed
	}
	return ""
}

// assessmentAnswerText renders an item answer (string / []any / []string) as plain text.
func assessmentAnswerText(answer any) string {
	switch value := answer.(type) {
	case nil:
		return ""
	case string:
		return value
	case []string:
		return strings.Join(value, "；")
	case []any:
		parts := make([]string, 0, len(value))
		for _, entry := range value {
			parts = append(parts, fmt.Sprint(entry))
		}
		return strings.Join(parts, "；")
	default:
		return fmt.Sprint(value)
	}
}

// inspectAssessmentPlaceholders lists the written-response items whose
// reference answer, explanation or rubric still contain placeholders, only
// state a conclusion, or collapse the scoring guide into one sentence. The
// model wrote these from an answer page that itself says "作图略"/"证明见解析":
// the exam system must not hand them to the grader or the report as-is.
func inspectAssessmentPlaceholders(items []exam.AssessmentItem) []assessmentPlaceholderFinding {
	findings := make([]assessmentPlaceholderFinding, 0)
	for _, item := range items {
		switch item.Kind {
		case "work", "short":
		default:
			continue
		}
		answer := strings.TrimSpace(assessmentAnswerText(item.Answer))
		explanation := strings.TrimSpace(item.Explanation)
		if hit := assessmentPlaceholderPattern(answer); hit != "" {
			findings = append(findings, assessmentPlaceholderFinding{
				ItemID: item.ID, Number: item.Number, Field: "answer", Excerpt: hit,
				Problem:  "参考答案是占位文字",
				Guidance: "把 answer 改写为完整的参考解答：写出关键推理步骤与结论，用文字把作法/证明说清楚（不要写「作图略」「证明见解析」）；可结合 explanation 与卷面内容补全",
			})
		} else if len([]rune(stripAssessmentMarkup(answer))) <= 16 && !assessmentProofReasoningRe.MatchString(answer) {
			findings = append(findings, assessmentPlaceholderFinding{
				ItemID: item.ID, Number: item.Number, Field: "answer", Excerpt: truncateRunes(answer, 30),
				Problem:  "参考答案只有结论没有过程",
				Guidance: "在 answer 中补全完整解答：写出关键推理步骤、依据与结论（例如全等证明要写判定条件，作图题要写清作法与对称/交点依据），不能只给最后结果或数字",
			})
		}
		if hit := assessmentPlaceholderPattern(explanation); hit != "" {
			findings = append(findings, assessmentPlaceholderFinding{
				ItemID: item.ID, Number: item.Number, Field: "explanation", Excerpt: hit,
				Problem:  "解析是占位文字",
				Guidance: "把 explanation 改写为可读的完整解析（关键步骤与依据），不要写「作图略」「证明见解析」「略」",
			})
		} else if len([]rune(stripAssessmentMarkup(explanation))) <= 12 {
			findings = append(findings, assessmentPlaceholderFinding{
				ItemID: item.ID, Number: item.Number, Field: "explanation", Excerpt: truncateRunes(explanation, 30),
				Problem:  "解析过短",
				Guidance: "在 explanation 中写出完整解析，说明每一步的依据",
			})
		}
		// Rubric: written-response items must be scored step by step.
		rubric := make([]string, 0, len(item.Rubric))
		for _, line := range item.Rubric {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				rubric = append(rubric, trimmed)
			}
		}
		hasPlaceholder := false
		meaningful := 0
		totalRunes := 0
		for _, line := range rubric {
			if assessmentPlaceholderPattern(line) != "" {
				hasPlaceholder = true
			}
			plain := stripAssessmentMarkup(line)
			totalRunes += len([]rune(plain))
			if len([]rune(plain)) >= 4 {
				meaningful++
			}
		}
		if hasPlaceholder {
			findings = append(findings, assessmentPlaceholderFinding{
				ItemID: item.ID, Number: item.Number, Field: "rubric", Excerpt: truncateRunes(strings.Join(rubric, " / "), 40),
				Problem: "评分要点含占位文字", Guidance: "把 rubric 改写为具体的可给分步骤要点（每条说明做到什么给多少分），不要出现「略」「见解析」",
			})
		} else if meaningful < 2 || totalRunes < 18 {
			findings = append(findings, assessmentPlaceholderFinding{
				ItemID: item.ID, Number: item.Number, Field: "rubric", Excerpt: truncateRunes(strings.Join(rubric, " / "), 40),
				Problem:  "评分要点只有一句笼统描述，无法按步骤给分",
				Guidance: fmt.Sprintf("把 rubric 改写成 2–5 条可独立给分的步骤要点：每条对应一个关键步骤或最终结论，写明该步分值（合计 %.0f 分），例如「作出对称点并保留作图痕迹得 2 分」「证得 △…≌△… 得 3 分」「得出最终结论得 1 分」", item.Points),
			})
		}
	}
	return findings
}

func truncateRunes(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

// stripAssessmentMarkup removes formatting and punctuation so only the
// meaningful content counts towards the length of a rubric line or answer.
func stripAssessmentMarkup(text string) string {
	replacer := strings.NewReplacer(
		"$", "", "\\", "", "{", "", "}", "", "<br>", "", "<br/>", "", "<br />", "", "**", "", "`", "",
		"（", "", "）", "", "(", "", ")", "", "，", "", ",", "", "。", "", "、", "", "；", "", ";", "", "：", "", ":", "",
		" ", "", "\n", "", "\t", "", "\r", "", "　", "",
	)
	return replacer.Replace(text)
}
