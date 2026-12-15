#!/usr/bin/env python3
"""duo-router control panel (tkinter) with English / 中文 UI.

Start/stop the router, edit endpoints and ports, switch routing mode, run a
routing test. The UI language can be switched at runtime and is remembered in
config.json under "ui.language" ("en" or "zh").
"""
from __future__ import annotations

import json
import os
import subprocess
import sys
import threading
import tkinter as tk
import urllib.request
from tkinter import messagebox, ttk

HERE = os.path.dirname(os.path.abspath(__file__))
CONFIG_PATH = os.path.join(HERE, "config.json")

I18N = {
    "en": {
        "title": "duo-router control panel",
        "lang": "Language",
        "status": "Status",
        "refresh": "Refresh",
        "checking": "router {base}: checking ...",
        "running": "router {base}: running · mode={mode} · local {up}",
        "not_running": "router {base}: not running",
        "mode": "Routing mode (saved as default)",
        "modes": {
            "auto": "auto — cloud first, local fallback on refusal",
            "local_first": "local_first — local first, cloud when local refuses",
            "local_only": "local_only — local only (sensitive data)",
            "cloud_only": "cloud_only — cloud only",
        },
        "service": "Router service",
        "start": "Start router",
        "stop": "Stop router",
        "open": "Open in browser",
        "copy": "Copy base URL",
        "endpoints": "Endpoints",
        "fields": {
            "host": "Host",
            "port": "Port",
            "local_base": "Local base URL",
            "local_model": "Local model",
            "local_key": "Local API key",
            "cloud_base": "Cloud base URL",
            "cloud_model": "Cloud model",
            "cloud_key": "Cloud API key",
        },
        "save": "Save config",
        "test": "Routing test",
        "send": "Send",
        "enter_question": "Enter a question first",
        "running_test": "running ...",
        "failed": "failed: {err}",
        "you": "[you] {q}",
        "saved": "[config] saved to {path}",
        "mode_set": "[mode] {mode}",
        "started": "[router] started pid={pid}",
        "stopped": "[router] stopped",
        "not_started_here": "[router] not started from this panel",
        "copied": "[copy] {url}  (model: duo, key: any)",
        "answered": "{by} · {elapsed}s · reason={reason}",
    },
    "zh": {
        "title": "duo-router 控制台",
        "lang": "语言",
        "status": "状态",
        "refresh": "刷新",
        "checking": "路由 {base}：检测中…",
        "running": "路由 {base}：运行中 · 模式={mode} · 本地 {up}",
        "not_running": "路由 {base}：未运行",
        "mode": "路由模式（保存为默认）",
        "modes": {
            "auto": "auto — 云端优先，拒答自动切本地",
            "local_first": "local_first — 本地优先，本地拒答再问云端",
            "local_only": "local_only — 只用本地（敏感数据用这个）",
            "cloud_only": "cloud_only — 只用云端",
        },
        "service": "路由服务",
        "start": "启动路由",
        "stop": "停止路由",
        "open": "浏览器打开",
        "copy": "复制接入地址",
        "endpoints": "端点配置",
        "fields": {
            "host": "监听地址",
            "port": "端口",
            "local_base": "本地 Base URL",
            "local_model": "本地模型",
            "local_key": "本地 API Key",
            "cloud_base": "云端 Base URL",
            "cloud_model": "云端模型",
            "cloud_key": "云端 API Key",
        },
        "save": "保存配置",
        "test": "路由测试",
        "send": "发送",
        "enter_question": "先输入一个问题",
        "running_test": "请求中…",
        "failed": "失败：{err}",
        "you": "[你] {q}",
        "saved": "[配置] 已保存到 {path}",
        "mode_set": "[模式] {mode}",
        "started": "[路由] 已启动 pid={pid}",
        "stopped": "[路由] 已停止",
        "not_started_here": "[路由] 不是本面板启动的，请手动停止",
        "copied": "[复制] {url}（模型填 duo，Key 随便）",
        "answered": "{by} · {elapsed}s · 原因={reason}",
    },
}


def http_json(url: str, payload=None, timeout=600):
    data = None if payload is None else json.dumps(payload).encode()
    req = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        return json.load(r)


def load_cfg() -> dict:
    if os.path.exists(CONFIG_PATH):
        try:
            with open(CONFIG_PATH, encoding="utf-8") as f:
                return json.load(f)
        except Exception:
            pass
    return {}


