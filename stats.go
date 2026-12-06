package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Usage 是一条调用记录。
type Usage struct {
	TS       string `json:"ts"`
	Model    string `json:"model"`
	Upstream string `json:"upstream"`
	Status   int    `json:"status"`
	MS       int64  `json:"ms"`
	Stream   bool   `json:"stream"`
	InBytes  int    `json:"in_bytes"`
	OutBytes int    `json:"out_bytes"`
}

// Stats 是内存里的当日汇总，给面板看。
type Stats struct {
	mu       sync.Mutex
	Day      string         `json:"day"`
	Total    int64          `json:"total"`
	Errors   int64          `json:"errors"`
	ByModel  map[string]int64 `json:"by_model"`
	LastAt   string         `json:"last_at"`
	LastMS   int64          `json:"last_ms"`
	TotalOut int64          `json:"total_out_bytes"`
}

func newStats() *Stats {
	return &Stats{Day: time.Now().Format("2006-01-02"), ByModel: map[string]int64{}}
}

func (s *Stats) record(u Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := time.Now().Format("2006-01-02")
	if day != s.Day {
		s.Day = day
		s.Total, s.Errors, s.TotalOut = 0, 0, 0
		s.ByModel = map[string]int64{}
	}
	s.Total++
	if u.Status >= 400 {
		s.Errors++
	}
	s.ByModel[u.Model]++
	s.LastAt = u.TS
	s.LastMS = u.MS
	s.TotalOut += int64(u.OutBytes)
}

// Snapshot 是 Stats 的无锁快照，专门给面板用。
type Snapshot struct {
	Day      string           `json:"day"`
	Total    int64            `json:"total"`
	Errors   int64            `json:"errors"`
	ByModel  map[string]int64 `json:"by_model"`
	LastAt   string           `json:"last_at"`
	LastMS   int64            `json:"last_ms"`
	TotalOut int64            `json:"total_out_bytes"`
}

func (s *Stats) snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := Snapshot{Day: s.Day, Total: s.Total, Errors: s.Errors,
		LastAt: s.LastAt, LastMS: s.LastMS, TotalOut: s.TotalOut,
		ByModel: map[string]int64{}}
	for k, v := range s.ByModel {
		cp.ByModel[k] = v
	}
	return cp
}

// isLoopback 判断请求是否来自本机。
func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func errJSON(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{
		"error": map[string]any{"message": msg, "type": "pocketgate_error", "code": code},
	})
}
