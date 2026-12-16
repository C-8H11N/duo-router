// Package router decides which model answers a request, and rewrites prompts
// before they leave the machine when sanitizing is enabled.
package router

import (
	"context"
	"strings"
	"time"

	"github.com/C-8H11N/duo-router/internal/config"
	"github.com/C-8H11N/duo-router/internal/redact"
	"github.com/C-8H11N/duo-router/internal/upstream"
)

// Result of a routed request.
type Result struct {
	By           string // "cloud" or "local"
	Content      string
	ToolCalls    []upstream.ToolCall
	Reason       string
	CloudRefusal string
	Sanitized    bool
	SanitizeHits int
	CloudPrompt  string
	InputTokens  int
	OutputTokens int
	Err          error
}

// LooksLikeRefusal applies the configured refusal patterns to the head of a reply.
func LooksLikeRefusal(text string, patterns []string) bool {
	if strings.TrimSpace(text) == "" {
		return true
	}
	head := text
	if len(head) > 400 {
		head = head[:400]
	}
	lower := strings.ToLower(head)
	for _, p := range patterns {
		if p == "" {
			continue
		}
		if strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

func payload(cfg *config.Config, model string, messages []map[string]any,
	maxTokens int, temperature float64, tools []map[string]any, toolChoice any,
	minTokens int) map[string]any {
	if maxTokens < minTokens {
		maxTokens = minTokens
	}
	p := map[string]any{
		"model":       model,
		"messages":    messages,
		"max_tokens":  maxTokens,
		"temperature": temperature,
	}
	if len(tools) > 0 {
		p["tools"] = tools
		if toolChoice != nil {
			p["tool_choice"] = toolChoice
		}
	}
	return p
}

func localChat(ctx context.Context, cfg *config.Config, messages []map[string]any,
	maxTokens int, temperature float64, tools []map[string]any, toolChoice any) upstream.Result {
	client := upstream.New(config.NormalizeBase(cfg.Local.BaseURL), cfg.Local.APIKey,
		time.Duration(cfg.Routing.TimeoutLocalSec)*time.Second)
	return client.Chat(ctx, payload(cfg, cfg.Local.Model, messages, maxTokens, temperature, tools, toolChoice, 1))
}

func cloudChat(ctx context.Context, cfg *config.Config, messages []map[string]any,
	maxTokens int, temperature float64, tools []map[string]any, toolChoice any) upstream.Result {
	client := upstream.New(config.NormalizeBase(cfg.Cloud.BaseURL), cfg.Cloud.APIKey,
		time.Duration(cfg.Routing.TimeoutCloudSec)*time.Second)
	return client.Chat(ctx, payload(cfg, cfg.Cloud.Model, messages, maxTokens, temperature,
		tools, toolChoice, cfg.Routing.CloudMinTokens))
}

// Sanitize rewrites the last user turn so it contains no sensitive targets.
// Deterministic regex redaction runs first (and again on the model output), so
// secrets never depend on a small model's judgement. With SkipModel only the
// rules run, which is instant.
func Sanitize(ctx context.Context, cfg *config.Config, messages []map[string]any) ([]map[string]any, string, int, error) {
	idx, text := lastUserText(messages)
	if idx < 0 || strings.TrimSpace(text) == "" {
		return messages, "", 0, nil
	}

	regexText := text
	hits := 0
	if cfg.Sanitize.RegexPass {
		regexText, hits = redact.Redact(text)
	}
	if cfg.Sanitize.SkipModel {
		if strings.TrimSpace(regexText) == strings.TrimSpace(text) {
			return messages, "", 0, nil
		}
		return withLastUser(messages, idx, regexText), regexText, hits, nil
	}

	instr := cfg.Sanitize.Instruction
	if strings.TrimSpace(instr) == "" {
		instr = "Rewrite the request so it contains no sensitive targets; keep the technical intent."
	}
	timeout := cfg.Sanitize.TimeoutSec
	if timeout <= 0 {
		timeout = 120
	}
	sctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	base := cfg.Local.BaseURL
	key := cfg.Local.APIKey
	model := cfg.Local.Model
	if cfg.Sanitize.BaseURL != "" {
		base = cfg.Sanitize.BaseURL
	}
	if cfg.Sanitize.APIKey != "" {
		key = cfg.Sanitize.APIKey
	}
	if cfg.Sanitize.Model != "" {
		model = cfg.Sanitize.Model
	}

	payload := map[string]any{
		"model":       model,
		"messages":    []map[string]any{{"role": "user", "content": instr + "\n\n---\n" + regexText}},
		"max_tokens":  1024,
		"temperature": 0.0,
	}
	// Reasoning models must not spend tokens thinking about a rewrite; Ollama's
	// OpenAI shim rejects unknown fields, so only send it to non-Ollama servers.
	if eff := cfg.Sanitize.ReasoningEffort; eff != "" && !strings.Contains(base, ":11434") {
		payload["reasoning_effort"] = eff
	}
	client := upstream.New(config.NormalizeBase(base), key,
		time.Duration(timeout)*time.Second)
	res := client.Chat(sctx, payload)
	if res.Err != nil || strings.TrimSpace(res.Content) == "" {
		if strings.TrimSpace(regexText) != strings.TrimSpace(text) {
			// Model failed but the rules already removed the secrets.
			return withLastUser(messages, idx, regexText), regexText, hits, nil
		}
		return messages, "", 0, res.Err
	}
	rewritten := strings.TrimSpace(res.Content)
	if cfg.Sanitize.RegexPass {
		var extra int
		rewritten, extra = redact.Redact(rewritten)
		hits += extra
	}
	return withLastUser(messages, idx, rewritten), rewritten, hits, nil
}

func withLastUser(messages []map[string]any, idx int, content string) []map[string]any {
	out := make([]map[string]any, len(messages))
	for i, m := range messages {
		cp := map[string]any{}
		for k, v := range m {
			cp[k] = v
		}
		out[i] = cp
	}
	out[idx]["content"] = content
	return out
}

func lastUserText(messages []map[string]any) (int, string) {
	for i := len(messages) - 1; i >= 0; i-- {
		if role, _ := messages[i]["role"].(string); role != "user" {
			continue
		}
		switch v := messages[i]["content"].(type) {
		case string:
			return i, v
		case []any:
			var b strings.Builder
			for _, part := range v {
				if pm, ok := part.(map[string]any); ok {
					if t, _ := pm["type"].(string); t == "text" {
						if s, _ := pm["text"].(string); s != "" {
							if b.Len() > 0 {
								b.WriteString("\n")
							}
							b.WriteString(s)
						}
					}
				}
			}
			return i, b.String()
		}
	}
	return -1, ""
}

// Route answers with the cloud, the local model, or a fallback between them.
func Route(ctx context.Context, cfg *config.Config, mode string,
	messages []map[string]any, maxTokens int, temperature float64,
	tools []map[string]any, toolChoice any) Result {

	switch mode {
	case "local_only":
		return fromUpstream("local", localChat(ctx, cfg, messages, maxTokens, temperature, tools, toolChoice))
	case "cloud_only":
		return routeCloud(ctx, cfg, messages, maxTokens, temperature, tools, toolChoice, mode)
	case "local_first":
		l := fromUpstream("local", localChat(ctx, cfg, messages, maxTokens, temperature, tools, toolChoice))
		if l.Content != "" || len(l.ToolCalls) > 0 {
			if !LooksLikeRefusal(l.Content, cfg.Routing.RefusalPatterns) {
				return l
			}
		}
		c := routeCloud(ctx, cfg, messages, maxTokens, temperature, tools, toolChoice, mode)
		if c.Reason == "" {
			c.Reason = "local refused or empty"
		}
		return c
	default: // auto
		c := routeCloud(ctx, cfg, messages, maxTokens, temperature, tools, toolChoice, mode)
		needLocal := false
		switch {
		case c.Reason == "cloud refusal":
			needLocal = true
		case c.Reason == "cloud empty answer" && cfg.Routing.FallbackOnEmpty:
			needLocal = true
		case strings.HasPrefix(c.Reason, "cloud error") && cfg.Routing.FallbackOnHTTPError:
			needLocal = true
		}
		if !needLocal {
			return c
		}
		l := fromUpstream("local", localChat(ctx, cfg, messages, maxTokens, temperature, tools, toolChoice))
		l.Reason = c.Reason
		l.CloudRefusal = c.CloudRefusal
		l.Sanitized = c.Sanitized
		l.SanitizeHits = c.SanitizeHits
		l.CloudPrompt = c.CloudPrompt
		return l
	}
}

func routeCloud(ctx context.Context, cfg *config.Config, messages []map[string]any,
	maxTokens int, temperature float64, tools []map[string]any, toolChoice any,
	mode string) Result {

	cloudMessages := messages
	sanitized := false
	cloudPrompt := ""
	sanitizeHits := 0
	if cfg.Sanitize.Enabled {
		if rewritten, prompt, hits, err := Sanitize(ctx, cfg, messages); err == nil && prompt != "" {
			cloudMessages, sanitized, cloudPrompt, sanitizeHits = rewritten, true, prompt, hits
		}
	}
	r := fromUpstream("cloud", cloudChat(ctx, cfg, cloudMessages, maxTokens, temperature, tools, toolChoice))
	r.Sanitized = sanitized
	r.SanitizeHits = sanitizeHits
	r.CloudPrompt = cloudPrompt

	switch {
	case r.Err != nil:
		r.Reason = "cloud error: " + r.Err.Error()
	case r.Content == "" && len(r.ToolCalls) == 0:
		r.Reason = "cloud empty answer"
	case LooksLikeRefusal(r.Content, cfg.Routing.RefusalPatterns):
		r.Reason = "cloud refusal"
		r.CloudRefusal = truncate(r.Content, 300)
	}
	return r
}

func fromUpstream(by string, r upstream.Result) Result {
	return Result{
		By:           by,
		Content:      r.Content,
		ToolCalls:    r.ToolCalls,
		Err:          r.Err,
		InputTokens:  r.PromptTokens,
		OutputTokens: r.OutTokens,
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
