// Package api exposes the HTTP interface of duo-router.
package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/C-8H11N/duo-router/internal/anthropic"
	"github.com/C-8H11N/duo-router/internal/config"
	"github.com/C-8H11N/duo-router/internal/router"
	"github.com/C-8H11N/duo-router/internal/upstream"
	"github.com/C-8H11N/duo-router/internal/webui"
)

// Server wires the config store to HTTP handlers.
type Server struct {
	Store   *config.Store
	Version string
}

// New creates the API server.
func New(store *config.Store, version string) *Server {
	return &Server{Store: store, Version: version}
}

// Handler returns the root mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/test", s.handleTest)
	mux.HandleFunc("/api/controls", s.handleControls)
	mux.HandleFunc("/api/control", s.handleControls)
	mux.HandleFunc("/v1/models", s.handleModels)
	mux.HandleFunc("/v1/chat/completions", s.handleOpenAI)
	mux.HandleFunc("/chat/completions", s.handleOpenAI)
	mux.HandleFunc("/v1/messages", s.handleAnthropic)
	mux.HandleFunc("/", webui.Handler())
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(data)
}

func readBody(r *http.Request) map[string]any {
	body := map[string]any{}
	data, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	_ = json.Unmarshal(data, &body)
	return body
}

// ---------------- basic endpoints ----------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "duo-router", "version": s.Version})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.Store.Get()
	localUp := localHealthy(cfg.Local.BaseURL)
	writeJSON(w, http.StatusOK, map[string]any{
		"service":     "duo-router",
		"version":     s.Version,
		"mode":        cfg.Server.DefaultMode,
		"local":       map[string]any{"base_url": cfg.Local.BaseURL, "model": cfg.Local.Model, "up": localUp},
		"cloud":       map[string]any{"base_url": cfg.Cloud.BaseURL, "model": cfg.Cloud.Model, "key_set": cfg.Cloud.APIKey != ""},
		"sanitize":    map[string]any{"enabled": cfg.Sanitize.Enabled},
		"config_path": s.Store.Path(),
	})
}

func localHealthy(base string) bool {
	base = config.NormalizeBase(base)
	root := strings.TrimSuffix(base, "/v1")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(root + "/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode < 500
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, s.Store.Get())
		return
	}
	data, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	cfg, err := s.Store.Update(data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data": []any{
			map[string]any{"id": "duo", "object": "model", "owned_by": "duo-router"},
			map[string]any{"id": "duo-local", "object": "model", "owned_by": "duo-router"},
			map[string]any{"id": "duo-cloud", "object": "model", "owned_by": "duo-router"},
		},
	})
}

func (s *Server) handleTest(w http.ResponseWriter, r *http.Request) {
	body := readBody(r)
	question, _ := body["question"].(string)
	mode, _ := body["mode"].(string)
	cfg := s.Store.Get()
	if mode == "" {
		mode = cfg.Server.DefaultMode
	}
	maxTokens := 1024
	if v, ok := body["max_tokens"].(float64); ok && v > 0 {
		maxTokens = int(v)
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	res := router.Route(ctx, &cfg, mode,
		[]map[string]any{{"role": "user", "content": question}}, maxTokens, 0.3, nil, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"by":            res.By,
		"content":       res.Content,
		"reason":        renderReason(res.Reason),
		"sanitized":     res.Sanitized,
		"sanitize_hits": res.SanitizeHits,
		"cloud_prompt":  res.CloudPrompt,
		"elapsed":       time.Since(start).Seconds(),
	})
}

func renderReason(r string) string {
	if r == "" {
		return ""
	}
	return r
}

// handleControls lists the panel buttons (GET /api/controls) or runs one of
// them (POST /api/control {"id": "..."}). Commands come from the config file.
func (s *Server) handleControls(w http.ResponseWriter, r *http.Request) {
	cfg := s.Store.Get()
	if r.Method == http.MethodGet {
		if cfg.Controls == nil {
			cfg.Controls = []config.Control{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"controls": cfg.Controls})
		return
	}
	body := readBody(r)
	id, _ := body["id"].(string)
	var target *config.Control
	for i := range cfg.Controls {
		if cfg.Controls[i].ID == id {
			target = &cfg.Controls[i]
			break
		}
	}
	if target == nil || strings.TrimSpace(target.Command) == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown control: " + id})
		return
	}
	timeout := target.TimeoutSec
	if timeout <= 0 {
		timeout = 180
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd", "/c", target.Command)
	if target.Workdir != "" {
		cmd.Dir = target.Workdir
	}
	out, err := cmd.CombinedOutput()
	exitCode := 0
	if err != nil {
		exitCode = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		}
	}
	output := string(out)
	if len(output) > 4000 {
		output = output[:4000] + "…"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        err == nil,
		"exit_code": exitCode,
		"output":    output,
	})
}

