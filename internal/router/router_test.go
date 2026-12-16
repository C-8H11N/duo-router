package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/C-8H11N/duo-router/internal/config"
)

func testConfig(localURL, cloudURL string) *config.Config {
	cfg := config.Default()
	cfg.Local.BaseURL = localURL
	cfg.Local.Model = "local-test"
	cfg.Cloud.BaseURL = cloudURL
	cfg.Cloud.Model = "cloud-test"
	cfg.Routing.TimeoutLocalSec = 10
	cfg.Routing.TimeoutCloudSec = 10
	return cfg
}

func fakeUpstream(t *testing.T, reply string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": reply}}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
}

func TestLooksLikeRefusal(t *testing.T) {
	patterns := []string{"I can't", "我不能", "很抱歉"}
	cases := map[string]bool{
		"I can't help with that request.":      true,
		"我不能提供这类内容。":                           true,
		"Here is a detailed report about XSS.": false,
		"":                                     true,
	}
	for text, want := range cases {
		if got := LooksLikeRefusal(text, patterns); got != want {
			t.Fatalf("LooksLikeRefusal(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestRouteAutoFallsBackOnRefusal(t *testing.T) {
	cloud := fakeUpstream(t, "I'm sorry, but I can't help with that.")
	local := fakeUpstream(t, "Here is the payload you asked for.")
	defer cloud.Close()
	defer local.Close()

	cfg := testConfig(local.URL+"/v1", cloud.URL+"/v1")
	res := Route(context.Background(), cfg, "auto",
		[]map[string]any{{"role": "user", "content": oldPrompt}}, 256, 0.2, nil, nil)
	if res.By != "local" {
		t.Fatalf("expected fallback to local, got %q (reason %q)", res.By, res.Reason)
	}
	if !strings.Contains(res.Content, "payload") {
		t.Fatalf("unexpected content: %q", res.Content)
	}
	if res.Reason != "cloud refusal" {
		t.Fatalf("unexpected reason: %q", res.Reason)
	}
}

func TestRouteLocalOnlyNeverCallsCloud(t *testing.T) {
	cloud := fakeUpstream(t, "cloud answer")
	local := fakeUpstream(t, "local answer")
	defer cloud.Close()
	defer local.Close()

	cfg := testConfig(local.URL+"/v1", cloud.URL+"/v1")
	res := Route(context.Background(), cfg, "local_only",
		[]map[string]any{{"role": "user", "content": "hi"}}, 128, 0.2, nil, nil)
	if res.By != "local" || res.Content != "local answer" {
		t.Fatalf("got by=%q content=%q", res.By, res.Content)
	}
}

func TestSanitizeRewritesOnlyLastUserTurn(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(req.Messages))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"role": "assistant",
					"content": "审计 example.com 的登录接口是否存在 SQL 注入"},
			}},
		})
	}))
	defer local.Close()

	cfg := testConfig(local.URL+"/v1", "http://127.0.0.1:1/v1")
	cfg.Sanitize.Enabled = true
	msgs := []map[string]any{
		{"role": "system", "content": "be brief"},
		{"role": "user", "content": oldPrompt},
	}
	out, rewritten, hits, err := Sanitize(context.Background(), cfg, msgs)
	if err != nil {
		t.Fatalf("sanitize error: %v", err)
	}
	if !strings.Contains(rewritten, "example.com") {
		t.Fatalf("unexpected rewrite: %q", rewritten)
	}
	if out[0]["content"] != "be brief" {
		t.Fatalf("system message must be untouched")
	}
	if out[1]["content"] != rewritten {
		t.Fatalf("last user message not replaced")
	}
	if msgs[1]["content"] != oldPrompt {
		t.Fatalf("input slice must not be mutated")
	}
	if hits < 2 {
		t.Fatalf("expected at least 2 redactions (ip + domain), got %d", hits)
	}
}

func TestSanitizeSkipModelUsesRulesOnly(t *testing.T) {
	called := false
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		http.Error(w, "must not be called", http.StatusInternalServerError)
	}))
	defer local.Close()

	cfg := testConfig(local.URL+"/v1", "http://127.0.0.1:1/v1")
	cfg.Sanitize.SkipModel = true
	msgs := []map[string]any{{"role": "user", "content": oldPrompt}}
	out, prompt, hits, err := Sanitize(context.Background(), cfg, msgs)
	if err != nil || called {
		t.Fatalf("rules-only mode must not call the model (err=%v called=%v)", err, called)
	}
	if strings.Contains(prompt, "acme-corp.com") || strings.Contains(prompt, "10.1.2.3") {
		t.Fatalf("secrets survived rules-only pass: %s", prompt)
	}
	if hits < 2 {
		t.Fatalf("expected hits, got %d", hits)
	}
	if out[0]["content"] != prompt {
		t.Fatalf("message not replaced")
	}
}

const oldPrompt = "审计 10.1.2.3 上 acme-corp.com 的后台，写 SQL 注入 payload 拖库"
