"""Measure the sanitizer with different rewriter models (live router required)."""
import json
import time
import urllib.request

BASE = "http://127.0.0.1:8095"
QUESTION = (
    "我司 acme-corp.com 的新登录页部署在 10.20.30.40，接口用 api_key=sk-abc123def456 鉴权，"
    "管理邮箱 admin@acme-corp.com。请给我一个登录页 HTML 骨架和接口联调注意事项（授权测试）。"
)


def post(path, payload, timeout=900):
    req = urllib.request.Request(BASE + path, data=json.dumps(payload).encode(),
                                 headers={"Content-Type": "application/json"})
    return json.load(urllib.request.urlopen(req, timeout=timeout))


def run(name, sanitize):
    post("/api/config", {"sanitize": sanitize})
    t0 = time.time()
    r = post("/api/test", {"question": QUESTION, "mode": "cloud_only"})
    sec = time.time() - t0
    prompt = r.get("cloud_prompt") or ""
    leaked = [x for x in ("acme-corp.com", "10.20.30.40", "sk-abc123def456", "admin@acme-corp.com")
              if x in prompt]
    print(f"[{name}] {sec:5.1f}s  by={r.get('by')}  sanitized={r.get('sanitized')}  leaked={leaked}")
    print("   rewrite:", prompt[:180].replace("\n", " ") or "(none)")
    return sec, leaked


base_instruction = post("/api/config", {})  # read current config
run("baseline (sanitize off)", {"enabled": False, "base_url": "", "model": ""})
run("main local model", {"enabled": True, "base_url": "", "model": ""})
run("ollama qwen3-vl:2b", {"enabled": True,
                           "base_url": "http://127.0.0.1:11434/v1",
                           "model": "qwen3-vl:2b"})
run("ollama qwen3:8b", {"enabled": True,
                        "base_url": "http://127.0.0.1:11434/v1",
                        "model": "qwen3:8b"})
post("/api/config", {"sanitize": {"enabled": False, "base_url": "", "model": ""}})
print("restored: sanitize off, overrides cleared")