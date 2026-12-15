// Package webui embeds the browser control panel.
package webui

import (
	_ "embed"
	"net/http"
)

//go:embed assets/index.html
var indexHTML []byte

// Handler serves the single-page control panel.
func Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	}
}
