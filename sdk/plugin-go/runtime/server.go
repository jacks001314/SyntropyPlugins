// Package runtime implements the stable stdio lifecycle protocol used by plugind.
package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"sync/atomic"
)

const ProtocolVersion = 2

// Capabilities advertised in the ready frame. Node requires multiplex, stream
// and cancel; host lets the plugin call Master-authorized host capabilities.
var Capabilities = []string{"multiplex", "stream", "cancel", "host"}

type Metadata struct {
	PluginID   string `json:"pluginId"`
	Version    string `json:"version"`
	InstanceID string `json:"instanceId"`
}

type Request struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Event is one incremental frame emitted while a request is still running.
type Event struct {
	Event string
	Seq   uint64
	Data  any
	Done  bool
}

// HostRequest is one plugin-initiated host capability call. Capability and
// Method are authorized by the Node and Master, never by the plugin itself.
type HostRequest struct {
	Capability string
	Method     string
	Params     any
}

// HostEvent is one incremental frame emitted by a host capability call.
type HostEvent struct {
	Event string
	Seq   uint64
	Data  json.RawMessage
	Done  bool
}

type Handler func(context.Context, json.RawMessage) (any, error)

type hostCaller func(context.Context, HostRequest, func(HostEvent)) (json.RawMessage, error)

type hostCallerKey struct{}
type requestIDKey struct{}

// withHost attaches the connection-bound host caller to a request context.
func withHost(ctx context.Context, caller hostCaller) context.Context {
	return context.WithValue(ctx, hostCallerKey{}, caller)
}

// withRequestID records the active app request id. Host requests carry it so
// the Node can bind them to the caller principal of that app call.
func withRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

func requestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestIDFromContext returns the active app request id attached by Serve.
// Plugins use it when a later app call needs to cancel or query a run that was
// started by an earlier app request.
func RequestIDFromContext(ctx context.Context) string {
	return requestIDFromContext(ctx)
}

type wireFrame struct {
	ProtocolVersion int             `json:"protocolVersion,omitempty"`
	Type            string          `json:"type"`
	ID              string          `json:"id,omitempty"`
	RequestID       string          `json:"requestId,omitempty"`
	Method          string          `json:"method,omitempty"`
	Params          json.RawMessage `json:"params,omitempty"`
	OK              *bool           `json:"ok,omitempty"`
	Result          json.RawMessage `json:"result,omitempty"`
	Error           string          `json:"error,omitempty"`
	Event           string          `json:"event,omitempty"`
	Seq             uint64          `json:"seq,omitempty"`
	Data            json.RawMessage `json:"data,omitempty"`
	Done            bool            `json:"done,omitempty"`
	Capability      string          `json:"capability,omitempty"`
}

type pendingHost struct {
	emit func(HostEvent)
	done chan hostResponse
}

type hostResponse struct {
	result json.RawMessage
	err    error
}

type Server struct {
	metadata Metadata
	handlers map[string]Handler
	mu       sync.RWMutex

	writeMu sync.Mutex
	encoder *json.Encoder

	activeMu sync.Mutex
	active   map[string]context.CancelFunc
	hostsMu  sync.Mutex
	hosts    map[string]*pendingHost
	nextHost atomic.Uint64
}

func New(metadata Metadata) (*Server, error) {
	if metadata.PluginID == "" || metadata.Version == "" || metadata.InstanceID == "" {
		return nil, errors.New("plugin id, version and instance id are required")
	}
	server := &Server{
		metadata: metadata,
		handlers: map[string]Handler{},
		active:   map[string]context.CancelFunc{},
		hosts:    map[string]*pendingHost{},
	}
	server.Handle("plugin.health", func(context.Context, json.RawMessage) (any, error) {
		return map[string]any{"status": "healthy", "pluginId": metadata.PluginID, "version": metadata.Version, "instanceId": metadata.InstanceID}, nil
	})
	return server, nil
}

