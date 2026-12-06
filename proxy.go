package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type Proxy struct {
	cfg    *Config
	stats  *Stats
	client *http.Client
	mcache modelsCache
}

// httpClient 是所有出站请求共用的，带安卓可用的 DNS 解析器。
var httpClient = func() *http.Client {
	d := &net.Dialer{
		Timeout:  15 * time.Second,
		KeepAlive: 30 * time.Second,
		Resolver:  newResolver(),
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           d.DialContext,
			MaxIdleConnsPerHost:   8,
			ResponseHeaderTimeout: 120 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
		},
		// 不设总超时，流式响应可能很长
	}
}()

func newProxy(cfg *Config) *Proxy {
	return &Proxy{cfg: cfg, stats: newStats(), client: httpClient}
}

// auth 检查客户端 key。本机回环且开了 allow_no_key 时放行。
func (p *Proxy) auth(w http.ResponseWriter, r *http.Request) bool {
	if p.cfg.AllowNoKey && isLoopback(r) {
		return true
	}
	tok := strings.TrimSpace(p.cfg.LocalToken)
	if tok == "" {
		return true
	}
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") && strings.TrimSpace(h[7:]) == tok {
		return true
	}
	if r.Header.Get("x-api-key") == tok {
		return true
	}
	errJSON(w, http.StatusUnauthorized, "invalid local token")
	return false
}

func (p *Proxy) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		errJSON(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	if !p.auth(w, r) {
		return
	}
	start := time.Now()

	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		errJSON(w, http.StatusBadRequest, "read body: "+err.Error())
		return
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		errJSON(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	model, _ := body["model"].(string)
	stream, _ := body["stream"].(bool)

	up, realModel := p.cfg.resolve(model)
	if up == nil {
		errJSON(w, http.StatusBadGateway, "还没有可用的服务商，先在 App 里添加一个")
		return
	}
	if up.Type != "" && up.Type != "openai" {
		errJSON(w, http.StatusNotImplemented, "upstream type "+up.Type+" not supported yet")
		return
	}

	body["model"] = realModel
	newBody, _ := json.Marshal(body)

	url := strings.TrimRight(up.BaseURL, "/") + "/v1/chat/completions"
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(newBody))
	if err != nil {
		errJSON(w, http.StatusInternalServerError, "build request: "+err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+up.APIKey)
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}

	resp, err := p.client.Do(req)
	if err != nil {
		p.stats.record(Usage{
			TS: time.Now().Format(time.RFC3339), Model: model, Upstream: up.Name,
			Status: 502, MS: time.Since(start).Milliseconds(), Stream: stream, InBytes: len(newBody),
		})
		errJSON(w, http.StatusBadGateway, "upstream: "+err.Error())
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)

	rc := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	var outBytes int
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				break
			}
			outBytes += n
			if stream {
				_ = rc.Flush()
			}
		}
		if rerr != nil {
			break
		}
	}

	p.stats.record(Usage{
		TS: time.Now().Format(time.RFC3339), Model: model, Upstream: up.Name,
		Status: resp.StatusCode, MS: time.Since(start).Milliseconds(),
		Stream: stream, InBytes: len(newBody), OutBytes: outBytes,
	})
}

// handleModels 返回可用模型列表：先问服务商要，问不到给常见列表。
func (p *Proxy) handleModels(w http.ResponseWriter, r *http.Request) {
	if !p.auth(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   p.listModels(r.Context()),
	})
}
