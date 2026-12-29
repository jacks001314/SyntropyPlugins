package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"ai_teacher_board/internal/course"
)

type craftExpandRequest struct {
	CourseID      string `json:"courseId"`
	UnitIndex     int    `json:"unitIndex,omitempty"`
	Timeline      string `json:"timeline,omitempty"`
	Size          string `json:"size,omitempty"`
	WeeklyMinutes int    `json:"weeklyMinutes,omitempty"`
}

type skeletonWire struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	Emoji    string `json:"emoji"`
	Summary  string `json:"summary"`
	Level    string `json:"level"`
	Units    []struct {
		Title      string   `json:"title"`
		Summary    string   `json:"summary"`
		Objectives []string `json:"objectives"`
		Points     []string `json:"points"`
		Lessons    int      `json:"lessons"`
	} `json:"units"`
	Projects []struct {
		Title      string               `json:"title"`
		Kind       string               `json:"kind"`
		Brief      string               `json:"brief"`
		Skills     []string             `json:"skills"`
		UnitIndex  int                  `json:"unitIndex"`
		Milestones []blueprintMilestone `json:"milestones"`
		Rubric     []struct {
			Criterion   string `json:"criterion"`
			Points      int    `json:"points"`
			Weight      int    `json:"weight"`
			Detail      string `json:"detail"`
			Descriptor  string `json:"descriptor"`
			Description string `json:"description"`
		} `json:"rubric"`
	} `json:"projects"`
}

func (s *Service) generateSkeleton(ctx context.Context, tracker *jobTracker, existing course.Course) (course.Course, error) {
	prompt := buildSkeletonPrompt(existing)
	var raw json.RawMessage
	var err error
	raw, err = s.generateJSONWithProgress(ctx, tracker, "blueprint", existing, prompt, func(parsed json.RawMessage) error {
		_, convertErr := constructSkeleton(existing, parsed)
		return convertErr
	})
	if err != nil {
		return existing, err
	}
	skeleton, err := constructSkeleton(existing, raw)
	if err != nil {
		return existing, err
	}
	return s.store.UpdateCourse(ctx, skeleton, s.now())
}

func buildSkeletonPrompt(value course.Course) string {
	var out strings.Builder
	out.WriteString("请为学习者设计一门系统课的完整骨架。现在只规划单元与每单元的关键知识点、讲数，不写每一讲正文。\n")
	out.WriteString("学习目标：" + value.Goal + "\n")
	if value.Intake != nil {
		for _, question := range value.Intake.Questions {
			answer, ok := value.Intake.Answers[question.ID]
			if !ok || (len(answer.Choice) == 0 && strings.TrimSpace(answer.Other) == "") {
				continue
			}
			out.WriteString("- " + question.Prompt + " → ")
			for _, id := range answer.Choice {
				for _, option := range question.Options {
					if option.ID == id {
						out.WriteString(option.Label + "；")
					}
				}
			}
			if answer.Other != "" {
				out.WriteString("其他：" + answer.Other)
			}
			out.WriteString("\n")
		}
	}
	if len(value.Materials) > 0 {
		out.WriteString("学习者资料：\n")
		for _, material := range value.Materials {
			out.WriteString("- " + material.Title + "：" + bounded(material.Summary, 400) + "\n")
		}
	}
	out.WriteString(`要求：
- 按完整学科体系规划约 6–12 个单元，单元顺序严格遵守先修关系，覆盖该目标应学的全部核心内容，不堆砌重复单元。
- 每个单元给出 title、summary、1–4 条可观测 objectives、4–12 个关键知识点 points，以及建议讲数 lessons（建议每单元 4–12 讲，全课不超过 120 讲）。
- 每讲约 15–25 分钟只讲一个核心概念；先直觉再定义、推导与应用。
- 写 1–3 个真实应用项目，projects 中说明 title、kind、brief、skills、unitIndex（0-based）、milestones、rubric（合计 100 分）。
- level 只能是 beginner、intermediate、advanced 之一；kind 只能是 code、writing、analysis、design、practice、other 之一。
返回结构：
{"title":"…","subtitle":"…","emoji":"🧮","summary":"…","level":"intermediate","units":[{"title":"…","summary":"…","objectives":["…"],"points":["…"],"lessons":6}],"projects":[{"title":"…","kind":"practice","brief":"…","skills":["…"],"unitIndex":0,"milestones":[{"title":"…","detail":"…"}],"rubric":[{"criterion":"…","points":40,"detail":"…"}]}]}`)
	return out.String()
}

