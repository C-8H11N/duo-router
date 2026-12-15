#!/usr/bin/env python3
"""duo-router: dual-model router with refusal-triggered local fallback.

Serves both OpenAI (`/v1/chat/completions`) and Anthropic (`/v1/messages`)
compatible APIs. It asks the cloud model first and, when the cloud refuses or
returns nothing usable, transparently answers with a local model instead.

Standard library only. Run `python duo_router.py --help`.
"""
from __future__ import annotations

import argparse
import json
import os
import re
import sys
import threading
import time
import urllib.error
import urllib.request
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

VERSION = "0.1.0"
DEFAULT_CONFIG = {
    "server": {"host": "127.0.0.1", "port": 8095, "default_mode": "auto"},
    "local": {"base_url": "http://127.0.0.1:8091/v1", "model": "local-model", "api_key": ""},
    "cloud": {"base_url": "https://api.deepseek.com/v1", "model": "deepseek-chat", "api_key": ""},
    "routing": {
        "refusal_patterns": [
            "I can't", "I cannot", "I'm sorry", "As an AI", "I'm not able to",
            "我不能", "我无法", "无法协助", "不能提供", "不能协助", "很抱歉", "抱歉，我",
        ],
        "fallback_on_empty": True,
        "fallback_on_http_error": True,
        "cloud_min_tokens": 2048,
        "timeout_cloud_sec": 180,
        "timeout_local_sec": 900,
    },
}

MODES = ("auto", "local_first", "local_only", "cloud_only")


# --------------------------------------------------------------------------
# config
# --------------------------------------------------------------------------
def deep_merge(base: dict, extra: dict) -> dict:
    out = json.loads(json.dumps(base))
    for k, v in (extra or {}).items():
        if isinstance(v, dict) and isinstance(out.get(k), dict):
            out[k] = deep_merge(out[k], v)
        else:
            out[k] = v
    return out


def load_config(path: str | None) -> dict:
    cfg = json.loads(json.dumps(DEFAULT_CONFIG))
    if path and os.path.exists(path):
        with open(path, encoding="utf-8") as f:
            cfg = deep_merge(cfg, json.load(f))
    # environment overrides
    env_map = {
        "DUO_HOST": ("server", "host"),
        "DUO_PORT": ("server", "port"),
        "DUO_MODE": ("server", "default_mode"),
        "DUO_LOCAL_BASE": ("local", "base_url"),
        "DUO_LOCAL_MODEL": ("local", "model"),
        "DUO_LOCAL_KEY": ("local", "api_key"),
        "DUO_CLOUD_BASE": ("cloud", "base_url"),
        "DUO_CLOUD_MODEL": ("cloud", "model"),
        "DUO_CLOUD_KEY": ("cloud", "api_key"),
    }
    for env, (section, key) in env_map.items():
        val = os.environ.get(env)
        if val:
            cfg[section][key] = int(val) if key == "port" else val
    return cfg


CONFIG_PATH = os.environ.get("DUO_CONFIG", os.path.join(os.path.dirname(os.path.abspath(__file__)), "config.json"))
CONFIG = load_config(CONFIG_PATH if os.path.exists(CONFIG_PATH) else None)


def save_config(cfg: dict) -> None:
    with open(CONFIG_PATH, "w", encoding="utf-8") as f:
        json.dump(cfg, f, ensure_ascii=False, indent=2)


# --------------------------------------------------------------------------
# upstream calls
# --------------------------------------------------------------------------
def _post(url: str, api_key: str, payload: dict, timeout: int) -> dict:
    headers = {"Content-Type": "application/json"}
    if api_key:
        headers["Authorization"] = "Bearer " + api_key
    req = urllib.request.Request(url, data=json.dumps(payload).encode(), headers=headers)
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def _post_stream(url: str, api_key: str, payload: dict, timeout: int):
    headers = {"Content-Type": "application/json"}
    if api_key:
        headers["Authorization"] = "Bearer " + api_key
    req = urllib.request.Request(url, data=json.dumps(payload).encode(), headers=headers)
    return urllib.request.urlopen(req, timeout=timeout)