func (s *Server) Handle(method string, handler Handler) {
	if method == "" || handler == nil {
		panic("runtime: method and handler are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.handlers[method]; exists {
		panic("runtime: duplicate method " + method)
	}
	s.handlers[method] = handler
}

// Emit writes one incremental event for the request identified by ctx. Handlers
// use it for streaming methods such as model output deltas.
func Emit(ctx context.Context, event string, seq uint64, data any, done bool) error {
	server, _ := ctx.Value(serverKey).(*Server)
	id := requestIDFromContext(ctx)
	if server == nil || id == "" {
		return errors.New("runtime: event emitted outside a request")
	}
	raw, err := encodeOptional(data)
	if err != nil {
		return err
	}
	return server.write(wireFrame{
		ProtocolVersion: ProtocolVersion,
		Type:            "event",
		ID:              id,
		Event:           event,
		Seq:             seq,
		Data:            raw,
		Done:            done,
	})
}

type serverCtxKey struct{}

var serverKey serverCtxKey

// WithHostCaller attaches a host capability caller to ctx. Node binds this
// caller to the active plugin app principal from the incoming request id.
func WithHostCaller(ctx context.Context, caller func(context.Context, HostRequest, func(HostEvent)) (json.RawMessage, error)) context.Context {
	return withHost(ctx, hostCaller(caller))
}

// CallHost invokes an authorized host capability from inside a request. The
// host may emit events through onEvent before returning its final result.
func CallHost(ctx context.Context, request HostRequest, onEvent func(HostEvent)) (json.RawMessage, error) {
	caller, _ := ctx.Value(hostCallerKey{}).(hostCaller)
	if caller == nil {
		return nil, errors.New("runtime: host capabilities are unavailable")
	}
	return caller(ctx, request, onEvent)
}

// AgentChat calls the lightweight Node-local agent.chat capability for one
// no-tool question-answer turn. It is a convenience wrapper over CallHost.
func AgentChat(ctx context.Context, params any, onEvent func(HostEvent)) (json.RawMessage, error) {
	return CallHost(ctx, HostRequest{Capability: "agent", Method: "chat", Params: params}, onEvent)
}

// AgentRun calls the full Node-local agent.run loop for the bound Agent. The
// model can invoke manifest-declared agent.tools callbacks while it runs.
func AgentRun(ctx context.Context, params any, onEvent func(HostEvent)) (json.RawMessage, error) {
	return CallHost(ctx, HostRequest{Capability: "agent", Method: "run", Params: params}, onEvent)
}

// AgentCancel asks the Node to cancel a running agent.chat/agent.run call by
// its app request id. It is idempotent and reports whether a run was found.
func AgentCancel(ctx context.Context, requestID string) (json.RawMessage, error) {
	if strings.TrimSpace(requestID) == "" {
		return nil, errors.New("runtime: agent cancel requires requestId")
	}
	return CallHost(ctx, HostRequest{Capability: "agent", Method: "cancel", Params: map[string]any{"requestId": requestID}}, nil)
}

func (s *Server) Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	s.writeMu.Lock()
	s.encoder = json.NewEncoder(output)
	s.writeMu.Unlock()
	// The ready frame is written explicitly so it stays byte-compatible with
	// the Node parser (flat fields, not nested).
	if err := s.write(map[string]any{
		"type":            "ready",
		"protocolVersion": ProtocolVersion,
		"pluginId":        s.metadata.PluginID,
		"version":         s.metadata.Version,
		"instanceId":      s.metadata.InstanceID,
		"capabilities":    Capabilities,
	}); err != nil {
		return fmt.Errorf("write ready frame: %w", err)
	}
	readCtx, stop := context.WithCancel(ctx)
	defer stop()

	var wg sync.WaitGroup
	shutdown := make(chan struct{}, 1)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	for scanner.Scan() {
		var frame wireFrame
		if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
			return fmt.Errorf("decode frame: %w", err)
		}
		switch frame.Type {
		case "request":
			if frame.ID == "" || frame.Method == "" {
				_ = s.write(wireFrame{ProtocolVersion: ProtocolVersion, Type: "response", ID: frame.ID, OK: boolPtr(false), Error: "request id and method are required"})
				continue
			}
			if frame.Method == "plugin.shutdown" {
				_ = s.write(wireFrame{ProtocolVersion: ProtocolVersion, Type: "response", ID: frame.ID, OK: boolPtr(true), Result: json.RawMessage(`{"stopped":true}`)})
				stop()
				select {
				case shutdown <- struct{}{}:
				default:
				}
				// Give in-flight handlers a moment to observe cancellation.
				wg.Wait()
				return nil
			}
			reqCtx, cancel := context.WithCancel(readCtx)
			reqCtx = withServer(reqCtx, s)
			reqCtx = withHost(reqCtx, s.callHost)
			reqCtx = withRequestID(reqCtx, frame.ID)
			s.activeMu.Lock()
			if _, duplicate := s.active[frame.ID]; duplicate {
				s.activeMu.Unlock()
				cancel()
				_ = s.write(wireFrame{ProtocolVersion: ProtocolVersion, Type: "response", ID: frame.ID, OK: boolPtr(false), Error: "duplicate request id"})
				continue
			}
			s.active[frame.ID] = cancel
			s.activeMu.Unlock()
			wg.Add(1)
			go func(id, method string, params json.RawMessage) {
				defer wg.Done()
				defer func() {
					s.activeMu.Lock()
					delete(s.active, id)
					s.activeMu.Unlock()
					cancel()
				}()
				s.dispatch(reqCtx, id, method, params)
			}(frame.ID, frame.Method, frame.Params)
		case "cancel":
			s.activeMu.Lock()
			cancel := s.active[frame.ID]
			s.activeMu.Unlock()
			if cancel != nil {
				cancel()
			}
		case "host_response":
			s.resolveHost(frame)
		case "host_event":
			s.emitHost(frame)
		default:
			log.Printf("runtime: ignoring unsupported frame type %q", frame.Type)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read frame: %w", err)
	}
	stop()
	wg.Wait()
	return nil
}

