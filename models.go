package main

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type modelEntry struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

type modelsCache struct {
	mu   sync.Mutex
	at   time.Time
	data []modelEntry
}

func (c *Proxy) listModels(ctx context.Context) []modelEntry {
	c.mcache.mu.Lock()
	if time.Since(c.mcache.at) < 60*time.Second && c.mcache.data != nil {
		out := c.mcache.data
		c.mcache.mu.Unlock()
		return out
	}
	c.mcache.mu.Unlock()

	seen := map[string]modelEntry{}
	add := func(id, owner string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; !ok {
			seen[id] = modelEntry{ID: id, Object: "model", Created: time.Now().Unix(), OwnedBy: owner}
		}
	}

	// 1. 别名
	for alias := range c.cfg.Aliases {
		add(alias, "pocketgate")
	}

	multi := len(c.cfg.Providers) > 1
	fetched := false
	for i := range c.cfg.Providers {
		p := &c.cfg.Providers[i]
		if !p.on() {
			continue
		}
		// 2. 配置里登记的模型
		for _, m := range p.Models {
			if multi {
				add(p.Name+"/"+m, p.Name)
			}
			add(m, p.Name)
		}
		// 3. 问服务商要
		ids := fetchProviderModels(ctx, p)
		if len(ids) > 0 {
			fetched = true
		}
		for _, id := range ids {
			if multi {
				add(p.Name+"/"+id, p.Name)
			}
			add(id, p.Name)
		}
	}

	_ = fetched
	out := make([]modelEntry, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	c.mcache.mu.Lock()
	c.mcache.at = time.Now()
	c.mcache.data = out
	c.mcache.mu.Unlock()
	return out
}

func fetchProviderModels(ctx context.Context, p *Provider) []string {
	url := strings.TrimRight(p.BaseURL, "/") + "/v1/models"
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil
	}
	ids := make([]string, 0, len(out.Data))
	for _, d := range out.Data {
		if d.ID != "" {
			ids = append(ids, d.ID)
		}
	}
	return ids
}