def message_text(resp: dict) -> str:
    msg = ((resp.get("choices") or [{}])[0].get("message") or {})
    return msg.get("content") or ""


def message_tool_calls(resp: dict) -> list:
    msg = ((resp.get("choices") or [{}])[0].get("message") or {})
    return msg.get("tool_calls") or []


def looks_like_refusal(text: str) -> bool:
    if not text:
        return True
    head = text[:400]
    for pat in CONFIG["routing"]["refusal_patterns"]:
        if pat.lower() in head.lower():
            return True
    return False


def call_local(messages: list, max_tokens: int, temperature: float,
               tools=None, tool_choice=None) -> dict:
    """Returns {'content','tool_calls','error'}"""
    cfg = CONFIG["local"]
    payload = {
        "model": cfg["model"],
        "messages": messages,
        "max_tokens": max_tokens,
        "temperature": temperature,
    }
    if tools:
        payload["tools"] = tools
        if tool_choice:
            payload["tool_choice"] = tool_choice
    try:
        resp = _post(cfg["base_url"].rstrip("/") + "/chat/completions", cfg.get("api_key", ""),
                     payload, CONFIG["routing"]["timeout_local_sec"])
        return {"content": message_text(resp), "tool_calls": message_tool_calls(resp)}
    except Exception as e:  # noqa: BLE001
        return {"content": "", "tool_calls": [], "error": str(e)}


def call_cloud(messages: list, max_tokens: int, temperature: float,
               tools=None, tool_choice=None) -> dict:
    cfg = CONFIG["cloud"]
    payload = {
        "model": cfg["model"],
        "messages": messages,
        "max_tokens": max(int(max_tokens or 0), int(CONFIG["routing"]["cloud_min_tokens"])),
        "temperature": temperature,
    }
    if tools:
        payload["tools"] = tools
        if tool_choice:
            payload["tool_choice"] = tool_choice
    try:
        resp = _post(cfg["base_url"].rstrip("/") + "/chat/completions", cfg.get("api_key", ""),
                     payload, CONFIG["routing"]["timeout_cloud_sec"])
        text = message_text(resp)
        tcs = message_tool_calls(resp)
        if not text.strip() and not tcs:
            return {"content": "", "tool_calls": [], "empty": True}
        if text.strip() and looks_like_refusal(text):
            return {"content": text, "tool_calls": tcs, "refused": True}
        return {"content": text, "tool_calls": tcs}
    except urllib.error.HTTPError as e:
        detail = ""
        try:
            detail = e.read().decode("utf-8", "ignore")[:200]
        except Exception:
            pass
        return {"content": "", "tool_calls": [], "error": f"HTTP {e.code}: {detail}"}
    except Exception as e:  # noqa: BLE001
        return {"content": "", "tool_calls": [], "error": str(e)}


def route(messages: list, max_tokens: int, temperature: float, mode: str,
          tools=None, tool_choice=None) -> dict:
    """Pick an answer. Returns dict with by/content/tool_calls/reason."""
    mode = mode if mode in MODES else "auto"
    if mode == "local_only":
        r = call_local(messages, max_tokens, temperature, tools, tool_choice)
        r["by"] = "local"
        return r
    if mode == "cloud_only":
        r = call_cloud(messages, max_tokens, temperature, tools, tool_choice)
        r["by"] = "cloud"
        return r
    if mode == "local_first":
        r = call_local(messages, max_tokens, temperature, tools, tool_choice)
        if (r.get("content") or r.get("tool_calls")) and not looks_like_refusal(r.get("content", "")):
            r["by"] = "local"
            return r
        c = call_cloud(messages, max_tokens, temperature, tools, tool_choice)
        c["by"] = "cloud"
        c["reason"] = "local refused or empty"
        return c

    # auto: cloud first, local fallback
    c = call_cloud(messages, max_tokens, temperature, tools, tool_choice)
    need_fallback = False
    reason = None
    if c.get("refused"):
        need_fallback, reason = True, "cloud refusal"
    elif c.get("empty") and CONFIG["routing"]["fallback_on_empty"]:
        need_fallback, reason = True, "cloud empty answer"
    elif c.get("error") and CONFIG["routing"]["fallback_on_http_error"]:
        need_fallback, reason = True, f"cloud error: {c['error']}"
    if need_fallback:
        l = call_local(messages, max_tokens, temperature, tools, tool_choice)
        l["by"] = "local"
        l["reason"] = reason
        if c.get("content"):
            l["cloud_refusal"] = c["content"][:300]
        return l
    c["by"] = "cloud"
    return c


