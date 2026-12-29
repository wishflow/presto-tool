package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const protocolVersion = "2025-06-18"

// Server implements the MCP stdio transport. Stdout is reserved for JSON-RPC.
type Server struct {
	In   io.Reader
	Out  io.Writer
	Tool *Tool
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) Serve(ctx context.Context) error {
	decoder := json.NewDecoder(s.In)
	encoder := json.NewEncoder(s.Out)
	encoder.SetEscapeHTML(false)
	for {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		result := s.handle(ctx, raw)
		if result == nil {
			continue
		}
		if err := encoder.Encode(result); err != nil {
			return err
		}
	}
}

func (s *Server) handle(ctx context.Context, raw json.RawMessage) *response {
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		return &response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}}
	}
	notification := len(req.ID) == 0
	switch req.Method {
	case "initialize":
		if notification {
			return nil
		}
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = protocolVersion
		}
		return ok(req.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "presto-tool", "version": "0.1.0"},
		})
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		if notification {
			return nil
		}
		return ok(req.ID, map[string]any{})
	case "tools/list":
		if notification {
			return nil
		}
		return ok(req.ID, map[string]any{"tools": []any{Spec()}})
	case "tools/call":
		if notification {
			return nil
		}
		return s.call(ctx, req)
	default:
		if notification {
			return nil
		}
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}}
	}
}

func (s *Server) call(ctx context.Context, req request) *response {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}}
	}
	if params.Name != ToolName {
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)}}
	}
	if s.Tool == nil {
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: "tool is not configured"}}
	}
	result, err := s.Tool.Call(ctx, params.Arguments)
	if err != nil {
		payload, _ := json.Marshal(map[string]any{"ok": false, "error": map[string]string{"message": err.Error()}})
		return ok(req.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": string(payload)}}, "isError": true})
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: "encode tool result: " + err.Error()}}
	}
	return ok(req.ID, map[string]any{"content": []any{map[string]any{"type": "text", "text": string(encoded)}}, "isError": false})
}

func ok(id json.RawMessage, result any) *response {
	return &response{JSONRPC: "2.0", ID: id, Result: result}
}
