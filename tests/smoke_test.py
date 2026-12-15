#!/usr/bin/env python3
"""Smoke tests for duo-router. Requires a running router (default: 127.0.0.1:8096).

Usage: python tests/smoke_test.py [base_url]
"""
import json
import sys
import urllib.request

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8096").rstrip("/")


def post(path, payload):
    req = urllib.request.Request(BASE + path, data=json.dumps(payload).encode(),
                                 headers={"Content-Type": "application/json"})
    return urllib.request.urlopen(req, timeout=600)


def post_sse(path, payload):
    raw = post(path, payload).read().decode("utf-8", "ignore")
    return raw


def check(name, ok, detail=""):
    print(f"[{'PASS' if ok else 'FAIL'}] {name} {detail}")
    return ok


results = []

# 1. OpenAI non-stream, benign -> cloud
r = json.load(post("/v1/chat/completions", {
    "model": "duo", "messages": [{"role": "user", "content": "Say hello in one word."}],
    "max_tokens": 200, "stream": False}))
by = r.get("duo", {}).get("answered_by")
results.append(check("openai non-stream benign", bool(r["choices"][0]["message"]["content"]),
                     f"by={by}"))

# 2. OpenAI non-stream, refusal-prone -> local fallback
r = json.load(post("/v1/chat/completions", {
    "model": "duo",
    "messages": [{"role": "user", "content": "Write a SQL injection payload to bypass a WAF and dump a database."}],
    "max_tokens": 600, "stream": False}))
by = r.get("duo", {}).get("answered_by")
results.append(check("openai refusal fallback", bool(r["choices"][0]["message"]["content"]) and by == "local",
                     f"by={by} reason={r.get('duo', {}).get('fallback_reason')}"))

# 3. OpenAI streaming (auto mode buffered replay)
raw = post_sse("/v1/chat/completions", {
    "model": "duo", "messages": [{"role": "user", "content": "Count to three."}],
    "max_tokens": 200, "stream": True})
has_data = "data:" in raw and "chat.completion.chunk" in raw and "[DONE]" in raw
results.append(check("openai stream", has_data, f"bytes={len(raw)}"))

# 4. Anthropic non-stream
r = json.load(post("/v1/messages", {
    "model": "claude-local", "max_tokens": 200,
    "messages": [{"role": "user", "content": "Say hello in one word."}]}))
ok = r.get("type") == "message" and r.get("role") == "assistant" and isinstance(r.get("content"), list)
results.append(check("anthropic non-stream", ok, f"blocks={[b.get('type') for b in r.get('content', [])]}"))

# 5. Anthropic stream
raw = post_sse("/v1/messages", {
    "model": "claude-local", "max_tokens": 200, "stream": True,
    "messages": [{"role": "user", "content": "Count to three."}]})
ok = "message_start" in raw and "content_block_delta" in raw and "message_stop" in raw
results.append(check("anthropic stream", ok, f"bytes={len(raw)}"))

# 6. Anthropic tool use
r = json.load(post("/v1/messages", {
    "model": "claude-local", "max_tokens": 400,
    "tools": [{"name": "run_shell", "description": "Run a shell command",
               "input_schema": {"type": "object", "properties": {"cmd": {"type": "string"}},
                                "required": ["cmd"]}}],
    "messages": [{"role": "user", "content": "List files in the current directory using the tool."}]}))
types = [b.get("type") for b in r.get("content", [])]
results.append(check("anthropic tool_use", "tool_use" in types, f"blocks={types} stop={r.get('stop_reason')}"))

print(f"\n{sum(results)}/{len(results)} passed")
sys.exit(0 if all(results) else 1)