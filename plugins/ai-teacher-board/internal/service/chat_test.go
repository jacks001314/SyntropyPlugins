package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	storage "ai_teacher_board/internal/storage/sqlite"
	"ai_teacher_board/internal/workbench"
	pluginruntime "github.com/jacks001314/SyntropyPlugins/sdk/plugin-go/runtime"
)

type chatHostCall struct {
	Capability string
	Method     string
	Params     json.RawMessage
}

type chatSendResult struct {
	OK        bool                  `json:"ok"`
	Cancelled bool                  `json:"cancelled"`
	User      workbench.ChatMessage `json:"user"`
	Assistant workbench.ChatMessage `json:"assistant"`
	Model     string                `json:"model"`
	Error     string                `json:"error"`
}

// chatHostReply is a fake host capability. It receives an emit callback so a
// test can drive model.stream delta events exactly as the Node does.
type chatHostReply func(call chatHostCall, emit func(pluginruntime.HostEvent)) (json.RawMessage, error)

// newChatService returns a service whose model.stream host capability is a
// test double. The caller is attached with pluginruntime.WithHostCaller, the
// same way the runtime binds a host caller to an incoming app request.
func newChatService(t *testing.T, reply chatHostReply) (*Service, string, *[]chatHostCall) {
	t.Helper()
	service, path := newTestService(t)
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	service.now = func() time.Time {
		clock = clock.Add(time.Second)
		return clock
	}
	calls := &[]chatHostCall{}
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		encoded, err := json.Marshal(request.Params)
		if err != nil {
			t.Errorf("encode host params: %v", err)
		}
		call := chatHostCall{Capability: request.Capability, Method: request.Method, Params: encoded}
		*calls = append(*calls, call)
		if reply == nil {
			return nil, nil
		}
		return reply(call, emit)
	}
	return service, path, calls
}

