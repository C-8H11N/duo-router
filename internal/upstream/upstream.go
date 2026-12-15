// Package upstream talks to OpenAI-compatible chat completion endpoints.
package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ToolCall mirrors the OpenAI tool call object.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Result is a parsed non-streaming answer.
type Result struct {
	Content      string
	ToolCalls    []ToolCall
	PromptTokens int
	OutTokens    int
	Refused      bool
	Empty        bool
	Err          error
}

// Client wraps an HTTP client with a base URL and key.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New creates a client for one endpoint.
func New(baseURL, apiKey string, timeout time.Duration) *Client {
	return &Client{
		BaseURL: baseURL,
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: timeout},
	}
}

func (c *Client) do(ctx context.Context, payload map[string]any) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	return c.HTTP.Do(req)
}

// Chat performs a non-streaming completion and parses the answer.
func (c *Client) Chat(ctx context.Context, payload map[string]any) Result {
	resp, err := c.do(ctx, payload)
	if err != nil {
		return Result{Err: err}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{Err: fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(data), 200))}
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content   string     `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return Result{Err: err}
	}
	if len(parsed.Choices) == 0 {
		return Result{Empty: true}
	}
	msg := parsed.Choices[0].Message
	r := Result{
		Content:      msg.Content,
		ToolCalls:    msg.ToolCalls,
		PromptTokens: parsed.Usage.PromptTokens,
		OutTokens:    parsed.Usage.CompletionTokens,
	}
	r.Empty = r.Content == "" && len(r.ToolCalls) == 0
	return r
}

// Stream performs a streaming completion and returns the live response.
func (c *Client) Stream(ctx context.Context, payload map[string]any) (*http.Response, error) {
	payload["stream"] = true
	return c.do(ctx, payload)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