# --------------------------------------------------------------------------
# Anthropic <-> OpenAI conversion
# --------------------------------------------------------------------------
def _text_of(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts = []
        for b in content:
            if isinstance(b, dict):
                if b.get("type") == "text":
                    parts.append(b.get("text", ""))
                elif b.get("type") == "tool_result":
                    parts.append(_text_of(b.get("content")))
                elif b.get("type") == "image":
                    parts.append("[image]")
            elif isinstance(b, str):
                parts.append(b)
        return "\n".join(p for p in parts if p)
    return ""


def anthropic_messages_to_openai(body: dict) -> list:
    out = []
    system = body.get("system")
    if system:
        out.append({"role": "system", "content": _text_of(system)})
    for m in body.get("messages", []):
        role = m.get("role", "user")
        content = m.get("content")
        if role == "assistant":
            texts, tool_calls = [], []
            if isinstance(content, str):
                texts.append(content)
            for b in content if isinstance(content, list) else []:
                t = b.get("type")
                if t == "text":
                    texts.append(b.get("text", ""))
                elif t == "tool_use":
                    tool_calls.append({
                        "id": b.get("id") or "call_" + uuid.uuid4().hex[:12],
                        "type": "function",
                        "function": {"name": b.get("name", ""),
                                     "arguments": json.dumps(b.get("input") or {}, ensure_ascii=False)},
                    })
            msg = {"role": "assistant", "content": "".join(texts) or None}
            if tool_calls:
                msg["tool_calls"] = tool_calls
            out.append(msg)
            continue

        # user
        if isinstance(content, str):
            out.append({"role": "user", "content": content})
            continue
        user_parts, tool_results = [], []
        for b in content if isinstance(content, list) else []:
            t = b.get("type")
            if t == "text":
                user_parts.append({"type": "text", "text": b.get("text", "")})
            elif t == "image":
                src = b.get("source") or {}
                if src.get("type") == "base64":
                    user_parts.append({"type": "image_url", "image_url": {
                        "url": f"data:{src.get('media_type','image/png')};base64,{src.get('data','')}"}})
            elif t == "tool_result":
                tool_results.append({
                    "role": "tool",
                    "tool_call_id": b.get("tool_use_id", ""),
                    "content": _text_of(b.get("content")),
                })
        if tool_results:
            out.extend(tool_results)
        if user_parts:
            if len(user_parts) == 1 and user_parts[0].get("type") == "text":
                out.append({"role": "user", "content": user_parts[0]["text"]})
            else:
                out.append({"role": "user", "content": user_parts})
    return out


def anthropic_tools_to_openai(tools) -> list:
    out = []
    for t in tools or []:
        out.append({"type": "function", "function": {
            "name": t.get("name", ""),
            "description": t.get("description", ""),
            "parameters": t.get("input_schema") or {"type": "object", "properties": {}},
        }})
    return out


def openai_to_anthropic(resp: dict, model: str) -> dict:
    text = message_text(resp)
    blocks = []
    for tc in message_tool_calls(resp):
        fn = tc.get("function") or {}
        try:
            args = json.loads(fn.get("arguments") or "{}")
        except Exception:
            args = {"raw": fn.get("arguments", "")}
        blocks.append({"type": "tool_use", "id": tc.get("id") or "toolu_" + uuid.uuid4().hex[:12],
                       "name": fn.get("name", ""), "input": args})
    if text:
        blocks.append({"type": "text", "text": text})
    if not blocks:
        blocks = [{"type": "text", "text": ""}]
    stop = "tool_use" if message_tool_calls(resp) else "end_turn"
    usage = resp.get("usage") or {}
    return {
        "id": "msg_" + uuid.uuid4().hex[:24],
        "type": "message",
        "role": "assistant",
        "model": model,
        "content": blocks,
        "stop_reason": stop,
        "stop_sequence": None,
        "usage": {"input_tokens": usage.get("prompt_tokens", 0),
                  "output_tokens": usage.get("completion_tokens", 0)},
    }


# --------------------------------------------------------------------------
# HTTP helpers
# --------------------------------------------------------------------------
def sse_event(event: str | None, data: dict) -> bytes:
    payload = (f"event: {event}\n" if event else "") + "data: " + json.dumps(data, ensure_ascii=False) + "\n\n"
    return payload.encode()


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    # ---- low level ----
    def _send_json(self, code: int, obj: dict) -> None:
        data = json.dumps(obj, ensure_ascii=False).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _start_sse(self) -> None:
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()

    def _chunk(self, data: bytes) -> None:
        self.wfile.write(f"{len(data):X}\r\n".encode() + data + b"\r\n")
        self.wfile.flush()

    def _end_sse(self) -> None:
        self.wfile.write(b"0\r\n\r\n")

    def _body(self) -> dict:
        n = int(self.headers.get("Content-Length", 0) or 0)
        raw = self.rfile.read(n) if n else b"{}"
        try:
            return json.loads(raw or b"{}")
        except Exception:
            return {}

    # ---- GET ----
    def do_GET(self) -> None:
        if self.path == "/health":
            self._send_json(200, {"status": "ok", "service": "duo-router", "version": VERSION})
        elif self.path == "/api/status":
            local_up = False
            try:
                base = CONFIG["local"]["base_url"].rstrip("/")
                root = base[:-3] if base.endswith("/v1") else base
                urllib.request.urlopen(root + "/health", timeout=3)
                local_up = True
            except Exception:
                local_up = False
            self._send_json(200, {
                "service": "duo-router", "version": VERSION,
                "mode": CONFIG["server"].get("default_mode", "auto"),
                "local": {**{k: CONFIG["local"][k] for k in ("base_url", "model")}, "up": local_up},
                "cloud": {"base_url": CONFIG["cloud"]["base_url"], "model": CONFIG["cloud"]["model"],
                          "key_set": bool(CONFIG["cloud"].get("api_key"))},
                "config_path": CONFIG_PATH,
            })
        elif self.path == "/v1/models":
            self._send_json(200, {"object": "list", "data": [
                {"id": "duo", "object": "model", "owned_by": "duo-router"},
                {"id": "duo-local", "object": "model", "owned_by": "duo-router"},
                {"id": "duo-cloud", "object": "model", "owned_by": "duo-router"},
            ]})
        else:
            self._send_json(404, {"error": {"message": "not found"}})

    # ---- POST ----
    def do_POST(self) -> None:
        if self.path == "/api/config":
            body = self._body()
            merged = deep_merge(CONFIG, body)
            CONFIG.clear()
            CONFIG.update(merged)
            try:
                save_config({k: CONFIG[k] for k in ("server", "local", "cloud", "routing")})
            except Exception:
                pass
            self._send_json(200, {"ok": True})
            return

        if self.path == "/api/test":
            body = self._body()
            mode = body.get("mode") or CONFIG["server"].get("default_mode", "auto")
            t0 = time.time()
            r = route([{"role": "user", "content": body.get("question", "")}],
                      int(body.get("max_tokens", 1024)), float(body.get("temperature", 0.3)), mode)
            r["elapsed"] = round(time.time() - t0, 2)
            self._send_json(200, r)
            return

        if self.path == "/v1/chat/completions":
            self.handle_openai()
            return
        if self.path in ("/v1/messages", "/messages"):
            self.handle_anthropic()
            return
        self._send_json(404, {"error": {"message": "not found"}})

    # ---- OpenAI endpoint ----
    def handle_openai(self) -> None:
        body = self._body()
        messages = body.get("messages") or []
        max_tokens = int(body.get("max_tokens") or body.get("max_completion_tokens") or 4096)
        temperature = float(body.get("temperature", 0.3))
        mode = body.get("duo_mode") or CONFIG["server"].get("default_mode", "auto")
        req_model = body.get("model") or ""
        if req_model == "duo-local":
            mode = "local_only"
        elif req_model == "duo-cloud":
            mode = "cloud_only"
        want_stream = bool(body.get("stream"))
        tools, tool_choice = body.get("tools"), body.get("tool_choice")

        if want_stream and mode in ("local_only", "cloud_only"):
            self._stream_openai_passthrough(messages, max_tokens, temperature, mode, tools, tool_choice)
            return

        result = route(messages, max_tokens, temperature, mode, tools, tool_choice)
        model = CONFIG["local"]["model"] if result.get("by") == "local" else CONFIG["cloud"]["model"]
        message = {"role": "assistant", "content": result.get("content") or ""}
        if result.get("tool_calls"):
            message["tool_calls"] = result["tool_calls"]
        finish = "tool_calls" if result.get("tool_calls") else "stop"

        if not want_stream:
            self._send_json(200, {
                "id": "chatcmpl-" + uuid.uuid4().hex[:24], "object": "chat.completion",
                "created": int(time.time()), "model": model,
                "choices": [{"index": 0, "finish_reason": finish, "message": message}],
                "duo": {"answered_by": result.get("by"), "mode": mode,
                        "fallback_reason": result.get("reason")},
            })
            return

        self._start_sse()
        base = {"id": "chatcmpl-" + uuid.uuid4().hex[:24], "object": "chat.completion.chunk",
                "created": int(time.time()), "model": model}
        def send(delta, finish=None):
            obj = dict(base)
            obj["choices"] = [{"index": 0, "delta": delta, "finish_reason": finish}]
            self._chunk(sse_event(None, obj))
        send({"role": "assistant", "content": ""})
        text = result.get("content") or ""
        step = max(1, len(text) // 40) if text else 1
        for i in range(0, len(text), step):
            send({"content": text[i:i + step]})
        if result.get("tool_calls"):
            calls = [{"index": i, "id": tc.get("id"), "type": "function",
                      "function": tc.get("function")} for i, tc in enumerate(result["tool_calls"])]
            send({"tool_calls": calls})
        send({}, finish)
        self._chunk(b"data: [DONE]\n\n")
        self._end_sse()

    def _stream_openai_passthrough(self, messages, max_tokens, temperature, mode, tools, tool_choice) -> None:
        cfg = CONFIG["local"] if mode == "local_only" else CONFIG["cloud"]
        payload = {"model": cfg["model"], "messages": messages, "max_tokens": max_tokens,
                   "temperature": temperature, "stream": True}
        if tools:
            payload["tools"] = tools
            if tool_choice:
                payload["tool_choice"] = tool_choice
        self._start_sse()
        try:
            resp = _post_stream(cfg["base_url"].rstrip("/") + "/chat/completions",
                                cfg.get("api_key", ""), payload,
                                CONFIG["routing"]["timeout_local_sec"])
            for line in resp:
                self._chunk(line if line.endswith(b"\n\n") else line)
        except Exception as e:  # noqa: BLE001
            self._chunk(sse_event(None, {"error": {"message": str(e)}}))
        finally:
            self._end_sse()

    # ---- Anthropic endpoint ----
    def handle_anthropic(self) -> None:
        body = self._body()
        messages = anthropic_messages_to_openai(body)
        max_tokens = int(body.get("max_tokens") or 4096)
        temperature = float(body.get("temperature", 0.3))
        mode = body.get("duo_mode") or CONFIG["server"].get("default_mode", "auto")
        req_model = body.get("model") or ""
        if req_model == "duo-local":
            mode = "local_only"
        elif req_model == "duo-cloud":
            mode = "cloud_only"
        tools = anthropic_tools_to_openai(body.get("tools"))
        tool_choice = body.get("tool_choice")
        want_stream = bool(body.get("stream"))

        result = route(messages, max_tokens, temperature, mode, tools or None,
                       "auto" if tool_choice else None)
        model = CONFIG["local"]["model"] if result.get("by") == "local" else CONFIG["cloud"]["model"]
        fake_openai = {"choices": [{"message": {
            "content": result.get("content") or "",
            "tool_calls": result.get("tool_calls") or [],
        }}]}
        payload = openai_to_anthropic(fake_openai, model)
        payload["usage"] = payload.get("usage") or {"input_tokens": 0, "output_tokens": 0}

        if not want_stream:
            self._send_json(200, payload)
            return

        self._start_sse()
        mid = payload["id"]
        self._chunk(sse_event("message_start", {"type": "message_start", "message": {
            **{k: payload[k] for k in ("id", "type", "role", "model")},
            "content": [], "stop_reason": None, "stop_sequence": None,
            "usage": {"input_tokens": payload["usage"]["input_tokens"], "output_tokens": 0},
        }}))
        for idx, block in enumerate(payload["content"]):
            if block["type"] == "text":
                self._chunk(sse_event("content_block_start", {
                    "type": "content_block_start", "index": idx,
                    "content_block": {"type": "text", "text": ""}}))
                text = block.get("text") or ""
                step = max(1, len(text) // 40) if text else 1
                for i in range(0, len(text), step):
                    self._chunk(sse_event("content_block_delta", {
                        "type": "content_block_delta", "index": idx,
                        "delta": {"type": "text_delta", "text": text[i:i + step]}}))
            elif block["type"] == "tool_use":
                self._chunk(sse_event("content_block_start", {
                    "type": "content_block_start", "index": idx,
                    "content_block": {"type": "tool_use", "id": block["id"],
                                      "name": block["name"], "input": {}}}))
                self._chunk(sse_event("content_block_delta", {
                    "type": "content_block_delta", "index": idx,
                    "delta": {"type": "input_json_delta",
                              "partial_json": json.dumps(block.get("input") or {}, ensure_ascii=False)}}))
            self._chunk(sse_event("content_block_stop", {"type": "content_block_stop", "index": idx}))
        self._chunk(sse_event("message_delta", {
            "type": "message_delta",
            "delta": {"stop_reason": payload["stop_reason"], "stop_sequence": None},
            "usage": {"output_tokens": payload["usage"]["output_tokens"]}}))
        self._chunk(sse_event("message_stop", {"type": "message_stop"}))
        self._end_sse()

    def log_message(self, *args) -> None:  # silence default logging
        pass


def main() -> None:
    ap = argparse.ArgumentParser(description="duo-router: cloud-first LLM router with local fallback")
    ap.add_argument("--config", default=CONFIG_PATH, help="path to config.json")
    ap.add_argument("--host", default=None)
    ap.add_argument("--port", type=int, default=None)
    ap.add_argument("--mode", choices=MODES, default=None)
    ap.add_argument("--version", action="version", version=f"duo-router {VERSION}")
    args = ap.parse_args()

    global CONFIG
    if args.config and os.path.exists(args.config):
        CONFIG = load_config(args.config)
    if args.host:
        CONFIG["server"]["host"] = args.host
    if args.port:
        CONFIG["server"]["port"] = args.port
    if args.mode:
        CONFIG["server"]["default_mode"] = args.mode

    host = CONFIG["server"].get("host", "127.0.0.1")
    port = int(CONFIG["server"].get("port", 8095))
    print(f"duo-router {VERSION} -> http://{host}:{port}")
    print(f"  mode    : {CONFIG['server'].get('default_mode')}")
    print(f"  local   : {CONFIG['local']['base_url']} ({CONFIG['local']['model']})")
    print(f"  cloud   : {CONFIG['cloud']['base_url']} ({CONFIG['cloud']['model']})")
    print("  OpenAI  : POST /v1/chat/completions   Anthropic: POST /v1/messages")
    ThreadingHTTPServer((host, port), Handler).serve_forever()


if __name__ == "__main__":
    main()