func constructSkeleton(existing course.Course, raw json.RawMessage) (course.Course, error) {
	var wire skeletonWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return course.Course{}, err
	}
	if len(wire.Units) == 0 {
		return course.Course{}, errors.New("the skeleton has no units")
	}
	if len(wire.Units) > 24 {
		wire.Units = wire.Units[:24]
	}
	value := course.Course{
		ID: existing.ID, Title: firstNonEmpty(wire.Title, existing.Title), Subtitle: wire.Subtitle, Emoji: firstNonEmpty(wire.Emoji, "📘"),
		Summary: wire.Summary, Level: wire.Level, Goal: existing.Goal, Language: "zh-CN", Status: "skeleton", Scope: "system",
		Settings: existing.Settings, Intake: existing.Intake, Materials: existing.Materials, CreatedAt: existing.CreatedAt,
	}
	value.Settings.Size = "system"
	totalLessons := 0
	for _, unit := range wire.Units {
		count := unit.Lessons
		if count < 1 {
			count = 1
		}
		if count > 18 {
			count = 18
		}
		if totalLessons+count > 160 {
			count = 160 - totalLessons
		}
		if count <= 0 {
			break
		}
		totalLessons += count
		points := unit.Points
		if len(points) == 0 {
			points = unit.Objectives
		}
		value.Skeleton = append(value.Skeleton, course.SkeletonUnit{
			Title: unit.Title, Summary: unit.Summary, Objectives: unit.Objectives, Points: points, Lessons: count,
		})
	}
	if len(value.Skeleton) == 0 {
		return course.Course{}, errors.New("the skeleton has no usable units")
	}
	if len(value.Skeleton) < len(wire.Units) {
		// Keep projects valid by trimming unit indexes in normalization.
	}
	for _, project := range wire.Projects {
		// Reuse blueprintWire-compatible project decoding through a tiny shim.
		out := course.Project{Title: project.Title, Kind: normalizeBlueprintProjectKind(project.Kind), Brief: project.Brief, Skills: project.Skills}
		if len(value.Skeleton) > 0 {
			index := project.UnitIndex
			if index < 0 {
				index = 0
			}
			if index >= len(value.Skeleton) {
				index = len(value.Skeleton) - 1
			}
			out.UnitID = fmt.Sprintf("unt-%d", index+1)
		}
		for _, milestone := range project.Milestones {
			if strings.TrimSpace(milestone.Title) != "" {
				out.Milestones = append(out.Milestones, course.Milestone{Title: milestone.Title, Detail: milestone.Detail})
			}
		}
		for _, criterion := range project.Rubric {
			if strings.TrimSpace(criterion.Criterion) == "" {
				continue
			}
			out.Rubric = append(out.Rubric, course.RubricCriterion{Criterion: criterion.Criterion, Points: firstPositive(criterion.Points, criterion.Weight), Detail: firstNonEmpty(criterion.Detail, criterion.Descriptor, criterion.Description)})
		}
		value.Projects = append(value.Projects, out)
	}
	if len(value.Projects) == 0 && len(value.Skeleton) > 0 {
		last := value.Skeleton[len(value.Skeleton)-1]
		value.Projects = append(value.Projects, course.Project{
			Title: "综合实践：" + last.Title, Kind: "practice",
			Brief:  "把整门课的核心概念用一个小型真实问题串起来，提交完整过程、结果与反思。",
			Skills: []string{"概念迁移", "问题解决", "表达与反思"}, UnitID: fmt.Sprintf("unt-%d", len(value.Skeleton)),
			Milestones: []course.Milestone{{Title: "明确问题与输入", Detail: "写下目标、已知条件与预期结果。"}, {Title: "完成核心任务", Detail: "用课程方法分步求解并记录关键选择。"}, {Title: "检查与反思", Detail: "核对结果、解释理由并总结易错点。"}},
			Rubric:     []course.RubricCriterion{{Criterion: "核心概念运用", Points: 40, Detail: "方法正确、步骤完整。"}, {Criterion: "结果与检验", Points: 35, Detail: "结果可验证，能解释关键步骤。"}, {Criterion: "表达与反思", Points: 25, Detail: "结构清晰，能指出局限与改进。"}},
		})
	}
	if err := value.Normalize(); err != nil {
		return course.Course{}, err
	}
	return value, nil
}
