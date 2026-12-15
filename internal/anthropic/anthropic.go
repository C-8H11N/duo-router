// Package anthropic converts between the Anthropic Messages API and the
// OpenAI Chat Completions API used by the upstream models.
package anthropic

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"

	"github.com/C-8H11N/duo-router/internal/upstream"
)

// Request is the subset of an Anthropic messages body the router needs.
type Request struct {
	Model       string           `json:"model"`
	System      any              `json:"system"`
	Messages    []map[string]any `json:"messages"`
	MaxTokens   int              `json:"max_tokens"`
	Temperature float64          `json:"temperature"`
	Tools       []map[string]any `json:"tools"`
	ToolChoice  any              `json:"tool_choice"`
	Stream      bool             `json:"stream"`
	DuoMode     string           `json:"duo_mode"`
}

// ToOpenAI converts an Anthropic request into OpenAI messages and tools.
func ToOpenAI(req Request) (messages []map[string]any, tools []map[string]any, toolChoice any) {
	if req.System != nil {
		if s := textOf(req.System); s != "" {
			messages = append(messages, map[string]any{"role": "system", "content": s})
		}
	}
	for _, m := range req.Messages {
		role, _ := m["role"].(string)
		content := m["content"]
		if role == "assistant" {
			messages = append(messages, convertAssistant(content))
			continue
		}
		messages = append(messages, convertUser(content)...)
	}
	for _, t := range req.Tools {
		name, _ := t["name"].(string)
		desc, _ := t["description"].(string)
		schema := t["input_schema"]
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		tools = append(tools, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name": name, "description": desc, "parameters": schema,
			},
		})
	}
	if req.ToolChoice != nil {
		toolChoice = "auto"
	}
	return messages, tools, toolChoice
}

func convertAssistant(content any) map[string]any {
	out := map[string]any{"role": "assistant", "content": nil}
	var text string
	var calls []map[string]any
	switch v := content.(type) {
	case string:
		text = v
	case []any:
		for _, block := range v {
			b, ok := block.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := b["type"].(string)
			switch typ {
			case "text":
				if s, _ := b["text"].(string); s != "" {
					text += s
				}
			case "tool_use":
				id, _ := b["id"].(string)
				if id == "" {
					id = "call_" + randomHex(12)
				}
				name, _ := b["name"].(string)
				args, _ := json.Marshal(b["input"])
				calls = append(calls, map[string]any{
					"id": id, "type": "function",
					"function": map[string]any{"name": name, "arguments": string(args)},
				})
			}
		}
	}
	if text != "" {
		out["content"] = text
	}
	if len(calls) > 0 {
		out["tool_calls"] = calls
	}
	return out
}

func convertUser(content any) []map[string]any {
	switch v := content.(type) {
	case string:
		return []map[string]any{{"role": "user", "content": v}}
	case []any:
		var parts []any
		var tools []map[string]any
		for _, block := range v {
			b, ok := block.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := b["type"].(string)
			switch typ {
			case "text":
				if s, _ := b["text"].(string); s != "" {
					parts = append(parts, map[string]any{"type": "text", "text": s})
				}
			case "image":
				if src, ok := b["source"].(map[string]any); ok {
					if data, _ := src["data"].(string); data != "" {
						mtype, _ := src["media_type"].(string)
						if mtype == "" {
							mtype = "image/png"
						}
						parts = append(parts, map[string]any{
							"type": "image_url",
							"image_url": map[string]any{
								"url": "data:" + mtype + ";base64," + data,
							},
						})
					}
				}
			case "tool_result":
				id, _ := b["tool_use_id"].(string)
				tools = append(tools, map[string]any{
					"role": "tool", "tool_call_id": id, "content": textOf(b["content"]),
				})
			}
		}
		out := append([]map[string]any{}, tools...)
		if len(parts) > 0 {
			out = append(out, map[string]any{"role": "user", "content": parts})
		}
		return out
	}
	return nil
}

// ToResponse renders a routed answer as an Anthropic message object.
func ToResponse(by, content string, calls []upstream.ToolCall, model string,
	inputTokens, outputTokens int) map[string]any {
	blocks := []any{}
	for _, tc := range calls {
		args := map[string]any{}
		_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
		if args == nil {
			args = map[string]any{}
		}
		id := tc.ID
		if id == "" {
			id = "toolu_" + randomHex(12)
		}
		blocks = append(blocks, map[string]any{
			"type": "tool_use", "id": id, "name": tc.Function.Name, "input": args,
		})
	}
	if content != "" || len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"type": "text", "text": content})
	}
	stop := "end_turn"
	if len(calls) > 0 {
		stop = "tool_use"
	}
	return map[string]any{
		"id":            "msg_" + randomHex(12),
		"type":          "message",
		"role":          "assistant",
		"model":         model,
		"content":       blocks,
		"stop_reason":   stop,
		"stop_sequence": nil,
		"usage":         map[string]any{"input_tokens": inputTokens, "output_tokens": outputTokens},
	}
}

func textOf(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		out := ""
		for _, b := range t {
			if bm, ok := b.(map[string]any); ok {
				switch bm["type"] {
				case "text":
					if s, _ := bm["text"].(string); s != "" {
						out += s
					}
				case "tool_result":
					out += textOf(bm["content"])
				}
			}
		}
		return out
	}
	return ""
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)[:n]
}
