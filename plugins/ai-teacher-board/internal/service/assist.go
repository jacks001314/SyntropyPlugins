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

func (s *Service) generateAssist(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Mode        string   `json:"mode,omitempty"`
		Request     string   `json:"request"`
		MaterialIDs []string `json:"materialIds,omitempty"`
		ThreadID    string   `json:"threadId,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Mode = strings.ToLower(strings.TrimSpace(request.Mode))
	if request.Mode == "" {
		request.Mode = "explain"
	}
	request.Request = bounded(strings.TrimSpace(request.Request), 2500)
	request.ThreadID = bounded(strings.TrimSpace(request.ThreadID), 120)
	if request.Request == "" {
		return nil, errors.New("request is required")
	}
	modeLabel := map[string]string{"explain": "讲个概念", "solve": "陪我解题", "visualize": "画出来看看"}[request.Mode]
	if modeLabel == "" {
		modeLabel = "讲个概念"
	}
	var b strings.Builder
	b.WriteString("你正在即时答疑白板上回答学习者的问题。请直接写成一间小课堂的白板步骤，而不是聊天长文。\n")
	b.WriteString("模式：" + modeLabel + "\n学习者的问题：" + request.Request + "\n")
	if request.ThreadID != "" {
		if items, err := s.store.ListStudyItems(ctx, "assist"); err == nil {
			for _, item := range items {
				if item.SourceQuery != request.ThreadID {
					continue
				}
				var wire struct {
					Steps []lesson.Step `json:"steps"`
				}
				if json.Unmarshal(item.Content, &wire) == nil {
					for _, step := range wire.Steps {
						b.WriteString("上一轮老师讲过：" + bounded(step.Say, 300) + "\n")
					}
				}
			}
		}
	}
	for _, id := range request.MaterialIDs {
		if record, err := s.store.GetMaterial(ctx, strings.TrimSpace(id)); err == nil {
			b.WriteString("参考资料：" + record.Title + "：" + bounded(record.Content, 3000) + "\n")
		}
	}
	switch request.Mode {
	case "solve":
		b.WriteString("解题模式：先澄清已知与目标，再写出每一步推导，解释为什么能这样做，最后验算并指出易错点。\n")
	case "visualize":
		b.WriteString("画图模式：先用直观图像/坐标图或示意图建立直觉，再给出定义或公式，解释图上每个量的意义。\n")
	default:
		b.WriteString("讲概念模式：先用一句话回答核心，再从直觉、准确定义、最小例子三个层次讲清楚，最后给一个自测问题。\n")
	}
	b.WriteString(boardPromptReference("即时答疑白板"))
	b.WriteString("要求：3–6 个教学步骤，每步 1–3 句口语讲解和 1–3 个白板 ops。可用 title/h/p/note/math/list/table/svg/chart/plot/anim/mark。讲到几何、向量、函数、概率或矩阵变换必须画图；画图模式至少有 svg 或 plot。所有 op 用 t 字段（不是 type），公式用 {\\\"t\\\":\\\"math\\\",\\\"tex\\\":\\\"…\\\"}，行内公式用 $…$。函数图/几何图尽量用 svg，函数曲线用 plot，精确数据用 chart。最后一步可用 note 总结。\n")
	b.WriteString("返回 JSON：{\"title\":\"短标题\",\"steps\":[{\"id\":\"assist-1\",\"title\":\"短标题\",\"say\":\"自然的中文口语讲解\",\"ops\":[{\"t\":\"p\",\"text\":\"…\"}],\"goal\":0,\"conceptIds\":[]}]}。只返回合法 JSON，不要代码围栏。")
	value := minimalCourseForLesson(lesson.Lesson{Title: request.Request})
	parsed, err := s.generateJSON(ctx, "assist", value, b.String(), 6000, func(raw json.RawMessage) error {
		var wire struct {
			Steps []lesson.Step `json:"steps"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		if len(wire.Steps) < 4 || len(wire.Steps) > 7 {
			return errors.New("assist board needs 4 to 7 steps")
		}
		for i := range wire.Steps {
			wire.Steps[i].Check = nil
			wire.Steps[i].Aside = nil
			if wire.Steps[i].Ops == nil {
				wire.Steps[i].Ops = []lesson.Op{{Type: "p", Text: wire.Steps[i].Say}}
			}
			probe := lesson.Lesson{Title: "assist", Steps: []lesson.Step{wire.Steps[i]}}
			if err := probe.Normalize(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	var wire struct {
		Title string        `json:"title"`
		Steps []lesson.Step `json:"steps"`
	}
	if err := json.Unmarshal(parsed, &wire); err != nil {
		return nil, err
	}
	if strings.TrimSpace(wire.Title) == "" {
		wire.Title = request.Request
	}
	for i := range wire.Steps {
		wire.Steps[i].Check = nil
		wire.Steps[i].Aside = nil
	}
	if request.ThreadID == "" {
		id, err := s.newID("thd")
		if err != nil {
			return nil, err
		}
		request.ThreadID = id
	}
	content, _ := json.Marshal(wire)
	item, err := s.store.CreateStudyItem(ctx, storage.StudyItem{
		Kind: "assist", Title: wire.Title, Subtitle: fmt.Sprintf("%s · %s", modeLabel, bounded(request.Request, 120)), SourceQuery: request.ThreadID, Content: content,
	}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "item": item, "threadId": request.ThreadID, "steps": wire.Steps}, nil
}
