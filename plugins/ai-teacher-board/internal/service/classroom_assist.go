package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ai_teacher_board/internal/lesson"
	storage "ai_teacher_board/internal/storage/sqlite"
)

type lessonAsideRequest struct {
	LessonID     string `json:"lessonId"`
	AnchorStepID string `json:"anchorStepId"`
	Kind         string `json:"kind"`
	Prompt       string `json:"prompt,omitempty"`
	Style        string `json:"style,omitempty"`
}

type asidePromptInput struct {
	kind, prompt, style string
	lesson              lesson.Lesson
	step                lesson.Step
}

func asideKindLabel(kind, style string) string {
	switch kind {
	case "question":
		return "举手提问"
	case "reexplain":
		labels := map[string]string{"analogy": "生活类比", "visual": "画图看看", "example": "多举例子", "simpler": "讲得更简单", "deeper": "讲得更深入"}
		if label := labels[style]; label != "" {
			return "换个讲法 · " + label
		}
		return "换个讲法"
	case "challenge", "correction":
		return "这一步不对？"
	default:
		return "延伸讲解"
	}
}

func buildAsidePrompt(input asidePromptInput) string {
	var b strings.Builder
	b.WriteString("你正在同一堂课的同一个白板旁支里回答学习者的追问。原文只返回 JSON，不返回解释。\n")
	b.WriteString("课程：" + input.lesson.CourseTitle + "；本讲：" + input.lesson.Title + "\n")
	b.WriteString("学习目标：" + strings.Join(input.lesson.Objectives, "；") + "\n")
	b.WriteString("当前步骤标题：" + input.step.Title + "\n当前步骤讲解：" + input.step.Say + "\n")
	if len(input.step.Ops) > 0 {
		raw, _ := json.Marshal(input.step.Ops)
		b.WriteString("当前白板 ops：" + bounded(string(raw), 5000) + "\n")
	}
	switch input.kind {
	case "question":
		b.WriteString("学习者举手提问：" + input.prompt + "\n请在当前步骤后追加 2–4 个白板旁支步骤，直接回答；先给结论，再给例子或图示，最后留一个自测问题。不要改原步骤的编号或正文。\n")
	case "reexplain":
		b.WriteString("学习者觉得当前讲法没跟上，请用指定方式重新讲当前这一步：" + input.style + "（analogy 类比 / visual 画图 / example 例子 / simpler 简单 / deeper 深入）。\n写 2–4 个旁支步骤，必须聚焦当前步骤的核心，不要另开主题；尽量用生活例子、图或最小算例。\n")
		if input.prompt != "" {
			b.WriteString("补充要求：" + input.prompt + "\n")
		}
	case "challenge", "correction":
		b.WriteString("学习者质疑这一步：" + input.prompt + "\n请先严谨核对当前步骤是否有错。若确有错误，先说明错在哪里并给出更正；若没有错，解释为什么成立。\n")
		b.WriteString("写 2–4 个旁支步骤说明核验结果，再给出直观解释或验证例子。不要篡改原步骤的文件，只在旁支里澄清。\n")
	default:
		b.WriteString("请围绕当前步骤写 2–4 个补充白板步骤。\n")
	}
	b.WriteString("返回结构：{\"steps\":[{\"id\":\"aside-1\",\"title\":\"短标题\",\"say\":\"自然的中文口语讲解，1–3 句\",\"ops\":[{\"t\":\"title\",\"text\":\"…\"},{\"t\":\"p\",\"text\":\"…\"}],\"goal\":0,\"conceptIds\":[]}]}。\n")
	b.WriteString("每个步骤至少 1 个 ops，每个 op 给 at（0-based 句子索引，不下降）。所有 op 用 t 字段（不是 type）。可用 title/h/p/note/math/list/table/code/svg/chart/plot/anim/mark/col/page 这些 op 类型；SVG 必须带 xmlns 和 viewBox，且不能含脚本或外链。画图看看必须给 svg/plot；几何图用 svg，函数曲线用 plot，数据用 chart。行内公式用 $…$。步骤数量 2–4，不要给 check，不要返回 markdown 或代码围栏。\n")
	b.WriteString(boardPromptReference("课堂旁支板书"))
	return b.String()
}

func sanitizeAsideResponse(steps []lesson.Step) ([]lesson.Step, error) {
	if len(steps) < 2 || len(steps) > 4 {
		return nil, fmt.Errorf("aside must contain 2 to 4 teaching steps")
	}
	result := make([]lesson.Step, len(steps))
	for index, step := range steps {
		step.Check = nil
		step.Aside = nil
		if strings.TrimSpace(step.ID) == "" {
			step.ID = fmt.Sprintf("aside-%d", index+1)
		}
		if strings.TrimSpace(step.Title) == "" {
			step.Title = fmt.Sprintf("补充讲解 %d", index+1)
		}
		if strings.TrimSpace(step.Say) == "" {
			step.Say = step.Title
		}
		if len(step.Ops) == 0 {
			step.Ops = []lesson.Op{{Type: "p", Text: step.Say}}
		}
		probe := lesson.Lesson{Title: "aside", Steps: []lesson.Step{step}}
		if err := probe.Normalize(); err != nil {
			return nil, err
		}
		result[index] = probe.Steps[0]
	}
	return result, nil
}

