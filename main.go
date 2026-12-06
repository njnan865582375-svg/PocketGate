package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const version = "0.6.0"

var startedAt = time.Now()

func main() {
	var (
		cfgPath = flag.String("c", "", "配置文件路径")
		doState = flag.Bool("state", false, "打印运行状态 JSON 后退出")
		doPing  = flag.Bool("ping", false, "探活，成功返回 0")
		doVer   = flag.Bool("version", false, "打印版本")
	)
	flag.Parse()

	if *doVer {
		fmt.Println(version)
		return
	}

	cfg, path, err := LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("读取配置失败: %v", err)
	}

	if *doPing || *doState {
		os.Exit(queryState(cfg, *doState))
	}

	p := newProxy(cfg)
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", p.handleChat)
	mux.HandleFunc("/v1/models", p.handleModels)
	mux.HandleFunc("/api/state", p.handleState)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/", p.handlePanel)

	writePid()
	defer removePid()

	log.Printf("PocketGate %s 启动，监听 %s", version, cfg.Addr)
	log.Printf("配置文件: %s | 服务商 %d 个 | 默认 %q", path, len(cfg.Providers), cfg.Default)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           logRequests(mux),
		ReadHeaderTimeout: 15 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("监听失败: %v", err)
	}
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && r.URL.Path != "/api/state" {
			log.Printf("%s %s %s", r.RemoteAddr, r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}

func pidPath() string { return filepath.Join(homeDir(), "pocketgate.pid") }

func writePid() {
	_ = os.MkdirAll(homeDir(), 0o755)
	_ = os.WriteFile(pidPath(), []byte(strconv.Itoa(os.Getpid())), 0o644)
}

func removePid() { _ = os.Remove(pidPath()) }

func queryState(cfg *Config, full bool) int {
	url := "http://" + cfg.Addr + "/api/state"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 1
	}
	if cfg.LocalToken != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.LocalToken)
	}
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		if full {
			fmt.Println(`{"ok":false}`)
		}
		return 1
	}
	defer resp.Body.Close()
	if !full {
		if resp.StatusCode == 200 {
			fmt.Println("running")
			return 0
		}
		return 1
	}
	b, _ := io.ReadAll(resp.Body)
	var v any
	if json.Unmarshal(b, &v) == nil {
		out, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	fmt.Println(string(b))
	return 0
}