func withServer(ctx context.Context, server *Server) context.Context {
	return context.WithValue(ctx, serverKey, server)
}

func (s *Server) dispatch(ctx context.Context, id, method string, params json.RawMessage) {
	s.mu.RLock()
	handler := s.handlers[method]
	s.mu.RUnlock()
	if handler == nil {
		_ = s.write(wireFrame{ProtocolVersion: ProtocolVersion, Type: "response", ID: id, OK: boolPtr(false), Error: "method not found"})
		return
	}
	result, err := handler(ctx, params)
	reply := wireFrame{ProtocolVersion: ProtocolVersion, Type: "response", ID: id, OK: boolPtr(err == nil)}
	if err != nil {
		reply.Error = err.Error()
	} else {
		raw, encodeErr := encodeOptional(result)
		if encodeErr != nil {
			reply.OK = boolPtr(false)
			reply.Error = "encode response: " + encodeErr.Error()
		} else {
			reply.Result = raw
		}
	}
	_ = s.write(reply)
}

func (s *Server) callHost(ctx context.Context, request HostRequest, onEvent func(HostEvent)) (json.RawMessage, error) {
	if request.Capability == "" || request.Method == "" {
		return nil, errors.New("runtime: host capability and method are required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	params, err := encodeOptional(request.Params)
	if err != nil {
		return nil, err
	}
	hostID := fmt.Sprintf("host-%d", s.nextHost.Add(1))
	pending := &pendingHost{emit: onEvent, done: make(chan hostResponse, 1)}
	s.hostsMu.Lock()
	s.hosts[hostID] = pending
	s.hostsMu.Unlock()
	defer func() {
		s.hostsMu.Lock()
		delete(s.hosts, hostID)
		s.hostsMu.Unlock()
	}()
	if err := s.write(wireFrame{
		ProtocolVersion: ProtocolVersion,
		Type:            "host_request",
		ID:              hostID,
		RequestID:       requestIDFromContext(ctx),
		Capability:      request.Capability,
		Method:          request.Method,
		Params:          params,
	}); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		_ = s.write(wireFrame{ProtocolVersion: ProtocolVersion, Type: "cancel", ID: hostID})
		return nil, ctx.Err()
	case response := <-pending.done:
		// The owning app call may have been canceled while this capability
		// response was already on the wire. Prefer the local cancellation so
		// callers see context.Canceled regardless of frame ordering.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return response.result, response.err
	}
}

// hostCanceledMessage is the error Node reports in a host_response when the
// host capability call was aborted because its owning app request was
// canceled. Node may deliver that host_response before the app-level cancel
// frame, so the SDK normalizes it to context.Canceled for the handler.
const hostCanceledMessage = "plugin host request canceled"

func (s *Server) resolveHost(frame wireFrame) {
	s.hostsMu.Lock()
	pending := s.hosts[frame.ID]
	s.hostsMu.Unlock()
	if pending == nil {
		return
	}
	if frame.OK == nil || !*frame.OK {
		message := frame.Error
		if message == "" {
			message = "host capability failed"
		}
		if message == hostCanceledMessage {
			pending.done <- hostResponse{err: context.Canceled}
			return
		}
		pending.done <- hostResponse{err: errors.New(message)}
		return
	}
	pending.done <- hostResponse{result: append(json.RawMessage(nil), frame.Result...)}
}

func (s *Server) emitHost(frame wireFrame) {
	s.hostsMu.Lock()
	pending := s.hosts[frame.ID]
	s.hostsMu.Unlock()
	if pending == nil || pending.emit == nil {
		return
	}
	pending.emit(HostEvent{Event: frame.Event, Seq: frame.Seq, Data: append(json.RawMessage(nil), frame.Data...), Done: frame.Done})
}

func (s *Server) write(frame any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.encoder == nil {
		return errors.New("runtime: server is not serving")
	}
	return s.encoder.Encode(frame)
}

func boolPtr(value bool) *bool { return &value }

func encodeOptional(value any) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	if raw, ok := value.(json.RawMessage); ok {
		return append(json.RawMessage(nil), raw...), nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return raw, nil
}