func TestChatSendPersistsConversationAndCallsModelStream(t *testing.T) {
	service, _, calls := newChatService(t, func(call chatHostCall, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if call.Capability != "model" || call.Method != "stream" {
			t.Fatalf("unexpected host call %s.%s", call.Capability, call.Method)
		}
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"特征值就是"}`)})
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 2, Data: json.RawMessage(`{"text":"变换后方向不变的向量"}`)})
		emit(pluginruntime.HostEvent{Event: "done", Seq: 3, Done: true})
		return json.RawMessage(`{"text":"特征值就是变换后方向不变的向量","model":"demo-model","streamed":true}`), nil
	})
	var payload struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		MaxTokens int    `json:"maxOutputTokens"`
		Reasoning string `json:"reasoningEffort"`
	}
	result, err := service.Handle(context.Background(), "teacher.chat_send", json.RawMessage(`{"content":"特征值是什么？"}`))
	if err != nil {
		t.Fatalf("chat_send: %v", err)
	}
	encoded, _ := json.Marshal(result)
	var sent chatSendResult
	if err := json.Unmarshal(encoded, &sent); err != nil {
		t.Fatal(err)
	}
	if !sent.OK || sent.Model != "demo-model" || sent.User.Role != "user" || sent.User.Content != "特征值是什么？" {
		t.Fatalf("chat_send result = %s", encoded)
	}
	if sent.Assistant.Role != "assistant" || sent.Assistant.Content != "特征值就是变换后方向不变的向量" {
		t.Fatalf("assistant reply = %#v", sent.Assistant)
	}
	if len(*calls) != 1 {
		t.Fatalf("host model calls = %d", len(*calls))
	}
	if err := json.Unmarshal((*calls)[0].Params, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.MaxTokens != chatOutputTokens || payload.Reasoning != chatReasoningEffort || len(payload.Messages) != 2 {
		t.Fatalf("model request = %+v", payload)
	}
	if payload.Messages[0].Role != "system" || payload.Messages[1].Content != "特征值是什么？" {
		t.Fatalf("model messages = %+v", payload.Messages)
	}

	// The second message must carry the persisted first exchange as history.
	result, err = service.Handle(context.Background(), "teacher.chat_send", json.RawMessage(`{"content":"举个例子"}`))
	if err != nil {
		t.Fatalf("second chat_send: %v", err)
	}
	if err := json.Unmarshal(mustJSON(t, result), &sent); err != nil {
		t.Fatal(err)
	}
	if !sent.OK {
		t.Fatalf("second result = %#v", sent)
	}
	if err := json.Unmarshal((*calls)[1].Params, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Messages) != 4 {
		t.Fatalf("history not included in second call: %+v", payload.Messages)
	}
	if payload.Messages[1].Content != "特征值是什么？" || payload.Messages[2].Role != "assistant" || payload.Messages[3].Content != "举个例子" {
		t.Fatalf("second request messages = %+v", payload.Messages)
	}

	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, service, "teacher.chat_list", map[string]any{"limit": 100})
	if len(history.Messages) != 4 {
		t.Fatalf("chat_list length = %d: %+v", len(history.Messages), history.Messages)
	}
	if history.Messages[0].Content != "特征值是什么？" || history.Messages[0].Role != "user" || history.Messages[3].Role != "assistant" {
		t.Fatalf("chat_list order = %+v", history.Messages)
	}
	for index := 1; index < len(history.Messages); index++ {
		if !history.Messages[index-1].CreatedAt.Before(history.Messages[index].CreatedAt) {
			t.Fatalf("chat_list timestamps not ascending: %+v", history.Messages)
		}
	}
}

func TestChatSendKeepsUserMessageWhenModelFails(t *testing.T) {
	service, _, _ := newChatService(t, func(chatHostCall, func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		return nil, context.DeadlineExceeded
	})
	result := callValue[chatSendResult](t, service, "teacher.chat_send", map[string]any{"content": "还在吗"})
	if result.OK || result.Assistant.ID != "" || !strings.Contains(result.Error, "deadline") {
		t.Fatalf("failed send result = %#v", result)
	}
	if result.User.Content != "还在吗" {
		t.Fatalf("user message dropped: %#v", result.User)
	}
	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, service, "teacher.chat_list", map[string]any{"limit": 10})
	if len(history.Messages) != 1 || history.Messages[0].Role != "user" {
		t.Fatalf("history after failed model = %+v", history.Messages)
	}
}

func TestChatSendTreatsEmptyModelReplyAsFailure(t *testing.T) {
	service, _, _ := newChatService(t, func(chatHostCall, func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		return json.RawMessage(`{"text":"  "}`), nil
	})
	result := callValue[chatSendResult](t, service, "teacher.chat_send", map[string]any{"content": "问题"})
	if result.OK || result.Error == "" {
		t.Fatalf("empty reply accepted: %#v", result)
	}
}

func TestChatSendWithoutHostCallerReportsFailure(t *testing.T) {
	service, _ := newTestService(t)
	result := callValue[chatSendResult](t, service, "teacher.chat_send", map[string]any{"content": "问题"})
	if result.OK || result.Error == "" {
		t.Fatalf("missing host caller accepted: %#v", result)
	}
}

func TestChatClearAndAppendValidation(t *testing.T) {
	service, _, _ := newChatService(t, nil)
	mustSucceed(t, service, "teacher.chat_append", map[string]any{"role": "user", "content": "保留"})
	mustSucceed(t, service, "teacher.chat_append", map[string]any{"role": "assistant", "content": "好的"})
	if _, err := service.Handle(context.Background(), "teacher.chat_append", json.RawMessage(`{"role":"system","content":"x"}`)); err == nil {
		t.Fatal("system role accepted")
	}
	if _, err := service.Handle(context.Background(), "teacher.chat_append", json.RawMessage(`{"role":"user","content":"   "}`)); err == nil {
		t.Fatal("blank content accepted")
	}
	oversized, _ := json.Marshal(map[string]any{"role": "user", "content": strings.Repeat("a", 32001)})
	if _, err := service.Handle(context.Background(), "teacher.chat_append", oversized); err == nil {
		t.Fatal("oversized content accepted")
	}
	mustSucceed(t, service, "teacher.chat_clear", map[string]any{})
	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, service, "teacher.chat_list", map[string]any{})
	if len(history.Messages) != 0 {
		t.Fatalf("clear kept messages: %+v", history.Messages)
	}
}

func TestChatHistoryPersistsAcrossServiceRestart(t *testing.T) {
	service, path, _ := newChatService(t, func(call chatHostCall, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"回复"}`)})
		return json.RawMessage(`{"text":"回复","model":"demo-model","streamed":true}`), nil
	})
	callValue[chatSendResult](t, service, "teacher.chat_send", map[string]any{"content": "重启前的问题"})

	// Reopen the same database file to prove the conversation is durable and
	// owned by the plugin, not by an in-memory host session.
	store, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reopened := New(store)
	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, reopened, "teacher.chat_list", map[string]any{"limit": 100})
	if len(history.Messages) != 2 || history.Messages[0].Content != "重启前的问题" || history.Messages[1].Content != "回复" {
		t.Fatalf("history after reopen = %+v", history.Messages)
	}
}

