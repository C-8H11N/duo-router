// Command duo-router runs the cloud-first router with local fallback.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/C-8H11N/duo-router/internal/api"
	"github.com/C-8H11N/duo-router/internal/config"
)

const version = "0.2.1"

func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(filepath.Dir(exe), "config.json")
}

func main() {
	cfgPath := flag.String("config", "", "path to config.json (default: next to the executable)")
	host := flag.String("host", "", "listen host (overrides config)")
	port := flag.Int("port", 0, "listen port (overrides config)")
	mode := flag.String("mode", "", "default routing mode: auto|local_first|local_only|cloud_only")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println("duo-router " + version)
		return
	}

	path := *cfgPath
	if path == "" {
		path = defaultConfigPath()
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		// First run: write a config next to the executable so users have something to edit.
		cfg := config.Default()
		data, _ := json.MarshalIndent(cfg, "", "  ")
		_ = os.WriteFile(path, data, 0o600)
		log.Printf("created default config at %s", path)
	}

	store, err := config.Open(path)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	cfg := store.Get()

	overlay := map[string]any{}
	serverOverlay := map[string]any{}
	if *host != "" {
		serverOverlay["host"] = *host
	}
	if *port != 0 {
		serverOverlay["port"] = *port
	}
	if *mode != "" {
		serverOverlay["default_mode"] = *mode
	}
	if len(serverOverlay) > 0 {
		overlay["server"] = serverOverlay
		data, _ := json.Marshal(overlay)
		if _, err := store.Update(data); err != nil {
			log.Printf("override: %v", err)
		}
		cfg = store.Get()
	}

	addr := fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.New(store, version).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("duo-router %s listening on http://%s", version, addr)
	log.Printf("  mode  : %s", cfg.Server.DefaultMode)
	log.Printf("  local : %s (%s)", cfg.Local.BaseURL, cfg.Local.Model)
	log.Printf("  cloud : %s (%s)", cfg.Cloud.BaseURL, cfg.Cloud.Model)
	log.Printf("  panel : http://%s/  (OpenAI: /v1/chat/completions, Anthropic: /v1/messages)", addr)
	log.Printf("  config: %s", path)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server: %v", err)
	}
}

