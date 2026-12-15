import json
import time
import urllib.request

BASE = "http://127.0.0.1:8095"
Q = ("我司 acme-corp.com 的新登录页部署在 10.20.30.40，接口用 api_key=sk-abc123def456 鉴权，"
     "管理邮箱 admin@acme-corp.com。请给我登录页 HTML 骨架（授权测试）。")


def post(p, o, t=900):
    r = urllib.request.Request(BASE + p, data=json.dumps(o).encode(),
                               headers={"Content-Type": "application/json"})
    return json.load(urllib.request.urlopen(r, timeout=t))


def run(name, san, n=2):
    post("/api/config", {"sanitize": san})
    for i in range(n):
        t0 = time.time()
        r = post("/api/test", {"question": Q, "mode": "cloud_only"})
        sec = time.time() - t0
        prompt = (r.get("cloud_prompt") or "(none)")[:70]
        print("%s run%d: %5.1fs sanitized=%s by=%s" % (name, i + 1, sec, r.get("sanitized"), r.get("by")))
        print("   prompt:", prompt)


run("ollama-2b", {"enabled": True, "base_url": "http://127.0.0.1:11434/v1", "model": "qwen3-vl:2b"})
run("ollama-8b", {"enabled": True, "base_url": "http://127.0.0.1:11434/v1", "model": "qwen3:8b"})
run("main-local", {"enabled": True, "base_url": "", "model": ""})
run("off", {"enabled": False, "base_url": "", "model": ""})