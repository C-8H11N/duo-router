#!/usr/bin/env python3
"""duo-router control panel (tkinter).

Start/stop the router, edit endpoints and ports, switch routing mode, and run a
routing test that shows which model answered.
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

MODES = {
    "auto": "Cloud first, local fallback on refusal",
    "local_first": "Local first, cloud when local refuses",
    "local_only": "Local only (sensitive data)",
    "cloud_only": "Cloud only",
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
        self.title("duo-router control panel")
        self.geometry("900x760")
        self.minsize(820, 640)
        self.proxy_proc = None
        self.cfg = load_cfg()
        self._build()
        self._load_fields()
        self.after(500, self._poll)

    # ---------------- UI ----------------
    def _build(self):
        box = ttk.LabelFrame(self, text="Status")
        box.pack(fill="x", padx=10, pady=6)
        self.lbl = ttk.Label(box, text="proxy: checking ...")
        self.lbl.pack(side="left", padx=10, pady=6)
        ttk.Button(box, text="Refresh", command=self._poll).pack(side="right", padx=8)

        mode = ttk.LabelFrame(self, text="Routing mode (saved as default)")
        mode.pack(fill="x", padx=10, pady=4)
        self.mode = tk.StringVar(value=self.cfg.get("server", {}).get("default_mode", "auto"))
        for key, label in MODES.items():
            ttk.Radiobutton(mode, text=f"{key} — {label}", value=key,
                            variable=self.mode, command=self._save_mode).pack(anchor="w", padx=10, pady=1)

        svc = ttk.LabelFrame(self, text="Router service")
        svc.pack(fill="x", padx=10, pady=4)
        row = ttk.Frame(svc)
        row.pack(fill="x", padx=8, pady=6)
        ttk.Button(row, text="Start router", command=self.start).pack(side="left", padx=3)
        ttk.Button(row, text="Stop router", command=self.stop).pack(side="left", padx=3)
        ttk.Button(row, text="Open in browser", command=self.open_ui).pack(side="left", padx=3)
        ttk.Button(row, text="Copy base URL", command=self.copy_url).pack(side="left", padx=3)

        eps = ttk.LabelFrame(self, text="Endpoints")
        eps.pack(fill="x", padx=10, pady=4)
        g = ttk.Frame(eps)
        g.pack(fill="x", padx=8, pady=6)
        self.vars = {}
        fields = [
            ("host", "Host", "server"), ("port", "Port", "server"),
            ("local_base", "Local base URL", "local"), ("local_model", "Local model", "local"),
            ("local_key", "Local API key", "local"),
            ("cloud_base", "Cloud base URL", "cloud"), ("cloud_model", "Cloud model", "cloud"),
            ("cloud_key", "Cloud API key", "cloud"),
        ]
        for i, (key, label, _sec) in enumerate(fields):
            ttk.Label(g, text=label).grid(row=i, column=0, sticky="e", padx=6, pady=2)
            var = tk.StringVar()
            self.vars[key] = var
            show = "*" if key.endswith("key") else ""
            ttk.Entry(g, textvariable=var, width=62, show=show).grid(row=i, column=1, sticky="we", padx=6, pady=2)
        g.columnconfigure(1, weight=1)
        ttk.Button(eps, text="Save config", command=self._save_all).pack(anchor="e", padx=10, pady=(0, 6))

        test = ttk.LabelFrame(self, text="Routing test")
        test.pack(fill="both", expand=True, padx=10, pady=4)
        self.q = tk.Text(test, height=3, wrap="word")
        self.q.pack(fill="x", padx=8, pady=(6, 4))
        bar = ttk.Frame(test)
        bar.pack(fill="x", padx=8)
        ttk.Button(bar, text="Send", command=self._test).pack(side="left")
        self.info = ttk.Label(bar, text="")
        self.info.pack(side="left", padx=10)
        self.log = tk.Text(test, height=13, wrap="word", state="disabled")
        self.log.pack(fill="both", expand=True, padx=8, pady=6)

    # ---------------- config ----------------
    def _load_fields(self):
        c = self.cfg
        s, l, cl = c.get("server", {}), c.get("local", {}), c.get("cloud", {})
        self.vars["host"].set(str(s.get("host", "127.0.0.1")))
        self.vars["port"].set(str(s.get("port", 8095)))
        self.vars["local_base"].set(l.get("base_url", "http://127.0.0.1:8091/v1"))
        self.vars["local_model"].set(l.get("model", ""))
        self.vars["local_key"].set(l.get("api_key", ""))
        self.vars["cloud_base"].set(cl.get("base_url", "https://api.deepseek.com/v1"))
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

    def _save_all(self):
        cfg = self.cfg
        for k, v in self._collect().items():
            cfg.setdefault(k, {}).update(v)
        cfg.setdefault("routing", {"refusal_patterns": [], "fallback_on_empty": True,
                                   "fallback_on_http_error": True, "cloud_min_tokens": 2048,
                                   "timeout_cloud_sec": 180, "timeout_local_sec": 900})
        with open(CONFIG_PATH, "w", encoding="utf-8") as f:
            json.dump(cfg, f, ensure_ascii=False, indent=2)
        self._log("[config] saved to " + CONFIG_PATH)
        try:
            http_json(self._base() + "/api/config", self._collect(), timeout=5)
        except Exception:
            pass

    def _save_mode(self):
        try:
            http_json(self._base() + "/api/config", {"server": {"default_mode": self.mode.get()}}, timeout=5)
            self._log(f"[mode] {self.mode.get()}")
        except Exception:
            self._log(f"[mode] {self.mode.get()} (saved locally)")

    # ---------------- service ----------------
    def _base(self) -> str:
        return f"http://{self.vars['host'].get()}:{self.vars['port'].get()}"

    def start(self):
        self._save_all()
        self.proxy_proc = subprocess.Popen(
            [sys.executable, os.path.join(HERE, "duo_router.py"), "--config", CONFIG_PATH],
            cwd=HERE, creationflags=0x08000000,
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        self._log(f"[router] started pid={self.proxy_proc.pid}")

    def stop(self):
        if self.proxy_proc and self.proxy_proc.poll() is None:
            self.proxy_proc.terminate()
            self._log("[router] stopped")
        else:
            self._log("[router] not started from this panel")

    def open_ui(self):
        os.startfile(self._base() + "/api/status")

    def copy_url(self):
        self.clipboard_clear()
        self.clipboard_append(self._base() + "/v1")
        self._log(f"[copy] {self._base()}/v1  (model: duo, key: any)")

    # ---------------- status / test ----------------
    def _poll(self):
        def work():
            try:
                s = http_json(self._base() + "/api/status", timeout=4)
                mode = s.get("mode", "?")
                up = "up" if s.get("local", {}).get("up") else "down"
                self.lbl.config(text=f"router {self._base()}: running · mode={mode} · local {up}")
            except Exception:
                self.lbl.config(text=f"router {self._base()}: not running")
            self.after(4000, self._poll)
        threading.Thread(target=work, daemon=True).start()

    def _test(self):
        q = self.q.get("1.0", "end").strip()
        if not q:
            messagebox.showinfo("duo-router", "Enter a question first")
            return
        self.info.config(text="running ...")

        def work():
            try:
                r = http_json(self._base() + "/api/test",
                              {"question": q, "mode": self.mode.get()}, timeout=900)
                self.info.config(text=f"{r.get('by')} · {r.get('elapsed')}s · reason={r.get('reason')}")
                self._log(f"\n[you] {q}\n[{r.get('by')}] {r.get('content', '')}")
            except Exception as e:
                self.info.config(text=f"failed: {e}")
                self._log(f"[error] {e}")
        threading.Thread(target=work, daemon=True).start()

    def _log(self, text: str):
        self.log.config(state="normal")
        self.log.insert("end", text + "\n")
        self.log.see("end")
        self.log.config(state="disabled")


if __name__ == "__main__":
    App().mainloop()