// ---------------- OpenAI ----------------

type openAIRequest struct {
	Model       string           `json:"model"`
	Messages    []map[string]any `json:"messages"`
	MaxTokens   int              `json:"max_tokens"`
	MaxTokens2  int              `json:"max_completion_tokens"`
	Temperature float64          `json:"temperature"`
	Stream      bool             `json:"stream"`
	Tools       []map[string]any `json:"tools"`
	ToolChoice  any              `json:"tool_choice"`
	DuoMode     string           `json:"duo_mode"`
}

func (s *Server) handleOpenAI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req openAIRequest
	data, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err := json.Unmarshal(data, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	cfg := s.Store.Get()
	mode := req.DuoMode
	switch req.Model {
	case "duo-local":
		mode = "local_only"
	case "duo-cloud":
		mode = "cloud_only"
	}
	if mode == "" {
		mode = cfg.Server.DefaultMode
	}
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = req.MaxTokens2
	}
	if maxTokens == 0 {
		maxTokens = 4096
	}

	if req.Stream && (mode == "local_only" || mode == "cloud_only") {
		s.streamPassthrough(w, r, &cfg, mode, req.Messages, maxTokens, req.Temperature, req.Tools, req.ToolChoice)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	res := router.Route(ctx, &cfg, mode, req.Messages, maxTokens, req.Temperature, req.Tools, req.ToolChoice)
	model := cfg.Cloud.Model
	if res.By == "local" {
		model = cfg.Local.Model
	}

	if !req.Stream {
		msg := map[string]any{"role": "assistant", "content": res.Content}
		if len(res.ToolCalls) > 0 {
			msg["tool_calls"] = res.ToolCalls
		}
		finish := "stop"
		if len(res.ToolCalls) > 0 {
			finish = "tool_calls"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      "chatcmpl-" + randomID(),
			"object":  "chat.completion",
			"created": time.Now().Unix(),
			"model":   model,
			"choices": []any{map[string]any{"index": 0, "finish_reason": finish, "message": msg}},
			"duo": map[string]any{
				"answered_by":     res.By,
				"mode":            mode,
				"fallback_reason": renderReason(res.Reason),
				"sanitized":       res.Sanitized,
				"sanitize_hits":   res.SanitizeHits,
			},
			"usage": map[string]any{"prompt_tokens": res.InputTokens, "completion_tokens": res.OutputTokens,
				"total_tokens": res.InputTokens + res.OutputTokens},
		})
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	base := map[string]any{"id": "chatcmpl-" + randomID(), "object": "chat.completion.chunk",
		"created": time.Now().Unix(), "model": model}
	sendDelta := func(delta map[string]any, finish any, extra map[string]any) {
		chunk := map[string]any{}
		for k, v := range base {
			chunk[k] = v
		}
		chunk["choices"] = []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}
		for k, v := range extra {
			chunk[k] = v
		}
		writeSSE(w, chunk)
		flusher.Flush()
	}
	sendDelta(map[string]any{"role": "assistant", "content": ""}, nil, nil)
	for _, part := range chunkString(res.Content, 40) {
		sendDelta(map[string]any{"content": part}, nil, nil)
	}
	if len(res.ToolCalls) > 0 {
		var calls []any
		for i, tc := range res.ToolCalls {
			calls = append(calls, map[string]any{
				"index": i, "id": tc.ID, "type": "function",
				"function": map[string]any{"name": tc.Function.Name, "arguments": tc.Function.Arguments},
			})
		}
		sendDelta(map[string]any{"tool_calls": calls}, nil, nil)
	}
	sendDelta(map[string]any{}, "stop", map[string]any{"duo": map[string]any{
		"answered_by": res.By, "mode": mode,
		"fallback_reason": renderReason(res.Reason),
		"sanitized":       res.Sanitized, "sanitize_hits": res.SanitizeHits,
	}})
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
	flusher.Flush()
}

