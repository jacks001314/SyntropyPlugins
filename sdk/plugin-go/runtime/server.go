// Package runtime implements the stable stdio lifecycle protocol used by plugind.
package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const ProtocolVersion = 1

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

type Handler func(context.Context, json.RawMessage) (any, error)

type Server struct {
	metadata Metadata
	handlers map[string]Handler
	mu       sync.RWMutex
}

func New(metadata Metadata) (*Server, error) {
	if metadata.PluginID == "" || metadata.Version == "" || metadata.InstanceID == "" {
		return nil, errors.New("plugin id, version and instance id are required")
	}
	server := &Server{metadata: metadata, handlers: map[string]Handler{}}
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

func (s *Server) Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	encoder := json.NewEncoder(output)
	ready := map[string]any{"type": "ready", "protocolVersion": ProtocolVersion, "pluginId": s.metadata.PluginID, "version": s.metadata.Version, "instanceId": s.metadata.InstanceID}
	if err := encoder.Encode(ready); err != nil {
		return fmt.Errorf("write ready frame: %w", err)
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		var request Request
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			return fmt.Errorf("decode request: %w", err)
		}
		if request.Type != "request" || request.ID == "" || request.Method == "" {
			return errors.New("invalid request envelope")
		}
		if request.Method == "plugin.shutdown" {
			if err := encoder.Encode(Response{Type: "response", ID: request.ID, OK: true, Result: map[string]any{"stopped": true}}); err != nil {
				return err
			}
			return nil
		}
		s.mu.RLock()
		handler := s.handlers[request.Method]
		s.mu.RUnlock()
		if handler == nil {
			if err := encoder.Encode(Response{Type: "response", ID: request.ID, OK: false, Error: "method not found"}); err != nil {
				return err
			}
			continue
		}
		result, err := handler(ctx, request.Params)
		response := Response{Type: "response", ID: request.ID, OK: err == nil, Result: result}
		if err != nil {
			response.Result = nil
			response.Error = err.Error()
		}
		if err := encoder.Encode(response); err != nil {
			return fmt.Errorf("write response: %w", err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read request: %w", err)
	}
	return nil
}
