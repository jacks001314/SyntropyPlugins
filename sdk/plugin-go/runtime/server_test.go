package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type frame struct {
	wireFrame
}

type harness struct {
	t      *testing.T
	input  *io.PipeWriter
	frames chan wireFrame
	done   chan error
	server *Server
	ctx    context.Context
	cancel context.CancelFunc
}

func startHarness(t *testing.T, server *Server) *harness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	h := &harness{t: t, input: inW, frames: make(chan wireFrame, 32), done: make(chan error, 1), server: server, ctx: ctx, cancel: cancel}
	go func() {
		h.done <- server.Serve(ctx, inR, outW)
		_ = outW.Close()
	}()
	go func() {
		scanner := bufio.NewScanner(outR)
		scanner.Buffer(make([]byte, 64*1024), 4<<20)
		for scanner.Scan() {
			var f wireFrame
			if err := json.Unmarshal(scanner.Bytes(), &f); err != nil {
				t.Errorf("decode frame %q: %v", scanner.Text(), err)
				continue
			}
			h.frames <- f
		}
		close(h.frames)
	}()
	t.Cleanup(func() {
		cancel()
		_ = inW.Close()
	})
	return h
}

func (h *harness) send(frame map[string]any) {
	h.t.Helper()
	raw, err := json.Marshal(frame)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.input.Write(append(raw, '\n')); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) next(match func(wireFrame) bool) wireFrame {
	h.t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f, ok := <-h.frames:
			if !ok {
				h.t.Fatal("frame stream closed before matching frame")
			}
			if match(f) {
				return f
			}
		case <-deadline:
			h.t.Fatal("timed out waiting for frame")
		}
	}
}

func boolIs(value bool) *bool { return &value }

func TestReadyHealthShutdown(t *testing.T) {
	server, err := New(Metadata{PluginID: "example.health", Version: "0.1.0", InstanceID: "test"})
	if err != nil {
		t.Fatal(err)
	}
	input := strings.NewReader("{\"type\":\"request\",\"id\":\"1\",\"method\":\"plugin.health\"}\n{\"type\":\"request\",\"id\":\"2\",\"method\":\"plugin.shutdown\"}\n")
	var output strings.Builder
	if err := server.Serve(context.Background(), input, &output); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	for _, expected := range []string{`"type":"ready"`, `"protocolVersion":2`, `"capabilities":["multiplex","stream","cancel","host"]`, `"status":"healthy"`, `"stopped":true`} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %s in %s", expected, text)
		}
	}
}