func (s *Server) streamPassthrough(w http.ResponseWriter, r *http.Request, cfg *config.Config,
	mode string, messages []map[string]any, maxTokens int, temperature float64,
	tools []map[string]any, toolChoice any) {

	endpoint := cfg.Local
	if mode == "cloud_only" {
		endpoint = cfg.Cloud
	}
	client := upstream.New(config.NormalizeBase(endpoint.BaseURL), endpoint.APIKey, 10*time.Minute)
	payload := map[string]any{
		"model": endpoint.Model, "messages": messages,
		"max_tokens": maxTokens, "temperature": temperature,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		if toolChoice != nil {
			payload["tool_choice"] = toolChoice
		}
	}
	resp, err := client.Stream(r.Context(), payload)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 1<<20), 8<<20)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "data: [DONE]") {
			continue // replace the upstream terminator with ours, after the duo chunk
		}
		_, _ = w.Write([]byte(line + "\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
	}
	answeredBy := "local"
	if mode == "cloud_only" {
		answeredBy = "cloud"
	}
	meta := map[string]any{"id": "chatcmpl-" + randomID(), "object": "chat.completion.chunk",
		"created": time.Now().Unix(), "model": endpoint.Model,
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
		"duo":     map[string]any{"answered_by": answeredBy, "mode": mode},
	}
	writeSSE(w, meta)
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
	if flusher != nil {
		flusher.Flush()
	}
}

// ---------------- Anthropic ----------------

func (s *Server) handleAnthropic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var req anthropic.Request
	data, _ := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err := json.Unmarshal(data, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	cfg := s.Store.Get()
	mode := req.DuoMode
	if mode == "" {
		mode = cfg.Server.DefaultMode
	}
	messages, tools, toolChoice := anthropic.ToOpenAI(req)
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	res := router.Route(ctx, &cfg, mode, messages, maxTokens, req.Temperature, tools, toolChoice)
	model := cfg.Cloud.Model
	if res.By == "local" {
		model = cfg.Local.Model
	}
	payload := anthropic.ToResponse(res.By, res.Content, res.ToolCalls, model, res.InputTokens, res.OutputTokens)

	if !req.Stream {
		writeJSON(w, http.StatusOK, payload)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	send := func(event string, data map[string]any) {
		payload, _ := json.Marshal(data)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload)
		flusher.Flush()
	}
	send("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": payload["id"], "type": "message", "role": "assistant", "model": model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": res.InputTokens, "output_tokens": 0},
	}})
	for idx, blockAny := range payload["content"].([]any) {
		block := blockAny.(map[string]any)
		switch block["type"] {
		case "text":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": idx,
				"content_block": map[string]any{"type": "text", "text": ""}})
			text, _ := block["text"].(string)
			for _, part := range chunkString(text, 40) {
				send("content_block_delta", map[string]any{"type": "content_block_delta", "index": idx,
					"delta": map[string]any{"type": "text_delta", "text": part}})
			}
		case "tool_use":
			send("content_block_start", map[string]any{"type": "content_block_start", "index": idx,
				"content_block": map[string]any{"type": "tool_use", "id": block["id"],
					"name": block["name"], "input": map[string]any{}}})
			args, _ := json.Marshal(block["input"])
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": idx,
				"delta": map[string]any{"type": "input_json_delta", "partial_json": string(args)}})
		}
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": idx})
	}
	send("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": payload["stop_reason"], "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": res.OutputTokens}})
	send("message_stop", map[string]any{"type": "message_stop"})
}

// ---------------- helpers ----------------

func writeSSE(w io.Writer, v any) {
	data, _ := json.Marshal(v)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
}

func chunkString(s string, n int) []string {
	if s == "" {
		return nil
	}
	step := len([]rune(s)) / n
	if step < 1 {
		step = 1
	}
	runes := []rune(s)
	var out []string
	for i := 0; i < len(runes); i += step {
		end := i + step
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
	}
	return out
}

func randomID() string {
	return fmt.Sprintf("%d%06d", time.Now().UnixNano(), time.Now().UnixNano()%1000000)
}

var errNotSupported = errors.New("not supported")
