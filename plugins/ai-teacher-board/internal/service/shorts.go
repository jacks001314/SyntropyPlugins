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
- 4–6 个教学步骤，每步 1–3 句口语讲解和 1–3 个白板 ops；
- 第一步用问题或生活情境开场；中间用直观例子、图示或公式；最后用一句记忆点和自测问题收尾；
- 语速适合两分钟内讲完，不要写题目检查；
- ops 可用 title/h/p/note/math/list/table/svg，公式用 $…$。
返回 JSON：{"title":"短片标题","hook":"一句开场钩子","steps":[{"id":"short-1","title":"短标题","say":"自然的中文口语讲解","ops":[{"type":"p","text":"…"}],"goal":0,"conceptIds":[]}]}。只返回合法 JSON，不要代码围栏。`, subject)
	value := minimalCourseForLesson(lesson.Lesson{Title: subject})
	parsed, err := s.generateJSON(ctx, "short", value, prompt, 6000, func(raw json.RawMessage) error {
		var wire struct {
			Title string        `json:"title"`
			Steps []lesson.Step `json:"steps"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			return err
		}
		if len(wire.Steps) < 3 || len(wire.Steps) > 6 {
			return errors.New("short needs 3 to 6 steps")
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
