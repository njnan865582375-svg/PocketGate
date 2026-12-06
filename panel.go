package main

import (
	_ "embed"
	"net/http"
	"time"
)

//go:embed panel/index.html
var panelHTML []byte

func (p *Proxy) handlePanel(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(panelHTML)
}

func (p *Proxy) handleState(w http.ResponseWriter, r *http.Request) {
	s := p.stats.snapshot()
	type upView struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		BaseURL string `json:"base_url"`
	}
	ups := make([]upView, 0, len(p.cfg.Providers))
	for _, u := range p.cfg.Providers {
		ups = append(ups, upView{Name: u.Name, Type: u.Type, BaseURL: u.BaseURL})
	}
	models := make([]string, 0, len(p.cfg.Aliases))
	for k := range p.cfg.Aliases {
		models = append(models, k)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"version":  version,
		"addr":     p.cfg.Addr,
		"uptime_s": int(time.Since(startedAt).Seconds()),
		"day":      s.Day,
		"total":    s.Total,
		"errors":   s.Errors,
		"last_at":  s.LastAt,
		"last_ms":  s.LastMS,
		"by_model": s.ByModel,
		"upstreams": ups,
		"providers": ups,
		"default":   p.cfg.Default,
		"models":   models,
	})
}