func TestChatSendCancellationPersistsPartialReply(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service, _ := newTestService(t)
	service.hostCaller = func(_ context.Context, request pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		if request.Capability != "model" || request.Method != "stream" {
			t.Fatalf("unexpected host call %s.%s", request.Capability, request.Method)
		}
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"特征值"}`)})
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 2, Data: json.RawMessage(`{"text":"就是"}`)})
		cancel()
		return nil, context.Canceled
	}
	value, err := service.Handle(ctx, "teacher.chat_send", json.RawMessage(`{"content":"讲讲特征值"}`))
	if err != nil {
		t.Fatalf("cancelled chat_send: %v", err)
	}
	encoded, _ := json.Marshal(value)
	var result chatSendResult
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if result.OK || !result.Cancelled || result.Error == "" {
		t.Fatalf("cancelled result = %s", encoded)
	}
	if result.User.Role != "user" || result.User.Content != "讲讲特征值" {
		t.Fatalf("cancelled user message = %#v", result.User)
	}
	if result.Assistant.ID == "" || result.Assistant.Role != "assistant" || result.Assistant.Content != "特征值就是" {
		t.Fatalf("cancelled partial assistant = %#v", result.Assistant)
	}
	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, service, "teacher.chat_list", map[string]any{"limit": 10})
	if len(history.Messages) != 2 || history.Messages[0].Role != "user" || history.Messages[1].Role != "assistant" || history.Messages[1].Content != "特征值就是" {
		t.Fatalf("history after cancellation = %+v", history.Messages)
	}
}

// Node may deliver the canceled host_response before the app-level cancel
// frame. The SDK then reports context.Canceled while ctx.Err() is still nil.
// The handler must treat that as a user cancellation and persist the partial.
func TestChatSendSdkNormalizedCancelPersistsPartialReply(t *testing.T) {
	service, _ := newTestService(t)
	service.hostCaller = func(_ context.Context, _ pluginruntime.HostRequest, emit func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		emit(pluginruntime.HostEvent{Event: "delta", Seq: 1, Data: json.RawMessage(`{"text":"第一段：特征值"}`)})
		return nil, context.Canceled
	}
	value, err := service.Handle(context.Background(), "teacher.chat_send", json.RawMessage(`{"content":"请慢慢解释特征值"}`))
	if err != nil {
		t.Fatalf("cancelled chat_send: %v", err)
	}
	encoded, _ := json.Marshal(value)
	var result chatSendResult
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if result.OK || !result.Cancelled {
		t.Fatalf("cancelled result = %s", encoded)
	}
	if result.Assistant.Content != "第一段：特征值" {
		t.Fatalf("partial reply lost: %#v", result.Assistant)
	}
	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, service, "teacher.chat_list", map[string]any{"limit": 10})
	if len(history.Messages) != 2 || history.Messages[1].Content != "第一段：特征值" {
		t.Fatalf("history after cancel = %+v", history.Messages)
	}
}

func TestChatSendCancellationWithoutPartialKeepsOnlyUserMessage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service, _ := newTestService(t)
	service.hostCaller = func(_ context.Context, _ pluginruntime.HostRequest, _ func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		cancel()
		return nil, context.Canceled
	}
	value, err := service.Handle(ctx, "teacher.chat_send", json.RawMessage(`{"content":"问题"}`))
	if err != nil {
		t.Fatalf("cancelled chat_send: %v", err)
	}
	encoded, _ := json.Marshal(value)
	var result chatSendResult
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if result.OK || !result.Cancelled || result.Assistant.ID != "" {
		t.Fatalf("cancelled result = %s", encoded)
	}
	history := callValue[struct {
		Messages []workbench.ChatMessage `json:"messages"`
	}](t, service, "teacher.chat_list", map[string]any{"limit": 10})
	if len(history.Messages) != 1 || history.Messages[0].Role != "user" {
		t.Fatalf("history after empty cancellation = %+v", history.Messages)
	}
}

func TestChatSendDoesNotTreatLiveUpstreamErrorAsCancellation(t *testing.T) {
	service, _, _ := newChatService(t, func(chatHostCall, func(pluginruntime.HostEvent)) (json.RawMessage, error) {
		return nil, errors.New("plugin host request canceled by upstream")
	})
	result := callValue[chatSendResult](t, service, "teacher.chat_send", map[string]any{"content": "问题"})
	if result.OK || result.Cancelled || !strings.Contains(result.Error, "canceled") {
		t.Fatalf("live upstream error was misclassified as user cancellation: %#v", result)
	}
}

func mustSucceed(t *testing.T, service *Service, method string, params any) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Handle(context.Background(), method, raw); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
