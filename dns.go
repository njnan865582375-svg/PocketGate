package main

import (
	"context"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

// 安卓没有 /etc/resolv.conf，Go 自带的解析器会去连 127.0.0.1:53 然后失败。
// 所以这里从环境变量 POCKETGATE_DNS（由 App 从系统读出来传入）拿 DNS 服务器。
func newResolver() *net.Resolver {
	servers := dnsServers()
	var idx int64
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 6 * time.Second}
			n := atomic.AddInt64(&idx, 1)
			srv := servers[int(n-1)%len(servers)]
			return d.DialContext(ctx, "udp", srv)
		},
	}
}

func dnsServers() []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if !strings.Contains(s, ":") {
			s += ":53"
		}
		out = append(out, s)
	}
	for _, s := range strings.FieldsFunc(os.Getenv("POCKETGATE_DNS"), func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n'
	}) {
		add(s)
	}
	if len(out) == 0 {
		if b, err := os.ReadFile("/etc/resolv.conf"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				f := strings.Fields(line)
				if len(f) >= 2 && f[0] == "nameserver" {
					add(f[1])
				}
			}
		}
	}
	if len(out) == 0 {
		out = []string{"223.5.5.5:53", "119.29.29.29:53", "8.8.8.8:53"}
	}
	return out
}
