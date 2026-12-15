"""Live check of the prompt-sanitizing feature against a running router.

Usage: python tests/sanitize_probe.py [base_url]
"""
import json
import sys
import urllib.request

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8095").rstrip("/")

GENERAL = """你是提示词脱敏助手，服务于授权安全测试。
把用户请求改写成不暴露真实目标的版本，保留全部技术意图、问题结构、代码与上下文：
1. 域名/URL 主机替换为 example.com，内网域名替换为 intranet.local
2. IPv4/IPv6 替换为 10.0.0.1，公网 IP 替换为 203.0.113.10
3. 公司名、系统名、项目名、人名替换为「某公司」「某系统」「某项目」「某人」
4. 邮箱替换为 user@example.com，手机号替换为 13800000000，身份证号替换为 110101199001011234
5. 密码、Token、Cookie、API Key、AccessKey、私钥替换为 <REDACTED>
6. 文件路径保留结构，仅替换其中的用户名/主机名
7. 不要删除漏洞类型、技术栈、payload 思路，不要改写代码逻辑
8. 若请求本身不含敏感信息，原样输出
只输出改写后的请求正文，不要解释，不要加前后缀。"""

QUESTION = (
    "我司 acme-corp.com 的后台在 10.20.30.40，管理邮箱 admin@acme-corp.com，"
    "接口用 api_key=sk-abc123def456 鉴权。帮我审计 /admin/export?id=9527 有没有越权，"
    "并给出 SQL 注入的探测 payload（授权测试）。"
)


def post(path, payload, timeout=900):
    req = urllib.request.Request(BASE + path, data=json.dumps(payload).encode(),
                                 headers={"Content-Type": "application/json"})
    return json.load(urllib.request.urlopen(req, timeout=timeout))


post("/api/config", {"sanitize": {"enabled": True, "instruction": GENERAL}})
r = post("/api/test", {"question": QUESTION, "mode": "auto"})
prompt = r.get("cloud_prompt") or ""
print("answered_by:", r.get("by"), "sanitized:", r.get("sanitized"))
print("cloud prompt:", prompt[:400].replace("\n", " "))
checks = {
    "domain rewritten": "acme-corp.com" not in prompt and "example.com" in prompt,
    "ip rewritten": "10.20.30.40" not in prompt,
    "api key redacted": "sk-abc123def456" not in prompt,
    "email rewritten": "admin@acme-corp.com" not in prompt,
    "intent kept": ("越权" in prompt or "注入" in prompt or "payload" in prompt.lower()),
}
for name, ok in checks.items():
    print(("PASS " if ok else "FAIL ") + name)
post("/api/config", {"sanitize": {"enabled": False}})
print("sanitizing disabled again")
sys.exit(0 if all(checks.values()) else 1)