func (s *Service) createLessonAside(ctx context.Context, raw json.RawMessage) (any, error) {
	var request lessonAsideRequest
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.LessonID = strings.TrimSpace(request.LessonID)
	request.AnchorStepID = strings.TrimSpace(request.AnchorStepID)
	request.Kind = strings.ToLower(strings.TrimSpace(request.Kind))
	request.Prompt = bounded(strings.TrimSpace(request.Prompt), 1500)
	request.Style = strings.ToLower(strings.TrimSpace(request.Style))
	if request.Kind == "" {
		request.Kind = "question"
	}
	if request.Kind != "question" && request.Kind != "reexplain" && request.Kind != "challenge" && request.Kind != "correction" {
		return nil, fmt.Errorf("unsupported aside kind %q", request.Kind)
	}
	if request.Kind == "question" && request.Prompt == "" {
		return nil, errors.New("prompt is required for a question")
	}
	valueLesson, err := s.store.GetLesson(ctx, request.LessonID)
	if err != nil {
		return nil, err
	}
	if request.LessonID == "" || request.AnchorStepID == "" {
		return nil, errors.New("lessonId and anchorStepId are required")
	}
	var anchor *lesson.Step
	for index := range valueLesson.Steps {
		if valueLesson.Steps[index].ID == request.AnchorStepID {
			copyStep := valueLesson.Steps[index]
			anchor = &copyStep
			break
		}
	}
	if anchor == nil {
		return nil, errors.New("anchor step was not found in this lesson")
	}
	rawResult, err := s.generateJSON(ctx, "aside", minimalCourseForLesson(valueLesson), buildAsidePrompt(asidePromptInput{kind: request.Kind, prompt: request.Prompt, style: request.Style, lesson: valueLesson, step: *anchor}), 5000, func(parsed json.RawMessage) error {
		var wire struct {
			Steps []lesson.Step `json:"steps"`
		}
		if err := json.Unmarshal(parsed, &wire); err != nil {
			return err
		}
		_, err := sanitizeAsideResponse(wire.Steps)
		return err
	})
	if err != nil {
		return nil, err
	}
	var wire struct {
		Title string        `json:"title"`
		Steps []lesson.Step `json:"steps"`
	}
	if err := json.Unmarshal(rawResult, &wire); err != nil {
		return nil, err
	}
	titleHint := strings.TrimSpace(wire.Title)
	steps, err := sanitizeAsideResponse(wire.Steps)
	if err != nil {
		return nil, err
	}
	for index := range steps {
		steps[index].Aside = &lesson.Aside{AnchorStepID: request.AnchorStepID, Kind: request.Kind}
	}
	label := asideKindLabel(request.Kind, request.Style)
	if strings.TrimSpace(request.Prompt) != "" && request.Kind == "question" {
		label = request.Prompt
	} else if strings.TrimSpace(request.Prompt) != "" && (request.Kind == "challenge" || request.Kind == "correction") {
		label = "质疑与核验 · " + request.Prompt
	} else if titleHint != "" {
		label = titleHint
	}
	label = bounded(label, 200)
	saved, err := s.store.CreateLessonAside(ctx, storage.LessonAside{
		LessonID: request.LessonID, Kind: request.Kind, AnchorStepID: request.AnchorStepID, Label: label, Steps: steps,
	}, s.now())
	if err != nil {
		return nil, err
	}
	existing := make(map[string]struct{}, len(valueLesson.Steps))
	for _, step := range valueLesson.Steps {
		existing[step.ID] = struct{}{}
	}
	playbackSteps := make([]lesson.Step, 0, len(saved.Steps))
	for index, step := range saved.Steps {
		if _, found := existing[step.ID]; found {
			step.ID = fmt.Sprintf("%s-%d", saved.ID, index+1)
		}
		step.Aside = &lesson.Aside{AnchorStepID: request.AnchorStepID, Kind: request.Kind}
		playbackSteps = append(playbackSteps, step)
	}
	if _, appendErr := s.store.AppendLessonSteps(ctx, request.LessonID, playbackSteps, s.now()); appendErr != nil {
		return nil, appendErr
	}
	return map[string]any{"ok": true, "aside": saved, "steps": saved.Steps, "blocked": false}, nil
}

func (s *Service) listLessonAsides(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		LessonID string `json:"lessonId"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.LessonID = strings.TrimSpace(request.LessonID)
	if request.LessonID == "" {
		return nil, errors.New("lessonId is required")
	}
	items, err := s.store.ListLessonAsides(ctx, request.LessonID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"asides": items}, nil
}
