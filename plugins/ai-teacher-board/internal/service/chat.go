package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const maxChatMessageChars = 32000

func (s *Service) listChat(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Limit int `json:"limit,omitempty"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := decodeStrict(raw, &request); err != nil {
			return nil, err
		}
	}
	items, err := s.store.ListChatMessages(ctx, request.Limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"messages": items}, nil
}

func (s *Service) appendChat(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	role := strings.ToLower(strings.TrimSpace(request.Role))
	if role != "user" && role != "assistant" {
		return nil, errors.New("chat role must be user or assistant")
	}
	content := strings.TrimSpace(request.Content)
	if content == "" {
		return nil, errors.New("chat content is required")
	}
	if len([]rune(content)) > maxChatMessageChars {
		return nil, errors.New("chat content is too long")
	}
	return s.store.AppendChatMessage(ctx, role, content, s.now())
}

func (s *Service) clearChat(ctx context.Context) (any, error) {
	if err := s.store.ClearChatMessages(ctx); err != nil {
		return nil, err
	}
	return map[string]any{"cleared": true}, nil
}

// teacher.chat_send appends the learner's message, asks the Master model
// capability for a reply, and persists the assistant turn. The conversation
// belongs entirely to this plugin: it never touches task or desktop messages.
func (s *Service) chatSend(ctx context.Context, raw json.RawMessage) (any, error) {
	var request struct {
		Content string `json:"content"`
	}
	if err := decodeStrict(raw, &request); err != nil {
		return nil, err
	}
	content := strings.TrimSpace(request.Content)
	if content == "" {
		return nil, errors.New("chat content is required")
	}
	if len([]rune(content)) > maxChatMessageChars {
		return nil, errors.New("chat content is too long")
	}
	history, err := s.store.ListChatMessages(ctx, 24)
	if err != nil {
		return nil, err
	}
	now := s.now()
	userMessage, err := s.store.AppendChatMessage(ctx, "user", content, now)
	if err != nil {
		return nil, err
	}
	messages := make([]map[string]string, 0, len(history)+2)
	messages = append(messages, map[string]string{
		"role":    "system",
		"content": "你是 AI 教师黑板里的私人老师，回答简洁、准确，鼓励主动回忆和分步讲解。",
	})
	for _, item := range history {
		role := item.Role
		if role != "user" && role != "assistant" {
			continue
		}
		messages = append(messages, map[string]string{"role": role, "content": item.Content})
	}
	messages = append(messages, map[string]string{"role": "user", "content": content})
	if s.hostCaller != nil {
		ctx = pluginruntime.WithHostCaller(ctx, s.hostCaller)
	}
	result, err := pluginruntime.CallHost(ctx, pluginruntime.HostRequest{
		Capability: "model",
		Method:     "complete",
		Params: map[string]any{
			"messages":        messages,
			"maxOutputTokens": 1200,
		},
	}, nil)
	if err != nil {
		return map[string]any{
			"ok":    false,
			"user":  userMessage,
			"error": err.Error(),
		}, nil
	}
	var text string
	var model string
	var usage map[string]any
	var payload struct {
		Text  string         `json:"text"`
		Model string         `json:"model"`
		Usage map[string]any `json:"usage"`
	}
	if json.Unmarshal(result, &payload) == nil {
		text = strings.TrimSpace(payload.Text)
		model = payload.Model
		usage = payload.Usage
	}
	if text == "" {
		return map[string]any{
			"ok":    false,
			"user":  userMessage,
			"error": "模型没有返回内容",
		}, nil
	}
	assistantMessage, err := s.store.AppendChatMessage(ctx, "assistant", text, s.now())
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":        true,
		"user":      userMessage,
		"assistant": assistantMessage,
		"model":     model,
		"usage":     usage,
	}, nil
}
