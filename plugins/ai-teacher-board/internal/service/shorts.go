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

func (s *Service) generateShort(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Topic string `json:"topic"`
		URL   string `json:"url,omitempty"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	request.Topic = bounded(strings.TrimSpace(request.Topic), 500)
	request.URL = bounded(strings.TrimSpace(request.URL), 1000)
	if request.Topic == "" && request.URL == "" {
		return nil, errors.New("topic or url is required")
	}
	subject := request.Topic
	if subject == "" {
		subject = request.URL
	}
	prompt := fmt.Sprintf(`请为「%s」设计一段约两分钟的讲解短片白板脚本。学习者是希望快速抓住核心的中文用户。
要求：
- 6–9 个教学步骤，每步 1–4 句口语讲解和 1–4 个白板 ops，每个 op 给 at（0-based 句子索引，不下降）；步骤不要超过 2 页（用 col/page 控制）；
- 白板只写值得停留的标题、关键短语、公式、图和例题；先直觉、再形式化、再一个完整例子；
- 至少 2–3 步含 svg/chart/plot 图；讲几何、向量、函数、概率、矩阵变换必须画图；
- 所有 op 用 t 字段（不是 type），可用 title/h/p/note/math/list/table/code/svg/chart/plot/anim/mark/col/page；表格用 head + rows；plot 用 x/y/fns/params；chart 用 series 或 data；
- 第一步用问题或生活情境开场；最后用一句记忆点和自测问题收尾；
- 语速适合两分钟内讲完，不要写题目检查。
返回 JSON：{"title":"短片标题","hook":"一句开场钩子","steps":[{"id":"short-1","title":"短标题","say":"自然的中文口语讲解","ops":[{"t":"p","text":"…","at":0}],"goal":0,"conceptIds":[]}]}。只返回合法 JSON，不要代码围栏。`, subject)
	prompt += boardPromptReference("讲解短片")
	value := minimalCourseForLesson(lesson.Lesson{Title: subject})
	parsed, err := s.generateJSON(ctx, "short", value, prompt, 6000, func(raw json.RawMessage) error {
		var wire struct {
			Title string        `json:"title"`
			Steps []lesson.Step `json:"steps"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		if len(wire.Steps) < 6 || len(wire.Steps) > 9 {
			return errors.New("short needs 6 to 9 steps")
		}
		for i := range wire.Steps {
			wire.Steps[i].Aside = nil
			wire.Steps[i].Check = nil
			if wire.Steps[i].Ops == nil {
				wire.Steps[i].Ops = []lesson.Op{{Type: "p", Text: wire.Steps[i].Say}}
			}
			probe := lesson.Lesson{Title: "short", Steps: []lesson.Step{wire.Steps[i]}}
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
		Hook  string        `json:"hook"`
		Steps []lesson.Step `json:"steps"`
	}
	if err := json.Unmarshal(parsed, &wire); err != nil {
		return nil, err
	}
	if strings.TrimSpace(wire.Title) == "" {
		wire.Title = subject
	}
	for i := range wire.Steps {
		wire.Steps[i].Aside = nil
		wire.Steps[i].Check = nil
		if wire.Steps[i].Ops == nil {
			wire.Steps[i].Ops = []lesson.Op{{Type: "p", Text: wire.Steps[i].Say}}
		}
	}
	content, _ := json.Marshal(wire)
	item, err := s.store.CreateStudyItem(ctx, storage.StudyItem{Kind: "short", Title: wire.Title, Subtitle: wire.Hook, SourceQuery: subject, Content: content}, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "item": item}, nil
}

func (s *Service) listShorts(ctx context.Context, raw json.RawMessage) (any, error) {
	items, err := s.store.ListStudyItems(ctx, "short")
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items}, nil
}

func (s *Service) getShort(ctx context.Context, raw json.RawMessage) (any, error) {
	request, err := decodeIDRequest(raw, "itemId")
	if err != nil {
		return nil, err
	}
	item, err := s.store.GetStudyItem(ctx, request)
	if err != nil {
		return nil, err
	}
	return map[string]any{"item": item, "ok": true}, nil
}
