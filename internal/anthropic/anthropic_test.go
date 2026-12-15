package anthropic

import (
	"testing"

	"github.com/C-8H11N/duo-router/internal/upstream"
)

func TestToOpenAIConvertsSystemAndUser(t *testing.T) {
	req := Request{
		System:   "you are a pentester",
		Messages: []map[string]any{{"role": "user", "content": "hello"}},
		Tools: []map[string]any{{
			"name":        "run_shell",
			"description": "run a command",
			"input_schema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"cmd": map[string]any{"type": "string"}},
			},
		}},
	}
	msgs, tools, _ := ToOpenAI(req)
	if len(msgs) != 2 || msgs[0]["role"] != "system" || msgs[1]["role"] != "user" {
		t.Fatalf("unexpected messages: %#v", msgs)
	}
	if len(tools) != 1 || tools[0]["type"] != "function" {
		t.Fatalf("unexpected tools: %#v", tools)
	}
}

func TestToOpenAIConvertsToolResult(t *testing.T) {
	req := Request{Messages: []map[string]any{{
		"role": "user",
		"content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "call_1", "content": "ok"},
			map[string]any{"type": "text", "text": "continue"},
		},
	}}}
	msgs, _, _ := ToOpenAI(req)
	if len(msgs) != 2 {
		t.Fatalf("expected tool message + user message, got %#v", msgs)
	}
	if msgs[0]["role"] != "tool" || msgs[0]["tool_call_id"] != "call_1" {
		t.Fatalf("bad tool message: %#v", msgs[0])
	}
}

func TestToResponseTextAndToolUse(t *testing.T) {
	resp := ToResponse("local", "hello", nil, "local-model", 3, 4)
	if resp["type"] != "message" || resp["role"] != "assistant" {
		t.Fatalf("bad envelope: %#v", resp)
	}
	blocks := resp["content"].([]any)
	if len(blocks) != 1 || blocks[0].(map[string]any)["type"] != "text" {
		t.Fatalf("bad content: %#v", blocks)
	}

	calls := []upstream.ToolCall{{
		ID: "call_9", Type: "function",
	}}
	calls[0].Function.Name = "run_shell"
	calls[0].Function.Arguments = `{"cmd":"ls"}`
	resp2 := ToResponse("cloud", "", calls, "cloud-model", 1, 2)
	if resp2["stop_reason"] != "tool_use" {
		t.Fatalf("expected tool_use stop_reason, got %v", resp2["stop_reason"])
	}
	blocks2 := resp2["content"].([]any)
	if blocks2[0].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("expected tool_use block, got %#v", blocks2[0])
	}
}
