package lesson

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Markdown emits a readable teacher handout in playback order.
func Markdown(value Lesson) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# %s\n\n", strings.TrimSpace(value.Title))
	if value.Language != "" || len(value.Objectives) > 0 {
		fmt.Fprintf(&out, "_语言：%s_", value.Language)
		if len(value.Objectives) > 0 {
			fmt.Fprintf(&out, " · 目标：%s", strings.Join(value.Objectives, "；"))
		}
		out.WriteString("\n\n")
	}
	for index, step := range value.PlaybackSteps() {
		title := strings.TrimSpace(step.Title)
		if title == "" {
			title = fmt.Sprintf("步骤 %d", index+1)
		}
		if step.Aside != nil {
			title = "延伸 · " + title
		}
		fmt.Fprintf(&out, "## %s\n\n", title)
		if strings.TrimSpace(step.Say) != "" {
			fmt.Fprintf(&out, "> %s\n\n", strings.ReplaceAll(strings.TrimSpace(step.Say), "\n", "\n> "))
		}
		for _, op := range step.Ops {
			if rendered := opMarkdown(op); rendered != "" {
				out.WriteString(rendered)
				out.WriteString("\n\n")
			}
		}
		if step.Check != nil {
			fmt.Fprintf(&out, "**随堂检查**：%s\n\n", step.Check.Prompt)
			for optionIndex, option := range step.Check.Options {
				fmt.Fprintf(&out, "%d. %s\n", optionIndex+1, option)
			}
			if len(step.Check.Options) > 0 {
				out.WriteString("\n")
			}
			if step.Check.Kind != "work" && step.Check.Answer != nil {
				fmt.Fprintf(&out, "答案：%s\n\n", answerMarkdown(step.Check.Answer))
			}
			if len(step.Check.Hints) > 0 {
				fmt.Fprintf(&out, "提示：%s\n\n", strings.Join(step.Check.Hints, "；"))
			}
		}
		if step.Source != "" {
			fmt.Fprintf(&out, "来源：`%s`\n\n", step.Source)
		}
	}
	return strings.TrimSpace(out.String()) + "\n"
}

func opMarkdown(op Op) string {
	switch op.Type {
	case "title":
		return "### " + op.Text
	case "h":
		return "#### " + op.Text
	case "p":
		return op.Text
	case "note":
		return "> " + strings.ReplaceAll(op.Text, "\n", "\n> ")
	case "math":
		formula := op.TeX
		if formula == "" {
			formula = op.Text
		}
		return "$$\n" + formula + "\n$$"
	case "list":
		marker := "-"
		if op.Ordered {
			marker = "1."
		}
		lines := make([]string, 0, len(op.Items))
		for _, item := range op.Items {
			lines = append(lines, marker+" "+item)
		}
		return strings.Join(lines, "\n")
	case "table":
		return tableMarkdown(op.Rows)
	case "code":
		return "```\n" + op.Code + "\n```"
	case "svg":
		if op.Caption != "" {
			return "[示意图：" + op.Caption + "]"
		}
		return "[示意图]"
	default:
		return ""
	}
}

func tableMarkdown(rows [][]string) string {
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}
	if width == 0 {
		return ""
	}
	normalized := make([][]string, len(rows))
	for rowIndex, row := range rows {
		normalized[rowIndex] = make([]string, width)
		for cellIndex := 0; cellIndex < width; cellIndex++ {
			if cellIndex < len(row) {
				normalized[rowIndex][cellIndex] = strings.ReplaceAll(strings.ReplaceAll(row[cellIndex], "|", "\\|"), "\n", " ")
			}
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "| %s |\n", strings.Join(normalized[0], " | "))
	separator := make([]string, width)
	for index := range separator {
		separator[index] = "---"
	}
	fmt.Fprintf(&out, "| %s |\n", strings.Join(separator, " | "))
	for _, row := range normalized[1:] {
		fmt.Fprintf(&out, "| %s |\n", strings.Join(row, " | "))
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func answerMarkdown(answer any) string {
	if text, ok := answer.(string); ok {
		return text
	}
	encoded, err := json.Marshal(answer)
	if err != nil {
		return fmt.Sprint(answer)
	}
	return string(encoded)
}