class App(tk.Tk):
    def __init__(self):
        super().__init__()
        self.cfg = load_cfg()
        self.lang = (self.cfg.get("ui", {}) or {}).get("language", "zh")
        if self.lang not in I18N:
            self.lang = "zh"
        self.proxy_proc = None
        self._build()
        self.after(500, self._poll)

    # ---------------- helpers ----------------
    def T(self, key: str) -> str:
        return I18N[self.lang].get(key, key)

    def mode_label(self, mode: str) -> str:
        return I18N[self.lang]["modes"].get(mode, mode)

    # ---------------- UI ----------------
    def _build(self):
        self.title(self.T("title"))
        self.geometry("900x780")
        self.minsize(820, 640)
        for child in self.winfo_children():
            child.destroy()

        # language row
        langbar = ttk.Frame(self)
        langbar.pack(fill="x", padx=10, pady=(8, 0))
        ttk.Label(langbar, text=self.T("lang") + ":").pack(side="left")
        self.lang_box = ttk.Combobox(langbar, state="readonly", width=10, values=["English", "中文"])
        self.lang_box.set("中文" if self.lang == "zh" else "English")
        self.lang_box.pack(side="left", padx=6)
        self.lang_box.bind("<<ComboboxSelected>>", self._switch_lang)

        box = ttk.LabelFrame(self, text=self.T("status"))
        box.pack(fill="x", padx=10, pady=6)
        self.lbl = ttk.Label(box, text=self.T("checking").format(base=self._base()))
        self.lbl.pack(side="left", padx=10, pady=6)
        ttk.Button(box, text=self.T("refresh"), command=self._poll).pack(side="right", padx=8)

        mode = ttk.LabelFrame(self, text=self.T("mode"))
        mode.pack(fill="x", padx=10, pady=4)
        self.mode = tk.StringVar(
            value=(self.cfg.get("server", {}) or {}).get("default_mode", "auto"))
        for key in ("auto", "local_first", "local_only", "cloud_only"):
            ttk.Radiobutton(mode, text=self.mode_label(key), value=key,
                            variable=self.mode, command=self._save_mode).pack(anchor="w", padx=10, pady=1)

        svc = ttk.LabelFrame(self, text=self.T("service"))
        svc.pack(fill="x", padx=10, pady=4)
        row = ttk.Frame(svc)
        row.pack(fill="x", padx=8, pady=6)
        ttk.Button(row, text=self.T("start"), command=self.start).pack(side="left", padx=3)
        ttk.Button(row, text=self.T("stop"), command=self.stop).pack(side="left", padx=3)
        ttk.Button(row, text=self.T("open"), command=self.open_ui).pack(side="left", padx=3)
        ttk.Button(row, text=self.T("copy"), command=self.copy_url).pack(side="left", padx=3)

        eps = ttk.LabelFrame(self, text=self.T("endpoints"))
        eps.pack(fill="x", padx=10, pady=4)
        g = ttk.Frame(eps)
        g.pack(fill="x", padx=8, pady=6)
        self.vars = {}
        fields = ["host", "port", "local_base", "local_model", "local_key",
                  "cloud_base", "cloud_model", "cloud_key"]
        for i, key in enumerate(fields):
            ttk.Label(g, text=self.T("fields")[key]).grid(row=i, column=0, sticky="e", padx=6, pady=2)
            var = tk.StringVar()
            self.vars[key] = var
            show = "*" if key.endswith("key") else ""
            ttk.Entry(g, textvariable=var, width=62, show=show).grid(row=i, column=1, sticky="we", padx=6, pady=2)
        g.columnconfigure(1, weight=1)
        ttk.Button(eps, text=self.T("save"), command=self._save_all).pack(anchor="e", padx=10, pady=(0, 6))

        test = ttk.LabelFrame(self, text=self.T("test"))
        test.pack(fill="both", expand=True, padx=10, pady=4)
        self.q = tk.Text(test, height=3, wrap="word")
        self.q.pack(fill="x", padx=8, pady=(6, 4))
        bar = ttk.Frame(test)
        bar.pack(fill="x", padx=8)
        ttk.Button(bar, text=self.T("send"), command=self._test).pack(side="left")
        self.info = ttk.Label(bar, text="")
        self.info.pack(side="left", padx=10)
        self.log = tk.Text(test, height=12, wrap="word", state="disabled")
        self.log.pack(fill="both", expand=True, padx=8, pady=6)

        self._load_fields()

    def _switch_lang(self, _event=None):
        self.lang = "zh" if self.lang_box.get() == "中文" else "en"
        self.cfg.setdefault("ui", {})["language"] = self.lang
        self._persist()
        self._build()

    # ---------------- config ----------------
    def _load_fields(self):
        c = self.cfg
        s, l, cl = c.get("server", {}) or {}, c.get("local", {}) or {}, c.get("cloud", {}) or {}
        self.vars["host"].set(str(s.get("host", "127.0.0.1")))
        self.vars["port"].set(str(s.get("port", 8095)))
        self.vars["local_base"].set(l.get("base_url", ""))
        self.vars["local_model"].set(l.get("model", ""))
        self.vars["local_key"].set(l.get("api_key", ""))
        self.vars["cloud_base"].set(cl.get("base_url", ""))
        self.vars["cloud_model"].set(cl.get("model", ""))
        self.vars["cloud_key"].set(cl.get("api_key", ""))

    def _collect(self) -> dict:
        return {
            "server": {"host": self.vars["host"].get(), "port": int(self.vars["port"].get() or 8095),
                       "default_mode": self.mode.get()},
            "local": {"base_url": self.vars["local_base"].get(), "model": self.vars["local_model"].get(),
                      "api_key": self.vars["local_key"].get()},
            "cloud": {"base_url": self.vars["cloud_base"].get(), "model": self.vars["cloud_model"].get(),
                      "api_key": self.vars["cloud_key"].get()},
        }

    def _persist(self):
        with open(CONFIG_PATH, "w", encoding="utf-8") as f:
            json.dump(self.cfg, f, ensure_ascii=False, indent=2)

    def _save_all(self):
        for k, v in self._collect().items():
            self.cfg.setdefault(k, {}).update(v)
        self.cfg.setdefault("ui", {})["language"] = self.lang
        self.cfg.setdefault("routing", {"refusal_patterns": [], "fallback_on_empty": True,
                                        "fallback_on_http_error": True, "cloud_min_tokens": 2048,
                                        "timeout_cloud_sec": 180, "timeout_local_sec": 900})
        self._persist()
        self._log(self.T("saved").format(path=CONFIG_PATH))
        try:
            http_json(self._base() + "/api/config", self._collect(), timeout=5)
        except Exception:
            pass

    def _save_mode(self):
        try:
            http_json(self._base() + "/api/config",
                      {"server": {"default_mode": self.mode.get()}}, timeout=5)
        except Exception:
            pass
        self._log(self.T("mode_set").format(mode=self.mode.get()))

    # ---------------- service ----------------
    def _base(self) -> str:
        host = self.vars["host"].get() if hasattr(self, "vars") else "127.0.0.1"
        port = self.vars["port"].get() if hasattr(self, "vars") else "8095"
        return f"http://{host}:{port}"

    def start(self):
        self._save_all()
        self.proxy_proc = subprocess.Popen(
            [sys.executable, os.path.join(HERE, "duo_router.py"), "--config", CONFIG_PATH],
            cwd=HERE, creationflags=0x08000000,
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        self._log(self.T("started").format(pid=self.proxy_proc.pid))

    def stop(self):
        if self.proxy_proc and self.proxy_proc.poll() is None:
            self.proxy_proc.terminate()
            self._log(self.T("stopped"))
        else:
            self._log(self.T("not_started_here"))

    def open_ui(self):
        os.startfile(self._base() + "/api/status")

    def copy_url(self):
        url = self._base() + "/v1"
        self.clipboard_clear()
        self.clipboard_append(url)
        self._log(self.T("copied").format(url=url))

    # ---------------- status / test ----------------
    def _poll(self):
        def work():
            try:
                s = http_json(self._base() + "/api/status", timeout=4)
                up = "up" if (s.get("local") or {}).get("up") else "down"
                text = self.T("running").format(base=self._base(), mode=s.get("mode", "?"), up=up)
            except Exception:
                text = self.T("not_running").format(base=self._base())
            try:
                self.lbl.config(text=text)
            except Exception:
                return
            self.after(4000, self._poll)
        threading.Thread(target=work, daemon=True).start()

    def _test(self):
        q = self.q.get("1.0", "end").strip()
        if not q:
            messagebox.showinfo("duo-router", self.T("enter_question"))
            return
        self.info.config(text=self.T("running_test"))

        def work():
            try:
                r = http_json(self._base() + "/api/test",
                              {"question": q, "mode": self.mode.get()}, timeout=900)
                by = r.get("by")
                if by == "cloud":
                    by = "cloud" if self.lang == "en" else "云端"
                elif by == "local":
                    by = "local" if self.lang == "en" else "本地"
                self.info.config(text=self.T("answered").format(
                    by=by, elapsed=r.get("elapsed"), reason=r.get("reason")))
                self._log(self.T("you").format(q=q))
                self._log(f"[{by}] {r.get('content', '')}")
            except Exception as e:  # noqa: BLE001
                self.info.config(text=self.T("failed").format(err=e))
                self._log(self.T("failed").format(err=e))
        threading.Thread(target=work, daemon=True).start()

    def _log(self, text: str):
        self.log.config(state="normal")
        self.log.insert("end", text + "\n")
        self.log.see("end")
        self.log.config(state="disabled")


if __name__ == "__main__":
    App().mainloop()