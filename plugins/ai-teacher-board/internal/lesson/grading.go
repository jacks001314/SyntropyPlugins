package lesson

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var firstNumber = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

type GradeResult struct {
	Correct     bool   `json:"correct"`
	NeedsReview bool   `json:"needsReview"`
	Feedback    string `json:"feedback"`
}

func Grade(check Check, answer any) GradeResult {
	if check.Kind == "work" {
		return GradeResult{NeedsReview: true, Feedback: "推导已经保存，等老师复核后会补充反馈。"}
	}
	actual := normalizeText(fmt.Sprint(answer))
	if check.Kind == "choice" {
		for _, expected := range alternatives(check.Answer) {
			if choiceMatches(expected, actual, check.Options) {
				return correctResult(check)
			}
		}
		return wrongResult(check)
	}
	if check.Kind == "multi" {
		return gradeMulti(check, answer)
	}
	if check.Kind == "number" {
		actualNumber, ok := numericValue(answer)
		if !ok {
			return wrongResult(check)
		}
		for _, expected := range alternatives(check.Answer) {
			expectedNumber, valid := numericValue(expected)
			if valid && numbersMatch(actualNumber, expectedNumber, check.Tolerance) {
				return correctResult(check)
			}
		}
		return wrongResult(check)
	}
	for _, expected := range alternatives(check.Answer) {
		if normalizeText(fmt.Sprint(expected)) == actual {
			return correctResult(check)
		}
	}
	if check.Kind == "short" {
		return GradeResult{NeedsReview: true, Feedback: "答案已经保存，老师会结合你的表达进行复核。"}
	}
	return wrongResult(check)
}

func choiceMatches(expected any, actual string, options []string) bool {
	index := -1
	switch value := expected.(type) {
	case float64:
		if value == math.Trunc(value) && value >= 0 {
			index = int(value)
		}
	case int:
		if value >= 0 {
			index = value
		}
	case json.Number:
		if parsed, err := value.Int64(); err == nil && parsed >= 0 {
			index = int(parsed)
		}
	case string:
		normalized := normalizeText(value)
		if normalized == actual {
			return true
		}
		if parsed, err := strconv.Atoi(normalized); err == nil && parsed >= 0 {
			index = parsed
		} else if len([]rune(normalized)) == 1 {
			letter := []rune(normalized)[0]
			if letter >= 'a' && letter <= 'z' {
				index = int(letter - 'a')
			}
		}
	}
	if index < 0 {
		return false
	}
	actualIndex := -1
	if parsed, err := strconv.Atoi(actual); err == nil {
		actualIndex = parsed
	} else if runes := []rune(actual); len(runes) == 1 && runes[0] >= 'a' && runes[0] <= 'z' {
		actualIndex = int(runes[0] - 'a')
	}
	return actualIndex == index || (index < len(options) && normalizeText(options[index]) == actual)
}

func gradeMulti(check Check, answer any) GradeResult {
	expectedCount := 0
	expected := map[int]struct{}{}
	for _, candidate := range numericCandidates(check.Answer) {
		if candidate >= 0 && candidate < len(check.Options) {
			expected[candidate] = struct{}{}
		}
	}
	expectedCount = len(expected)
	if expectedCount == 0 {
		return wrongResult(check)
	}
	selected, ok := selectedOptionIndexes(answer, check.Options)
	if !ok {
		return wrongResult(check)
	}
	if len(selected) != expectedCount {
		return wrongResult(check)
	}
	for index := range selected {
		if _, found := expected[index]; !found {
			return wrongResult(check)
		}
	}
	return correctResult(check)
}

func selectedOptionIndexes(answer any, options []string) (map[int]struct{}, bool) {
	selected := map[int]struct{}{}
	add := func(value any) bool {
		indexes := numericCandidates(value)
		if len(indexes) == 0 {
			return false
		}
		for _, index := range indexes {
			if index < 0 || index >= len(options) {
				return false
			}
			selected[index] = struct{}{}
		}
		return true
	}
	switch typed := answer.(type) {
	case []any:
		for _, item := range typed {
			if !add(item) {
				return nil, false
			}
		}
		return selected, len(selected) > 0
	case []string:
		for _, item := range typed {
			// A string item like "c" only resolves through choiceMatches, so
			// use ResolveOptionAnswer for each this value in the common case.
			var normalized any = item
			if resolved := ResolveOptionAnswer(item, options, nil, false); resolved != nil {
				normalized = resolved
			}
			if !add(normalized) {
				return nil, false
			}
		}
		return selected, len(selected) > 0
	case string:
		for _, part := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' || r == '\t' }) {
			if part == "" {
				continue
			}
			resolved := ResolveOptionAnswer(part, options, nil, false)
			if !add(resolved) {
				return nil, false
			}
		}
		return selected, len(selected) > 0
	default:
		if add(answer) {
			return selected, len(selected) > 0
		}
		return nil, false
	}
}

func alternatives(value any) []any {
	switch answer := value.(type) {
	case []any:
		return answer
	case []string:
		result := make([]any, len(answer))
		for index, item := range answer {
			result[index] = item
		}
		return result
	case nil:
		return nil
	default:
		return []any{value}
	}
}

func numbersMatch(first, second, tolerance float64) bool {
	if tolerance > 0 {
		return math.Abs(first-second) <= tolerance
	}
	return math.Abs(first-second) <= 1e-9*math.Max(1, math.Max(math.Abs(first), math.Abs(second)))
}

func correctResult(check Check) GradeResult {
	feedback := "回答正确。"
	if strings.TrimSpace(check.Explanation) != "" {
		feedback += " " + check.Explanation
	}
	return GradeResult{Correct: true, Feedback: feedback}
}

func wrongResult(check Check) GradeResult {
	if len(check.Hints) > 0 {
		return GradeResult{Feedback: "再想一步。 " + check.Hints[0]}
	}
	return GradeResult{Feedback: "这个答案还不对，可以回看板书后重试。"}
}

func normalizeText(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
}

func numericValue(value any) (float64, bool) {
	text := strings.TrimSpace(fmt.Sprint(value))
	text = strings.ReplaceAll(text, ",", "")
	text = strings.ReplaceAll(text, "，", "")
	text = strings.ReplaceAll(text, " ", "")
	if parts := strings.Split(text, "/"); len(parts) == 2 {
		numerator, firstErr := strconv.ParseFloat(parts[0], 64)
		denominator, secondErr := strconv.ParseFloat(parts[1], 64)
		if firstErr == nil && secondErr == nil && denominator != 0 {
			return numerator / denominator, true
		}
	}
	if number, err := strconv.ParseFloat(text, 64); err == nil {
		return number, true
	}
	match := firstNumber.FindString(text)
	if match == "" {
		return 0, false
	}
	number, err := strconv.ParseFloat(match, 64)
	return number, err == nil
}