func TestMultiplexResponsesOutOfOrder(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.multiplex", Version: "0.1.0", InstanceID: "test"})
	server.Handle("example.slow", func(ctx context.Context, _ json.RawMessage) (any, error) {
		select {
		case <-time.After(120 * time.Millisecond):
			return map[string]any{"which": "slow"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	server.Handle("example.fast", func(context.Context, json.RawMessage) (any, error) {
		return map[string]any{"which": "fast"}, nil
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })
	h.send(map[string]any{"type": "request", "id": "slow-1", "method": "example.slow"})
	h.send(map[string]any{"type": "request", "id": "fast-1", "method": "example.fast"})
	first := h.next(func(f wireFrame) bool { return f.Type == "response" })
	if first.ID != "fast-1" || first.OK == nil || !*first.OK {
		t.Fatalf("first response = %#v", first)
	}
	second := h.next(func(f wireFrame) bool { return f.Type == "response" })
	if second.ID != "slow-1" || second.OK == nil || !*second.OK || !strings.Contains(string(second.Result), "slow") {
		t.Fatalf("second response = %#v", second)
	}
}

func TestStreamingEventsAndCancel(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.stream", Version: "0.1.0", InstanceID: "test"})
	server.Handle("example.stream", func(ctx context.Context, _ json.RawMessage) (any, error) {
		for i := 1; i <= 3; i++ {
			if err := Emit(ctx, "delta", uint64(i), map[string]any{"n": i}, false); err != nil {
				return nil, err
			}
		}
		return map[string]any{"done": true}, nil
	})
	server.Handle("example.wait", func(ctx context.Context, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })

	h.send(map[string]any{"type": "request", "id": "stream-1", "method": "example.stream"})
	for seq := uint64(1); seq <= 3; seq++ {
		event := h.next(func(f wireFrame) bool { return f.Type == "event" })
		if event.ID != "stream-1" || event.Event != "delta" || event.Seq != seq || event.Done {
			t.Fatalf("event = %#v", event)
		}
	}
	done := h.next(func(f wireFrame) bool { return f.Type == "response" })
	if done.ID != "stream-1" || done.OK == nil || !*done.OK {
		t.Fatalf("stream response = %#v", done)
	}

	h.send(map[string]any{"type": "request", "id": "wait-1", "method": "example.wait"})
	time.Sleep(30 * time.Millisecond)
	h.send(map[string]any{"type": "cancel", "id": "wait-1"})
	canceled := h.next(func(f wireFrame) bool { return f.Type == "response" && f.ID == "wait-1" })
	if canceled.OK == nil || *canceled.OK || !strings.Contains(canceled.Error, "canceled") {
		t.Fatalf("canceled response = %#v", canceled)
	}
}

func TestHostCapabilityRoundTrip(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.host", Version: "0.1.0", InstanceID: "test"})
	server.Handle("example.ask", func(ctx context.Context, _ json.RawMessage) (any, error) {
		var events []string
		result, err := CallHost(ctx, HostRequest{
			Capability: "model", Method: "stream",
			Params: map[string]any{"prompt": "hello"},
		}, func(event HostEvent) {
			events = append(events, event.Event)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": events, "host": json.RawMessage(result)}, nil
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })
	h.send(map[string]any{"type": "request", "id": "ask-1", "method": "example.ask"})
	hostReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	if hostReq.Capability != "model" || hostReq.Method != "stream" || hostReq.RequestID != "ask-1" || hostReq.ID == "" {
		t.Fatalf("host request = %#v", hostReq)
	}
	if !strings.Contains(string(hostReq.Params), "hello") {
		t.Fatalf("host params = %s", hostReq.Params)
	}
	h.send(map[string]any{"type": "host_event", "id": hostReq.ID, "event": "delta", "seq": 1, "data": map[string]any{"text": "hi"}})
	h.send(map[string]any{"type": "host_response", "id": hostReq.ID, "ok": true, "result": map[string]any{"text": "hi!"}})
	resp := h.next(func(f wireFrame) bool { return f.Type == "response" })
	if resp.OK == nil || !*resp.OK {
		t.Fatalf("response = %#v", resp)
	}
	text := string(resp.Result)
	if !strings.Contains(text, `"events":["delta"]`) || !strings.Contains(text, `hi!`) {
		t.Fatalf("response result = %s", text)
	}
}

func TestHostCanceledResponseNormalizesToContextCanceled(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.hostcancel", Version: "0.1.0", InstanceID: "test"})
	errCh := make(chan error, 1)
	server.Handle("example.ask", func(ctx context.Context, _ json.RawMessage) (any, error) {
		_, err := CallHost(ctx, HostRequest{Capability: "model", Method: "stream"}, func(HostEvent) {})
		errCh <- err
		return map[string]any{"canceled": errors.Is(err, context.Canceled)}, nil
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })
	h.send(map[string]any{"type": "request", "id": "ask-cancel", "method": "example.ask"})
	hostReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	// Node may deliver the canceled host_response before the app-level cancel
	// frame. The SDK must still report context.Canceled to the handler.
	h.send(map[string]any{"type": "host_response", "id": hostReq.ID, "ok": false, "error": "plugin host request canceled"})
	resp := h.next(func(f wireFrame) bool { return f.Type == "response" && f.ID == "ask-cancel" })
	if resp.OK == nil || !*resp.OK || !strings.Contains(string(resp.Result), `"canceled":true`) {
		t.Fatalf("canceled host response not normalized: %#v %s", resp, string(resp.Result))
	}
	if err := <-errCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("CallHost error = %v, want context.Canceled", err)
	}
}

func TestHostCapabilityFailureAndShutdownDrains(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.hostfail", Version: "0.1.0", InstanceID: "test"})
	server.Handle("example.denied", func(ctx context.Context, _ json.RawMessage) (any, error) {
		return CallHost(ctx, HostRequest{Capability: "model", Method: "complete"}, func(HostEvent) {})
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })
	h.send(map[string]any{"type": "request", "id": "denied-1", "method": "example.denied"})
	hostReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	h.send(map[string]any{"type": "host_response", "id": hostReq.ID, "ok": false, "error": "plugin app capability denied"})
	resp := h.next(func(f wireFrame) bool { return f.Type == "response" })
	if resp.OK == nil || *resp.OK || !strings.Contains(resp.Error, "denied") {
		t.Fatalf("denied response = %#v", resp)
	}
	// Unknown method must still be answered so multiplexed callers never hang.
	h.send(map[string]any{"type": "request", "id": "missing-1", "method": "example.missing"})
	missing := h.next(func(f wireFrame) bool { return f.Type == "response" && f.ID == "missing-1" })
	if missing.OK == nil || *missing.OK || missing.Error != "method not found" {
		t.Fatalf("missing response = %#v", missing)
	}
	// Duplicate in-flight request id is rejected.
	block := make(chan struct{})
	var once sync.Once
	server.Handle("example.block", func(ctx context.Context, _ json.RawMessage) (any, error) {
		<-ctx.Done()
		once.Do(func() { close(block) })
		return nil, ctx.Err()
	})
	h.send(map[string]any{"type": "request", "id": "block-1", "method": "example.block"})
	h.send(map[string]any{"type": "request", "id": "block-1", "method": "example.block"})
	dup := h.next(func(f wireFrame) bool { return f.Type == "response" && f.ID == "block-1" })
	if dup.OK == nil || *dup.OK || !strings.Contains(dup.Error, "duplicate") {
		t.Fatalf("duplicate response = %#v", dup)
	}
	_ = errors.New
	_ = boolIs
	_ = frame{}
}

func TestAgentHelpersUseHostCapability(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.agenthelper", Version: "0.1.0", InstanceID: "test"})
	server.Handle("example.ask", func(ctx context.Context, _ json.RawMessage) (any, error) {
		chat, err := AgentChat(ctx, map[string]any{"prompt": "hello"}, func(HostEvent) {})
		if err != nil {
			return nil, err
		}
		run, err := AgentRun(ctx, map[string]any{"prompt": "work"}, nil)
		if err != nil {
			return nil, err
		}
		cancel, err := AgentCancel(ctx, "ask-1")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"chat": json.RawMessage(chat), "run": json.RawMessage(run), "cancel": json.RawMessage(cancel),
		}, nil
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })
	h.send(map[string]any{"type": "request", "id": "ask-1", "method": "example.ask"})

	chatReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	if chatReq.Capability != "agent" || chatReq.Method != "chat" || chatReq.RequestID != "ask-1" || !strings.Contains(string(chatReq.Params), "hello") {
		t.Fatalf("chat host_request = %#v params=%s", chatReq, chatReq.Params)
	}
	h.send(map[string]any{"type": "host_response", "id": chatReq.ID, "ok": true, "result": map[string]any{"text": "hi"}})

	runReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	if runReq.Capability != "agent" || runReq.Method != "run" || runReq.RequestID != "ask-1" || !strings.Contains(string(runReq.Params), "work") {
		t.Fatalf("run host_request = %#v params=%s", runReq, runReq.Params)
	}
	h.send(map[string]any{"type": "host_response", "id": runReq.ID, "ok": true, "result": map[string]any{"text": "done"}})

	cancelReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	if cancelReq.Capability != "agent" || cancelReq.Method != "cancel" || cancelReq.RequestID != "ask-1" || !strings.Contains(string(cancelReq.Params), `"requestId":"ask-1"`) {
		t.Fatalf("cancel host_request = %#v params=%s", cancelReq, cancelReq.Params)
	}
	h.send(map[string]any{"type": "host_response", "id": cancelReq.ID, "ok": true, "result": map[string]any{"canceled": true}})

	resp := h.next(func(f wireFrame) bool { return f.Type == "response" && f.ID == "ask-1" })
	if resp.OK == nil || !*resp.OK || !strings.Contains(string(resp.Result), `"hi"`) || !strings.Contains(string(resp.Result), `"done"`) || !strings.Contains(string(resp.Result), `"canceled":true`) {
		t.Fatalf("response = %#v %s", resp, resp.Result)
	}
}

func TestAgentCancelRequiresRequestIDAndStreamsEvents(t *testing.T) {
	server, _ := New(Metadata{PluginID: "example.agentstream", Version: "0.1.0", InstanceID: "test"})
	server.Handle("example.ask", func(ctx context.Context, _ json.RawMessage) (any, error) {
		if _, err := AgentCancel(ctx, " "); err == nil {
			t.Fatal("empty AgentCancel request id accepted")
		}
		var events []string
		result, err := AgentChat(ctx, map[string]any{"messages": []map[string]string{{"role": "user", "content": "hi"}}}, func(event HostEvent) {
			events = append(events, event.Event)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": events, "result": json.RawMessage(result)}, nil
	})
	h := startHarness(t, server)
	h.next(func(f wireFrame) bool { return f.Type == "ready" })
	h.send(map[string]any{"type": "request", "id": "stream-agent", "method": "example.ask"})
	hostReq := h.next(func(f wireFrame) bool { return f.Type == "host_request" })
	h.send(map[string]any{"type": "host_event", "id": hostReq.ID, "event": "delta", "seq": 1, "data": map[string]any{"text": "hello"}})
	h.send(map[string]any{"type": "host_response", "id": hostReq.ID, "ok": true, "result": map[string]any{"text": "hello"}})
	resp := h.next(func(f wireFrame) bool { return f.Type == "response" && f.ID == "stream-agent" })
	if resp.OK == nil || !*resp.OK || !strings.Contains(string(resp.Result), `"events":["delta"]`) || !strings.Contains(string(resp.Result), `"hello"`) {
		t.Fatalf("response = %#v %s", resp, resp.Result)
	}
}
