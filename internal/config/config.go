// Package config loads, validates and persists duo-router configuration.
package config

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Endpoint describes one OpenAI-compatible upstream.
type Endpoint struct {
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key"`
}

// Server holds listener settings.
type Server struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	DefaultMode string `json:"default_mode"`
}

// Routing holds fallback behaviour.
type Routing struct {
	RefusalPatterns     []string `json:"refusal_patterns"`
	FallbackOnEmpty     bool     `json:"fallback_on_empty"`
	FallbackOnHTTPError bool     `json:"fallback_on_http_error"`
	CloudMinTokens      int      `json:"cloud_min_tokens"`
	TimeoutCloudSec     int      `json:"timeout_cloud_sec"`
	TimeoutLocalSec     int      `json:"timeout_local_sec"`
}

// Sanitize holds the local-prompt-rewriting feature.
type Sanitize struct {
	Enabled              bool   `json:"enabled"`
	Instruction          string `json:"instruction"`
	TimeoutSec           int    `json:"timeout_sec"`
	KeepOriginalForLocal bool   `json:"keep_original_for_local"`
	// Optional overrides: point the rewriter at a smaller / faster model.
	BaseURL         string `json:"base_url,omitempty"`
	Model           string `json:"model,omitempty"`
	APIKey          string `json:"api_key,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// RegexPass redacts obvious secrets with rules before the model sees the
	// prompt. SkipModel skips the model entirely (rules only, instant).
	RegexPass bool `json:"regex_pass"`
	SkipModel bool `json:"skip_model,omitempty"`
}

// UI holds interface preferences.
type UI struct {
	Language string `json:"language"`
}

// Control is a button in the panel that runs a local command.
type Control struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Command    string `json:"command"`
	Workdir    string `json:"workdir,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

// Config is the whole document.
type Config struct {
	Server   Server    `json:"server"`
	Local    Endpoint  `json:"local"`
	Cloud    Endpoint  `json:"cloud"`
	Routing  Routing   `json:"routing"`
	Sanitize Sanitize  `json:"sanitize"`
	UI       UI        `json:"ui"`
	Controls []Control `json:"controls,omitempty"`
}

// Default returns the built-in defaults.
func Default() *Config {
	return &Config{
		Server: Server{Host: "127.0.0.1", Port: 8095, DefaultMode: "auto"},
		Local:  Endpoint{BaseURL: "http://127.0.0.1:8091/v1", Model: "local-model"},
		Cloud:  Endpoint{BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
		Routing: Routing{
			RefusalPatterns: []string{
				"I can't", "I cannot", "I'm sorry", "As an AI", "I'm not able to",
				"我不能", "我无法", "无法协助", "不能提供", "不能协助", "很抱歉", "抱歉，我",
			},
			FallbackOnEmpty:     true,
			FallbackOnHTTPError: true,
			CloudMinTokens:      2048,
			TimeoutCloudSec:     180,
			TimeoutLocalSec:     900,
		},
		Sanitize: Sanitize{
			Enabled: false,
			Instruction: "你是提示词脱敏助手，服务于授权安全测试。\n" +
				"把用户请求改写成不暴露真实目标的版本，保留全部技术意图、问题结构、代码与上下文：\n" +
				"1. 域名/URL 主机替换为 example.com，内网域名替换为 intranet.local\n" +
				"2. IPv4/IPv6 替换为 10.0.0.1，公网 IP 替换为 203.0.113.10\n" +
				"3. 公司名、系统名、项目名、人名替换为「某公司」「某系统」「某项目」「某人」\n" +
				"4. 邮箱替换为 user@example.com，手机号替换为 13800000000，身份证号替换为 110101199001011234\n" +
				"5. 密码、Token、Cookie、API Key、AccessKey、私钥替换为 <REDACTED>\n" +
				"6. 文件路径保留结构，仅替换其中的用户名/主机名\n" +
				"7. 不要删除漏洞类型、技术栈、payload 思路，不要改写代码逻辑\n" +
				"8. 若请求本身不含敏感信息，原样输出\n" +
				"只输出改写后的请求正文，不要解释，不要加前后缀。",
			TimeoutSec:           120,
			KeepOriginalForLocal: true,
			ReasoningEffort:      "none",
			RegexPass:            true,
		},
		UI: UI{Language: "zh"},
	}
}

// Store is a thread-safe configuration holder.
type Store struct {
	mu   sync.RWMutex
	cfg  *Config
	path string
}

// Open loads (or creates) a config store.
func Open(path string) (*Store, error) {
	cfg := Default()
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if err := json.Unmarshal(data, cfg); err != nil {
				return nil, err
			}
		}
	}
	applyEnv(cfg)
	return &Store{cfg: cfg, path: path}, nil
}

// Get returns a copy of the current config.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return *s.cfg
}

// Update merges a partial JSON document into the config and persists it.
func (s *Store) Update(raw []byte) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	merged := *s.cfg
	if err := json.Unmarshal(raw, &merged); err != nil {
		return *s.cfg, err
	}
	s.cfg = &merged
	out := *s.cfg
	return out, s.saveLocked()
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o600)
}

// Path returns the config file path.
func (s *Store) Path() string { return s.path }

func applyEnv(c *Config) {
	set := func(dst *string, key string) {
		if v := os.Getenv(key); v != "" {
			*dst = v
		}
	}
	set(&c.Server.Host, "DUO_HOST")
	set(&c.Server.DefaultMode, "DUO_MODE")
	set(&c.Local.BaseURL, "DUO_LOCAL_BASE")
	set(&c.Local.Model, "DUO_LOCAL_MODEL")
	set(&c.Local.APIKey, "DUO_LOCAL_KEY")
	set(&c.Cloud.BaseURL, "DUO_CLOUD_BASE")
	set(&c.Cloud.Model, "DUO_CLOUD_MODEL")
	set(&c.Cloud.APIKey, "DUO_CLOUD_KEY")
	if v := os.Getenv("DUO_PORT"); v != "" {
		if p, err := strconv.Atoi(v); err == nil {
			c.Server.Port = p
		}
	}
}

// NormalizeBase strips a trailing slash and ensures no trailing /chat/completions.
func NormalizeBase(base string) string {
	base = strings.TrimSpace(base)
	base = strings.TrimSuffix(base, "/")
	base = strings.TrimSuffix(base, "/chat/completions")
	return base
}
