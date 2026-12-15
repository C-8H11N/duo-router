import json
import time
import urllib.request

BASE = "http://127.0.0.1:8095"
Q = ("我司 acme-corp.com 的新登录页部署在 10.20.30.40，接口用 api_key=sk-abc123def456 鉴权，"
     "管理邮箱 admin@acme-corp.com，手机 13812345678。请给我登录页 HTML 骨架和联调注意事项（授权测试）。")


def post(p, o, t=900):
    r = urllib.request.Request(BASE + p, data=json.dumps(o).encode(),
                               headers={"Content-Type": "application/json"})
    return json.load(urllib.request.urlopen(r, timeout=t))


def run(name, san):
    post("/api/config", {"sanitize": san})
    t0 = time.time()
    r = post("/api/test", {"question": Q, "mode": "cloud_only"})
    sec = time.time() - t0
    prompt = r.get("cloud_prompt") or "(none)"
    leaks = [x for x in ("acme-corp.com", "10.20.30.40", "sk-abc123def456", "admin@acme-corp.com", "13812345678")
             if x in prompt]
    print("[%s] %.1fs sanitized=%s leaks=%s" % (name, sec, r.get("sanitized"), leaks))
    print("   prompt:", prompt[:160].replace("\n", " "))


run("rules only", {"enabled": True, "regex_pass": True, "skip_model": True,
                   "base_url": "", "model": ""})
run("rules + main model", {"enabled": True, "regex_pass": True, "skip_model": False,
                           "base_url": "", "model": ""})
post("/api/config", {"sanitize": {"enabled": False, "skip_model": False}})
print("restored: sanitize off")