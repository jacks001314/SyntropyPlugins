package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"ai_teacher_board/internal/workbench"

	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

const (
	maxChatMessageChars = 32000
	chatOutputTokens    = 3200
	chatReasoningEffort = "low"
)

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
//
// The reply is streamed: model.stream events are forwarded to the UI as
// "delta" frames through the app runtime, and a final "done" frame carries the
// persisted messages. If the caller cancels, the upstream stream is aborted
// and any partial reply is still persisted so the conversation stays honest.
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
		"content": "你是 AI 教师黑板里的私人老师，回答要像优秀私教：先准确理解问题，再指出必要概念，用具体例子分步解释，给出短暂留白或自测问题。答案需充实、有条理，避免只给一句结论。",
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

	// The SDK read loop may invoke the delta callback while this handler is
	// already unwinding after a cancel, so the accumulated reply and sequence
	// must be guarded.
	var streamedMu sync.Mutex
	var streamed strings.Builder
	seq := uint64(0)
	result, err := pluginruntime.CallHost(ctx, pluginruntime.HostRequest{
		Capability: "model",
		Method:     "stream",
		Params: map[string]any{
			"messages":        messages,
			"maxOutputTokens": chatOutputTokens,
			"reasoningEffort": chatReasoningEffort,
		},
	}, func(event pluginruntime.HostEvent) {
		if event.Event != "delta" {
			return
		}
		var delta struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(event.Data, &delta) != nil || delta.Text == "" {
			return
		}
		streamedMu.Lock()
		streamed.WriteString(delta.Text)
		seq++
		seqNow := seq
		streamedMu.Unlock()
		// Forward to the UI as an app-level "delta" frame. Emission is
		// best-effort: a missing runtime (unit tests) must not break the reply.
		_ = pluginruntime.Emit(ctx, "delta", seqNow, map[string]any{"text": delta.Text}, false)
	})

	streamedMu.Lock()
	partial := streamed.String()
	streamedMu.Unlock()
	// A user abort arrives either as a canceled request context (the plugin
	// runtime cancels ctx on a cancel frame) or as context.Canceled from the
	// host call. Upstream errors whose message merely mentions cancellation
	// stay ordinary failures.
	canceled := errors.Is(err, context.Canceled) || ctx.Err() != nil
	if err != nil {
		if canceled {
			assistant, persistErr := s.persistPartialReply(ctx, partial)
			if persistErr != nil {
				return nil, persistErr
			}
			response := map[string]any{
				"ok":        false,
				"cancelled": true,
				"user":      userMessage,
				"error":     "已停止回答",
			}
			if assistant.ID != "" {
				response["assistant"] = assistant
			}
			return response, nil
		}
		return map[string]any{
			"ok":    false,
			"user":  userMessage,
			"error": err.Error(),
		}, nil
	}

	var payload struct {
		Text  string         `json:"text"`
		Model string         `json:"model"`
		Usage map[string]any `json:"usage"`
	}
	text := partial
	model := ""
	var usage map[string]any
	if json.Unmarshal(result, &payload) == nil {
		if trimmed := strings.TrimSpace(payload.Text); trimmed != "" {
			text = trimmed
		}
		model = payload.Model
		usage = payload.Usage
	}
	text = strings.TrimSpace(text)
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
	streamedMu.Lock()
	seq++
	seqDone := seq
	streamedMu.Unlock()
	_ = pluginruntime.Emit(ctx, "done", seqDone, map[string]any{
		"ok":        true,
		"user":      userMessage,
		"assistant": assistantMessage,
		"model":     model,
	}, true)
	return map[string]any{
		"ok":        true,
		"user":      userMessage,
		"assistant": assistantMessage,
		"model":     model,
		"usage":     usage,
	}, nil
}

// persistPartialReply stores whatever the model produced before cancellation.
// Canceled requests may already carry a detached context; persistence uses a
// fresh background context so the plugin's own history stays consistent.
func (s *Service) persistPartialReply(ctx context.Context, partial string) (workbench.ChatMessage, error) {
	partial = strings.TrimSpace(partial)
	if partial == "" {
		return workbench.ChatMessage{}, nil
	}
	return s.store.AppendChatMessage(context.WithoutCancel(ctx), "assistant", partial, s.now())
}
