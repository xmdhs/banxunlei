package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultGeoIPURL   = "https://api.live.bilibili.com/ip_service/v1/ip_service/get_ip_addr"
	geoIPCacheTTL     = 12 * time.Hour
	geoIPMaxCacheSize = 4096
)

type GeoIPInfo struct {
	IP        string `json:"ip"`
	Country   string `json:"country,omitempty"`
	Region    string `json:"region,omitempty"`
	City      string `json:"city,omitempty"`
	ISP       string `json:"isp,omitempty"`
	Latitude  string `json:"latitude,omitempty"`
	Longitude string `json:"longitude,omitempty"`
	Private   bool   `json:"private,omitempty"`
	Error     string `json:"error,omitempty"`
}

type biliIPResp struct {
	Code    int        `json:"code"`
	Data    biliIPData `json:"data"`
	Message string     `json:"message"`
	Msg     string     `json:"msg"`
}

type biliIPData struct {
	Addr      string `json:"addr"`
	City      string `json:"city"`
	Country   string `json:"country"`
	ISP       string `json:"isp"`
	Latitude  string `json:"latitude"`
	Longitude string `json:"longitude"`
	Province  string `json:"province"`
}

type geoCacheEntry struct {
	info      GeoIPInfo
	expiresAt time.Time
}

type GeoIPResolver struct {
	endpoint string
	client   *http.Client

	mu    sync.RWMutex
	cache map[string]geoCacheEntry
}

func NewGeoIPResolver(endpoint string) *GeoIPResolver {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultGeoIPURL
	}
	return &GeoIPResolver{
		endpoint: endpoint,
		client:   &http.Client{Timeout: 6 * time.Second},
		cache:    make(map[string]geoCacheEntry),
	}
}

func isNonPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast()
}

func (g *GeoIPResolver) Lookup(ctx context.Context, rawIP string) GeoIPInfo {
	ip := strings.TrimSpace(rawIP)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return GeoIPInfo{IP: ip, Error: "invalid ip"}
	}
	addr = addr.Unmap()
	ip = addr.String()

	if isNonPublicAddr(addr) {
		return GeoIPInfo{IP: ip, Country: "局域网/保留地址", Private: true}
	}

	now := time.Now()
	g.mu.RLock()
	if ent, ok := g.cache[ip]; ok && ent.expiresAt.After(now) {
		g.mu.RUnlock()
		return ent.info
	}
	g.mu.RUnlock()

	u, err := url.Parse(g.endpoint)
	if err != nil {
		return GeoIPInfo{IP: ip, Error: err.Error()}
	}
	q := u.Query()
	q.Set("ip", ip)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return GeoIPInfo{IP: ip, Error: err.Error()}
	}
	req.Header.Set("Accept", "application/json")

	resp, err := g.client.Do(req)
	if err != nil {
		return GeoIPInfo{IP: ip, Error: err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return GeoIPInfo{IP: ip, Error: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	if err != nil {
		return GeoIPInfo{IP: ip, Error: err.Error()}
	}
	var parsed biliIPResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return GeoIPInfo{IP: ip, Error: err.Error()}
	}
	if parsed.Code != 0 {
		msg := strings.TrimSpace(parsed.Msg)
		if msg == "" {
			msg = strings.TrimSpace(parsed.Message)
		}
		if msg == "" {
			msg = fmt.Sprintf("code=%d", parsed.Code)
		}
		return GeoIPInfo{IP: ip, Error: msg}
	}

	info := GeoIPInfo{
		IP:        ip,
		Country:   strings.TrimSpace(parsed.Data.Country),
		Region:    strings.TrimSpace(parsed.Data.Province),
		City:      strings.TrimSpace(parsed.Data.City),
		ISP:       strings.TrimSpace(parsed.Data.ISP),
		Latitude:  strings.TrimSpace(parsed.Data.Latitude),
		Longitude: strings.TrimSpace(parsed.Data.Longitude),
	}

	g.mu.Lock()
	if len(g.cache) >= geoIPMaxCacheSize {
		for k, v := range g.cache {
			if !v.expiresAt.After(now) || len(g.cache) >= geoIPMaxCacheSize {
				delete(g.cache, k)
				if len(g.cache) < geoIPMaxCacheSize*3/4 {
					break
				}
			}
		}
	}
	g.cache[ip] = geoCacheEntry{info: info, expiresAt: now.Add(geoIPCacheTTL)}
	g.mu.Unlock()
	return info
}

func (g *GeoIPResolver) LookupBatch(ctx context.Context, ips []string) map[string]GeoIPInfo {
	seen := make(map[string]struct{}, len(ips))
	unique := make([]string, 0, len(ips))
	for _, raw := range ips {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			continue
		}
		if _, ok := seen[ip]; ok {
			continue
		}
		seen[ip] = struct{}{}
		unique = append(unique, ip)
		if len(unique) >= 50 {
			break
		}
	}

	out := make(map[string]GeoIPInfo, len(unique))
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		sem = make(chan struct{}, 4)
	)
	for _, ip := range unique {
		ip := ip
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			info := g.Lookup(ctx, ip)
			mu.Lock()
			out[ip] = info
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
