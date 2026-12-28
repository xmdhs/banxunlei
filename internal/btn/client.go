package btn

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	randv2 "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xmdhs/banxunlei/internal/rules"
	"github.com/xmdhs/banxunlei/internal/store"
)

const (
	ProtocolReadableVersion = "2.0.1"
	ProtocolImplVersion     = 20
	configRetryPeriod       = 600 * time.Second
)

type Options struct {
	Enabled           bool
	ConfigURL         string
	AppID             string
	AppSecret         string
	Submit            bool
	ForceIPv4         bool
	AppVersion        string
	ReportHistory     *ReportHistory
	OnAllowListUpdate func(allowList *rules.IPList)
}

type AbilityStatus struct {
	Name         string `json:"name"`
	Enabled      bool   `json:"enabled"`
	LastSuccess  bool   `json:"last_success"`
	LastMessage  string `json:"last_message"`
	LastUpdateAt int64  `json:"last_update_at"`
	RuleVersion  string `json:"rule_version,omitempty"`
	RuleCount    int    `json:"rule_count,omitempty"`
	ExternalIP   string `json:"external_ip,omitempty"`
}

type NetworkStatus struct {
	Enabled        bool            `json:"enabled"`
	ConfigSuccess  bool            `json:"config_success"`
	ConfigURL      string          `json:"config_url"`
	ConfigResult   string          `json:"config_result"`
	InstallationID string          `json:"installation_id"`
	Submit         bool            `json:"submit"`
	ForceIPv4      bool            `json:"force_ipv4"`
	Abilities      []AbilityStatus `json:"abilities"`
	IframeEndpoint string          `json:"iframe_endpoint,omitempty"`
}

type configResponse struct {
	MinProtocolVersion int                        `json:"min_protocol_version"`
	MaxProtocolVersion int                        `json:"max_protocol_version"`
	Ability            map[string]json.RawMessage `json:"ability"`
	PoWCaptcha         *struct {
		Endpoint string `json:"endpoint"`
	} `json:"proof_of_work_captcha"`
}

type baseAbilityConfig struct {
	ConfigKey          string `json:"config_key"`
	Endpoint           string `json:"endpoint"`
	Interval           int64  `json:"interval"`
	RandomInitialDelay int64  `json:"random_initial_delay"`
	PoWCaptcha         bool   `json:"pow_captcha"`
	Version            string `json:"version"`
	MultiIf            bool   `json:"multi_if"`
}

type peerIdentityRuleset struct {
	Version    string              `json:"version"`
	PeerID     map[string][]string `json:"peer_id"`
	ClientName map[string][]string `json:"client_name"`
	IP         map[string][]string `json:"ip"`
	Port       map[string][]int    `json:"port"`
}

type parsedPeerIdentity struct {
	Version    string
	PeerID     map[string][]*rules.StringRule
	ClientName map[string][]*rules.StringRule
	IP         map[string]*rules.IPList
	Port       map[string]map[int]struct{}
	TotalCount int
}

type Client struct {
	opts           Options
	store          *store.Store
	httpClient     *http.Client
	installationID string
	userAgent      string

	mu              sync.RWMutex
	configSuccess   bool
	configResult    string
	powEndpoint     string
	abilityStatuses map[string]AbilityStatus
	abilityConfigs  map[string]baseAbilityConfig
	ipQuery         *IPQueryClient
	reportHistory   *ReportHistory

	allowList      atomic.Pointer[rules.IPList]
	permissiveList atomic.Pointer[rules.IPList]
	denyList       atomic.Pointer[rules.IPList]
	peerIdentity   atomic.Pointer[parsedPeerIdentity]

	runMu       sync.Mutex
	runCancel   context.CancelFunc
	abilityStop context.CancelFunc
}

func NewClient(ctx context.Context, opts Options, st *store.Store) (*Client, error) {
	if opts.AppVersion == "" {
		opts.AppVersion = "dev"
	}
	instID, err := ensureMetaRandom(ctx, st, "btn.installation_id", 16)
	if err != nil {
		return nil, fmt.Errorf("init installation_id: %w", err)
	}
	ua := fmt.Sprintf("banxunlei/%s (%s/%s) BTN-Protocol/%s BTN-Protocol-Version/%d",
		opts.AppVersion, runtime.GOOS, runtime.GOARCH, ProtocolReadableVersion, ProtocolImplVersion)

	hist := opts.ReportHistory
	if hist == nil {
		hist = NewReportHistory(DefaultReportHistoryCapacity)
	}
	c := &Client{
		opts:            opts,
		store:           st,
		httpClient:      newHTTPClient(opts.ForceIPv4),
		installationID:  instID,
		userAgent:       ua,
		abilityStatuses: make(map[string]AbilityStatus),
		abilityConfigs:  make(map[string]baseAbilityConfig),
		reportHistory:   hist,
	}
	c.allowList.Store(rules.NewEmptyIPList())
	c.permissiveList.Store(rules.NewEmptyIPList())
	c.denyList.Store(rules.NewEmptyIPList())
	if opts.Enabled {
		c.loadCachedRules(ctx)
	}
	return c, nil
}

func ensureMetaRandom(ctx context.Context, st *store.Store, key string, numBytes int) (string, error) {
	if st == nil {
		buf := make([]byte, numBytes)
		_, _ = rand.Read(buf)
		return hex.EncodeToString(buf), nil
	}
	if v, ok, err := st.GetMeta(ctx, key); err != nil {
		return "", err
	} else if ok && strings.TrimSpace(v) != "" {
		return v, nil
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	val := hex.EncodeToString(buf)
	if err := st.SetMeta(ctx, key, val); err != nil {
		return "", err
	}
	return val, nil
}

func (c *Client) CanSubmitBans() bool {
	return c != nil && c.opts.Enabled && c.opts.Submit
}

func (c *Client) CanSubmitSwarm() bool {
	return c != nil && c.opts.Enabled && c.opts.Submit
}

func (c *Client) Start(parent context.Context) {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.runCancel != nil {
		c.runCancel()
	}
	if !c.opts.Enabled {
		c.setConfigState(false, "BTN disabled")
		return
	}
	ctx, cancel := context.WithCancel(parent)
	c.runCancel = cancel
	go c.controlLoop(ctx)
}

func (c *Client) Stop() {
	c.runMu.Lock()
	defer c.runMu.Unlock()
	if c.abilityStop != nil {
		c.abilityStop()
		c.abilityStop = nil
	}
	if c.runCancel != nil {
		c.runCancel()
		c.runCancel = nil
	}
	if c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
}

func newHTTPClient(forceIPv4 bool) *http.Client {
	if !forceIPv4 {
		return &http.Client{Timeout: 60 * time.Second}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		switch network {
		case "tcp", "tcp4", "tcp6":
			network = "tcp4"
		case "udp", "udp4", "udp6":
			network = "udp4"
		}
		return dialer.DialContext(ctx, network, addr)
	}
	return &http.Client{
		Timeout:   60 * time.Second,
		Transport: tr,
	}
}

func (c *Client) controlLoop(ctx context.Context) {
	for {
		retryable := c.configure(ctx)
		if !retryable {
			return
		}
		c.mu.RLock()
		ok := c.configSuccess
		c.mu.RUnlock()
		if ok {
			<-ctx.Done()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(configRetryPeriod):
		}
	}
}

func (c *Client) configure(ctx context.Context) bool {
	if strings.TrimSpace(c.opts.ConfigURL) == "" {
		c.setConfigState(false, "ConfigURL is empty")
		return false
	}
	req, err := c.newRequest(ctx, http.MethodGet, c.opts.ConfigURL, nil)
	if err != nil {
		c.setConfigState(false, fmt.Sprintf("build config request failed: %v", err))
		return true
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.setConfigState(false, fmt.Sprintf("request config failed: %v", err))
		return true
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		c.setConfigState(false, msg)
		log.Printf("[BTN] config failed: %s", msg)
		// BTN-Spec: do not keep retrying on 400 or 403.
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusForbidden {
			return false
		}
		return true
	}

	var cfg configResponse
	if err := json.Unmarshal(body, &cfg); err != nil {
		c.setConfigState(false, fmt.Sprintf("invalid config json: %v", err))
		return true
	}
	if ProtocolImplVersion < cfg.MinProtocolVersion || ProtocolImplVersion > cfg.MaxProtocolVersion {
		msg := fmt.Sprintf("protocol version %d out of server range [%d, %d]", ProtocolImplVersion, cfg.MinProtocolVersion, cfg.MaxProtocolVersion)
		c.setConfigState(false, msg)
		log.Printf("[BTN] %s", msg)
		return false
	}

	c.runMu.Lock()
	if ctx.Err() != nil {
		c.runMu.Unlock()
		return false
	}
	if c.abilityStop != nil {
		c.abilityStop()
	}
	abCtx, abCancel := context.WithCancel(ctx)
	c.abilityStop = abCancel
	c.runMu.Unlock()

	c.mu.Lock()
	if cfg.PoWCaptcha != nil {
		c.powEndpoint = cfg.PoWCaptcha.Endpoint
	} else {
		c.powEndpoint = ""
	}
	c.abilityStatuses = make(map[string]AbilityStatus)
	c.abilityConfigs = make(map[string]baseAbilityConfig)
	c.ipQuery = nil
	c.mu.Unlock()

	c.startAbilities(ctx, abCtx, cfg.Ability)

	statusMsg := "Configured (read-only)"
	if c.opts.Submit {
		statusMsg = "Configured (submit enabled)"
	}
	c.setConfigState(true, statusMsg)
	log.Printf("[BTN] %s, %d abilities negotiated", statusMsg, len(cfg.Ability))
	return true
}

func (c *Client) startAbilities(parent, ctx context.Context, raw map[string]json.RawMessage) {
	parseBase := func(key string) (baseAbilityConfig, bool) {
		b, ok := raw[key]
		if !ok {
			return baseAbilityConfig{}, false
		}
		var ac baseAbilityConfig
		if err := json.Unmarshal(b, &ac); err != nil {
			return baseAbilityConfig{}, false
		}
		if ac.ConfigKey == "" {
			ac.ConfigKey = key
		}
		return ac, true
	}

	if ac, ok := parseBase("ip_allowlist"); ok {
		c.setAbilityStatus(AbilityStatus{Name: "ip_allowlist", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
		go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
			c.syncIPList(ctx, "ip_allowlist", ac, &c.allowList, func(list *rules.IPList) {
				if c.opts.OnAllowListUpdate != nil {
					c.opts.OnAllowListUpdate(list)
				}
			})
		})
	}
	if ac, ok := parseBase("ip_permissivelist"); ok {
		c.setAbilityStatus(AbilityStatus{Name: "ip_permissivelist", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
		go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
			c.syncIPList(ctx, "ip_permissivelist", ac, &c.permissiveList, nil)
		})
	}
	if ac, ok := parseBase("ip_denylist"); ok {
		c.setAbilityStatus(AbilityStatus{Name: "ip_denylist", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
		go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
			c.syncIPList(ctx, "ip_denylist", ac, &c.denyList, nil)
		})
	}

	ruleKey := "rule_peer_identity"
	if _, ok := raw[ruleKey]; !ok {
		ruleKey = "rules"
	}
	if ac, ok := parseBase(ruleKey); ok {
		c.setAbilityStatus(AbilityStatus{Name: "rule_peer_identity", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
		go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
			c.syncPeerIdentity(ctx, ac)
		})
	}

	if ac, ok := parseBase("heartbeat"); ok {
		c.setAbilityStatus(AbilityStatus{Name: "heartbeat", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
		go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
			c.sendHeartbeat(ctx, ac)
		})
	}

	if ac, ok := parseBase("submit_bans"); ok {
		c.setAbilityConfig("submit_bans", ac)
		if c.CanSubmitBans() {
			c.setAbilityStatus(AbilityStatus{Name: "submit_bans", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
			go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
				c.submitBans(ctx, ac)
			})
		}
	}

	if ac, ok := parseBase("submit_swarm"); ok {
		c.setAbilityConfig("submit_swarm", ac)
		if c.CanSubmitSwarm() {
			c.setAbilityStatus(AbilityStatus{Name: "submit_swarm", Enabled: true, LastSuccess: true, LastMessage: "Standby"})
			go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, false, func() {
				c.submitSwarm(ctx, ac)
			})
		}
	}

	if ac, ok := parseBase("reconfigure"); ok {
		c.setAbilityStatus(AbilityStatus{Name: "reconfigure", Enabled: true, LastSuccess: true, LastMessage: "Standby", RuleVersion: ac.Version})
		go c.runScheduled(ctx, ac.Interval, ac.RandomInitialDelay, true, func() {
			c.checkReconfigure(parent, ctx, ac.Version)
		})
	}

	if b, ok := raw["ip_query"]; ok {
		if q, err := newIPQueryClient(c, b); err == nil {
			c.mu.Lock()
			c.ipQuery = q
			c.mu.Unlock()
			c.setAbilityStatus(AbilityStatus{Name: "ip_query", Enabled: true, LastSuccess: true, LastMessage: "Ready"})
		}
	}
}

func (c *Client) runScheduled(ctx context.Context, intervalMs, randomDelayMs int64, addIntervalToInitial bool, fn func()) {
	if intervalMs <= 0 {
		intervalMs = 600_000
	}
	var initialDelay time.Duration
	if randomDelayMs > 0 {
		initialDelay = time.Duration(randv2.Int64N(randomDelayMs)) * time.Millisecond
	}
	if addIntervalToInitial {
		initialDelay += time.Duration(intervalMs) * time.Millisecond
	}
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			fn()
			timer.Reset(time.Duration(intervalMs) * time.Millisecond)
		}
	}
}

func (c *Client) loadCachedRules(ctx context.Context) {
	if c.store == nil {
		return
	}
	loadIP := func(key string, target *atomic.Pointer[rules.IPList]) {
		if body, ok, err := c.store.GetMeta(ctx, "btn."+key+".value"); err == nil && ok && body != "" {
			target.Store(rules.ParseIPList(body))
		}
	}
	loadIP("ip_allowlist", &c.allowList)
	loadIP("ip_permissivelist", &c.permissiveList)
	loadIP("ip_denylist", &c.denyList)

	if body, ok, err := c.store.GetMeta(ctx, "btn.rule_peer_identity.value"); err == nil && ok && body != "" {
		if parsed, err := parsePeerIdentityJSON([]byte(body)); err == nil {
			c.peerIdentity.Store(parsed)
		}
	}
}

func (c *Client) syncIPList(ctx context.Context, name string, ac baseAbilityConfig, target *atomic.Pointer[rules.IPList], onUpdate func(*rules.IPList)) {
	rev := "initial"
	if c.store != nil {
		if v, ok, err := c.store.GetMeta(ctx, "btn."+name+".version"); err == nil && ok && v != "" {
			rev = v
		}
	}
	u, err := appendQuery(ac.Endpoint, map[string]string{"rev": rev})
	if err != nil {
		c.setAbilityStatus(AbilityStatus{Name: name, Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
		return
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := c.newRequest(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			break
		}
		if ac.PoWCaptcha {
			if err := c.attachPoW(ctx, req, ac.ConfigKey); err != nil {
				lastErr = err
				continue
			}
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			c.setAbilityStatus(AbilityStatus{
				Name: name, Enabled: true, LastSuccess: true,
				LastMessage:  "Up to date (204)",
				LastUpdateAt: time.Now().UnixMilli(),
				RuleVersion:  rev,
				RuleCount:    target.Load().Size(),
			})
			return
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
			continue
		}
		parsed := rules.ParseIPList(string(body))
		target.Store(parsed)
		newVer := resp.Header.Get("X-BTN-ContentVersion")
		if newVer == "" {
			newVer = "unknown"
		}
		if c.store != nil {
			_ = c.store.SetMeta(ctx, "btn."+name+".version", newVer)
			_ = c.store.SetMeta(ctx, "btn."+name+".value", string(body))
		}
		if onUpdate != nil {
			onUpdate(parsed)
		}
		c.setAbilityStatus(AbilityStatus{
			Name: name, Enabled: true, LastSuccess: true,
			LastMessage:  fmt.Sprintf("Loaded %d rules", parsed.Size()),
			LastUpdateAt: time.Now().UnixMilli(),
			RuleVersion:  newVer,
			RuleCount:    parsed.Size(),
		})
		return
	}
	if lastErr != nil {
		c.setAbilityStatus(AbilityStatus{Name: name, Enabled: true, LastSuccess: false, LastMessage: lastErr.Error(), LastUpdateAt: time.Now().UnixMilli()})
	}
}

func (c *Client) syncPeerIdentity(ctx context.Context, ac baseAbilityConfig) {
	rev := "initial"
	if cur := c.peerIdentity.Load(); cur != nil && cur.Version != "" {
		rev = cur.Version
	} else if c.store != nil {
		if v, ok, err := c.store.GetMeta(ctx, "btn.rule_peer_identity.version"); err == nil && ok && v != "" {
			rev = v
		}
	}
	u, err := appendQuery(ac.Endpoint, map[string]string{"rev": rev})
	if err != nil {
		c.setAbilityStatus(AbilityStatus{Name: "rule_peer_identity", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
		return
	}

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		req, err := c.newRequest(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			break
		}
		if ac.PoWCaptcha {
			if err := c.attachPoW(ctx, req, ac.ConfigKey); err != nil {
				lastErr = err
				continue
			}
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			cnt := 0
			if cur := c.peerIdentity.Load(); cur != nil {
				cnt = cur.TotalCount
			}
			c.setAbilityStatus(AbilityStatus{
				Name: "rule_peer_identity", Enabled: true, LastSuccess: true,
				LastMessage:  "Up to date (204)",
				LastUpdateAt: time.Now().UnixMilli(),
				RuleVersion:  rev,
				RuleCount:    cnt,
			})
			return
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
			continue
		}
		parsed, err := parsePeerIdentityJSON(body)
		if err != nil {
			lastErr = err
			continue
		}
		c.peerIdentity.Store(parsed)
		if c.store != nil {
			_ = c.store.SetMeta(ctx, "btn.rule_peer_identity.version", parsed.Version)
			_ = c.store.SetMeta(ctx, "btn.rule_peer_identity.value", string(body))
		}
		c.setAbilityStatus(AbilityStatus{
			Name: "rule_peer_identity", Enabled: true, LastSuccess: true,
			LastMessage:  fmt.Sprintf("Loaded %d rules", parsed.TotalCount),
			LastUpdateAt: time.Now().UnixMilli(),
			RuleVersion:  parsed.Version,
			RuleCount:    parsed.TotalCount,
		})
		return
	}
	if lastErr != nil {
		c.setAbilityStatus(AbilityStatus{Name: "rule_peer_identity", Enabled: true, LastSuccess: false, LastMessage: lastErr.Error(), LastUpdateAt: time.Now().UnixMilli()})
	}
}

func parsePeerIdentityJSON(data []byte) (*parsedPeerIdentity, error) {
	var raw peerIdentityRuleset
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := &parsedPeerIdentity{
		Version:    raw.Version,
		PeerID:     make(map[string][]*rules.StringRule, len(raw.PeerID)),
		ClientName: make(map[string][]*rules.StringRule, len(raw.ClientName)),
		IP:         make(map[string]*rules.IPList, len(raw.IP)),
		Port:       make(map[string]map[int]struct{}, len(raw.Port)),
	}
	for name, list := range raw.PeerID {
		parsed := rules.ParseStringRules(list)
		if len(parsed) > 0 {
			out.PeerID[name] = parsed
			out.TotalCount += len(parsed)
		}
	}
	for name, list := range raw.ClientName {
		parsed := rules.ParseStringRules(list)
		if len(parsed) > 0 {
			out.ClientName[name] = parsed
			out.TotalCount += len(parsed)
		}
	}
	for name, list := range raw.IP {
		ipList := rules.ParseIPList(strings.Join(list, "\n"))
		if ipList.Size() > 0 {
			out.IP[name] = ipList
			out.TotalCount += ipList.Size()
		}
	}
	for name, ports := range raw.Port {
		if len(ports) == 0 {
			continue
		}
		m := make(map[int]struct{}, len(ports))
		for _, p := range ports {
			m[p] = struct{}{}
		}
		out.Port[name] = m
		out.TotalCount += len(m)
	}
	return out, nil
}

func (c *Client) sendHeartbeat(ctx context.Context, ac baseAbilityConfig) {
	payload, _ := json.Marshal(map[string]string{"ifaddr": "default"})
	req, err := c.newRequest(ctx, http.MethodPost, ac.Endpoint, bytes.NewReader(payload))
	if err != nil {
		c.setAbilityStatus(AbilityStatus{Name: "heartbeat", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
		return
	}
	if ac.PoWCaptcha {
		if err := c.attachPoW(ctx, req, ac.ConfigKey); err != nil {
			c.setAbilityStatus(AbilityStatus{Name: "heartbeat", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
			return
		}
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.setAbilityStatus(AbilityStatus{Name: "heartbeat", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		c.setAbilityStatus(AbilityStatus{
			Name: "heartbeat", Enabled: true, LastSuccess: false,
			LastMessage:  fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))),
			LastUpdateAt: time.Now().UnixMilli(),
		})
		return
	}
	var hbResp struct {
		ExternalIP string `json:"external_ip"`
	}
	_ = json.Unmarshal(body, &hbResp)
	msg := "OK"
	if hbResp.ExternalIP != "" {
		msg = "External IP: " + hbResp.ExternalIP
	}
	c.setAbilityStatus(AbilityStatus{
		Name: "heartbeat", Enabled: true, LastSuccess: true,
		LastMessage:  msg,
		LastUpdateAt: time.Now().UnixMilli(),
		ExternalIP:   hbResp.ExternalIP,
	})
}

type btnBanDTO struct {
	BanAt              int64   `json:"ban_at"`
	PeerIP             string  `json:"peer_ip"`
	PeerPort           int     `json:"peer_port"`
	PeerID             string  `json:"peer_id"`
	PeerClientName     string  `json:"peer_client_name"`
	PeerProgress       float64 `json:"peer_progress"`
	PeerFlag           string  `json:"peer_flag"`
	TorrentIdentifier  string  `json:"torrent_identifier"`
	TorrentIsPrivate   bool    `json:"torrent_is_private"`
	TorrentSize        int64   `json:"torrent_size"`
	FromPeerTraffic    int64   `json:"from_peer_traffic"`
	ToPeerTraffic      int64   `json:"to_peer_traffic"`
	DownloaderProgress float64 `json:"downloader_progress"`
	Module             string  `json:"module"`
	Rule               string  `json:"rule"`
	Description        string  `json:"description"`
	StructuredData     string  `json:"structured_data"`
	DownloaderType     string  `json:"downloader_type"`
}

// btnModuleName maps local banxunlei module identifiers to PeerBanHelper Java class names
// so Sparkle3's downstream analysis and IP statistics whitelists recognize them.
func btnModuleName(local string) string {
	switch local {
	case "banxunlei.peer-id-blacklist":
		return "com.ghostchu.peerbanhelper.module.impl.rule.PeerIdBlacklist"
	case "banxunlei.client-name-blacklist":
		return "com.ghostchu.peerbanhelper.module.impl.rule.ClientNameBlacklist"
	case "banxunlei.builtin-script":
		return "com.ghostchu.peerbanhelper.module.impl.rule.ExpressionRule"
	case "banxunlei.progress-cheat-blocker":
		return "com.ghostchu.peerbanhelper.module.impl.rule.ProgressCheatBlocker"
	case "banxunlei.btn-peer-identity", "banxunlei.btn-ip-denylist":
		return "com.ghostchu.peerbanhelper.module.impl.rule.BtnNetworkOnline"
	case "banxunlei.external-ip-list":
		return "com.ghostchu.peerbanhelper.module.impl.rule.IPBlackRuleList"
	case "banxunlei.auto-range-ban":
		return "com.ghostchu.peerbanhelper.module.impl.rule.AutoRangeBan"
	case "banxunlei.anti-vampire":
		return "com.ghostchu.peerbanhelper.module.impl.rule.AntiVampire"
	case "banxunlei.multi-dialing-blocker":
		return "com.ghostchu.peerbanhelper.module.impl.rule.MultiDialingBlocker"
	case "banxunlei.idle-connection-dos-protection":
		return "com.ghostchu.peerbanhelper.module.impl.rule.IdleConnectionDosProtection"
	default:
		return local
	}
}

func (c *Client) submitBans(ctx context.Context, ac baseAbilityConfig) {
	if c.store == nil {
		return
	}
	cursor := int64(0)
	if v, ok, err := c.store.GetMeta(ctx, "btn.submit_bans.cursor"); err == nil && ok {
		if parsed, err := strconv.ParseInt(v, 10, 64); err == nil {
			cursor = parsed
		}
	}

	totalSent := 0
	for {
		records, err := c.store.ReportableBans(ctx, cursor, 100)
		if err != nil {
			nowMs := time.Now().UnixMilli()
			c.reportHistory.Add(ReportRecord{
				Time:    nowMs,
				Type:    "submit_bans",
				Success: false,
				Count:   0,
				Message: err.Error(),
				Cursor:  cursor,
			})
			c.setAbilityStatus(AbilityStatus{Name: "submit_bans", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: nowMs})
			return
		}
		if len(records) == 0 {
			break
		}
		bans := make([]btnBanDTO, 0, len(records))
		items := make([]ReportItemSummary, 0, min(len(records), maxReportItemsPerRecord))
		for _, r := range records {
			mod := btnModuleName(r.Module)
			bans = append(bans, btnBanDTO{
				BanAt:              r.BanAt,
				PeerIP:             r.PeerIP,
				PeerPort:           r.PeerPort,
				PeerID:             r.PeerID,
				PeerClientName:     r.PeerClientName,
				PeerProgress:       r.PeerProgress,
				PeerFlag:           r.PeerFlag,
				TorrentIdentifier:  r.TorrentIdentifier,
				TorrentIsPrivate:   r.TorrentIsPrivate,
				TorrentSize:        r.TorrentSize,
				FromPeerTraffic:    r.FromPeerTraffic,
				ToPeerTraffic:      r.ToPeerTraffic,
				DownloaderProgress: r.DownloaderProgress,
				Module:             mod,
				Rule:               r.Rule,
				Description:        r.Description,
				StructuredData:     r.StructuredData,
				DownloaderType:     "qBittorrent",
			})
			if len(items) < maxReportItemsPerRecord {
				items = append(items, ReportItemSummary{
					PeerIP:           r.PeerIP,
					PeerPort:         r.PeerPort,
					PeerClientName:   r.PeerClientName,
					PeerID:           r.PeerID,
					Module:           mod,
					Rule:             r.Rule,
					TorrentIsPrivate: r.TorrentIsPrivate,
					PeerProgress:     r.PeerProgress,
					ToPeerTraffic:    r.ToPeerTraffic,
					FromPeerTraffic:  r.FromPeerTraffic,
				})
			}
		}
		batchStart := time.Now()
		if err := c.postGzipJSON(ctx, ac, map[string]any{"bans": bans}); err != nil {
			// BTN-Spec: do not advance cursor on failure; retry on next window.
			nowMs := time.Now().UnixMilli()
			c.reportHistory.Add(ReportRecord{
				Time:       nowMs,
				Type:       "submit_bans",
				Success:    false,
				Count:      len(bans),
				DurationMs: time.Since(batchStart).Milliseconds(),
				Message:    err.Error(),
				Cursor:     cursor,
				Items:      items,
			})
			c.setAbilityStatus(AbilityStatus{Name: "submit_bans", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: nowMs})
			return
		}
		cursor = records[len(records)-1].ID
		_ = c.store.SetMeta(ctx, "btn.submit_bans.cursor", strconv.FormatInt(cursor, 10))
		totalSent += len(records)
		c.reportHistory.Add(ReportRecord{
			Time:       time.Now().UnixMilli(),
			Type:       "submit_bans",
			Success:    true,
			Count:      len(bans),
			DurationMs: time.Since(batchStart).Milliseconds(),
			Message:    fmt.Sprintf("Reported %d bans (cursor %d)", len(bans), cursor),
			Cursor:     cursor,
			Items:      items,
		})
		if len(records) < 100 {
			break
		}
	}
	msg := fmt.Sprintf("Reported %d bans (cursor %d)", totalSent, cursor)
	if totalSent == 0 {
		msg = fmt.Sprintf("Up to date (cursor %d)", cursor)
	}
	c.setAbilityStatus(AbilityStatus{
		Name: "submit_bans", Enabled: true, LastSuccess: true,
		LastMessage:  msg,
		LastUpdateAt: time.Now().UnixMilli(),
	})
}

type btnSwarmDTO struct {
	TorrentIdentifier     string  `json:"torrent_identifier"`
	TorrentIsPrivate      bool    `json:"torrent_is_private"`
	TorrentSize           int64   `json:"torrent_size"`
	Downloader            string  `json:"downloader"`
	DownloaderProgress    float64 `json:"downloader_progress"`
	PeerIP                string  `json:"peer_ip"`
	PeerPort              int     `json:"peer_port"`
	PeerID                string  `json:"peer_id"`
	PeerClientName        string  `json:"peer_client_name"`
	PeerProgress          float64 `json:"peer_progress"`
	ToPeerTraffic         int64   `json:"to_peer_traffic"`
	ToPeerTrafficOffset   int64   `json:"to_peer_traffic_offset"`
	FromPeerTraffic       int64   `json:"from_peer_traffic"`
	FromPeerTrafficOffset int64   `json:"from_peer_traffic_offset"`
	FirstTimeSeen         int64   `json:"first_time_seen"`
	LastTimeSeen          int64   `json:"last_time_seen"`
	PeerLastFlags         string  `json:"peer_last_flags"`
}

func (c *Client) submitSwarm(ctx context.Context, ac baseAbilityConfig) {
	if c.store == nil {
		return
	}
	const batchSize = 1000
	totalSent := 0
	for {
		records, err := c.store.PendingSwarms(ctx, batchSize)
		if err != nil {
			nowMs := time.Now().UnixMilli()
			c.reportHistory.Add(ReportRecord{
				Time:    nowMs,
				Type:    "submit_swarm",
				Success: false,
				Count:   0,
				Message: err.Error(),
			})
			c.setAbilityStatus(AbilityStatus{Name: "submit_swarm", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: nowMs})
			return
		}
		if len(records) == 0 {
			break
		}
		swarms := make([]btnSwarmDTO, 0, len(records))
		items := make([]ReportItemSummary, 0, min(len(records), maxReportItemsPerRecord))
		acks := make([]store.SwarmAck, 0, len(records))
		for _, r := range records {
			acks = append(acks, store.SwarmAck{
				ID:                    r.ID,
				ToPeerTrafficOffset:   r.ToPeerTrafficOffset,
				FromPeerTrafficOffset: r.FromPeerTrafficOffset,
				LastTimeSeen:          r.LastTimeSeen,
			})
			if strings.TrimSpace(r.PeerIP) == "" {
				continue
			}
			dl := r.Downloader
			if dl == "" {
				dl = "qBittorrent"
			}
			swarms = append(swarms, btnSwarmDTO{
				TorrentIdentifier:     r.TorrentIdentifier,
				TorrentIsPrivate:      r.TorrentIsPrivate,
				TorrentSize:           r.TorrentSize,
				Downloader:            dl,
				DownloaderProgress:    r.DownloaderProgress,
				PeerIP:                r.PeerIP,
				PeerPort:              r.PeerPort,
				PeerID:                r.PeerID,
				PeerClientName:        r.PeerClientName,
				PeerProgress:          r.PeerProgress,
				ToPeerTraffic:         r.ToPeerTraffic,
				ToPeerTrafficOffset:   r.ToPeerTrafficOffset,
				FromPeerTraffic:       r.FromPeerTraffic,
				FromPeerTrafficOffset: r.FromPeerTrafficOffset,
				FirstTimeSeen:         r.FirstTimeSeen,
				LastTimeSeen:          r.LastTimeSeen,
				PeerLastFlags:         r.PeerLastFlags,
			})
			if len(items) < maxReportItemsPerRecord {
				items = append(items, ReportItemSummary{
					PeerIP:           r.PeerIP,
					PeerPort:         r.PeerPort,
					PeerClientName:   r.PeerClientName,
					PeerID:           r.PeerID,
					TorrentIsPrivate: r.TorrentIsPrivate,
					PeerProgress:     r.PeerProgress,
					ToPeerTraffic:    r.ToPeerTrafficOffset,
					FromPeerTraffic:  r.FromPeerTrafficOffset,
				})
			}
		}
		if len(swarms) > 0 {
			batchStart := time.Now()
			if err := c.postGzipJSON(ctx, ac, map[string]any{"swarms": swarms}); err != nil {
				nowMs := time.Now().UnixMilli()
				c.reportHistory.Add(ReportRecord{
					Time:       nowMs,
					Type:       "submit_swarm",
					Success:    false,
					Count:      len(swarms),
					DurationMs: time.Since(batchStart).Milliseconds(),
					Message:    err.Error(),
					Items:      items,
				})
				c.setAbilityStatus(AbilityStatus{Name: "submit_swarm", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: nowMs})
				return
			}
			totalSent += len(swarms)
			c.reportHistory.Add(ReportRecord{
				Time:       time.Now().UnixMilli(),
				Type:       "submit_swarm",
				Success:    true,
				Count:      len(swarms),
				DurationMs: time.Since(batchStart).Milliseconds(),
				Message:    fmt.Sprintf("Reported %d swarm peers", len(swarms)),
				Items:      items,
			})
		}
		if err := c.store.MarkSwarmsReported(ctx, acks); err != nil {
			c.setAbilityStatus(AbilityStatus{Name: "submit_swarm", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
			return
		}
		if len(records) < batchSize {
			break
		}
	}
	msg := fmt.Sprintf("Reported %d swarm peers", totalSent)
	if totalSent == 0 {
		msg = "Up to date"
	}
	c.setAbilityStatus(AbilityStatus{
		Name: "submit_swarm", Enabled: true, LastSuccess: true,
		LastMessage:  msg,
		LastUpdateAt: time.Now().UnixMilli(),
	})
}

func (c *Client) postGzipJSON(ctx context.Context, ac baseAbilityConfig, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	req, err := c.newRequest(ctx, http.MethodPost, ac.Endpoint, bytes.NewReader(buf.Bytes()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Encoding", "gzip")
	if ac.PoWCaptcha {
		if err := c.attachPoW(ctx, req, ac.ConfigKey); err != nil {
			return err
		}
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *Client) checkReconfigure(parent, ctx context.Context, currentVersion string) {
	req, err := c.newRequest(ctx, http.MethodGet, c.opts.ConfigURL, nil)
	if err != nil {
		return
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.setAbilityStatus(AbilityStatus{Name: "reconfigure", Enabled: true, LastSuccess: false, LastMessage: err.Error(), LastUpdateAt: time.Now().UnixMilli()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	var cfg configResponse
	if err := json.Unmarshal(body, &cfg); err != nil {
		return
	}
	raw, ok := cfg.Ability["reconfigure"]
	if !ok {
		return
	}
	var rc baseAbilityConfig
	if err := json.Unmarshal(raw, &rc); err != nil {
		return
	}
	c.setAbilityStatus(AbilityStatus{Name: "reconfigure", Enabled: true, LastSuccess: true, LastMessage: "Checked", LastUpdateAt: time.Now().UnixMilli(), RuleVersion: rc.Version})
	if rc.Version != "" && rc.Version != currentVersion {
		log.Printf("[BTN] reconfigure version changed %s -> %s, reloading", currentVersion, rc.Version)
		c.configure(parent)
	}
}

func (c *Client) attachPoW(ctx context.Context, req *http.Request, configKey string) error {
	c.mu.RLock()
	endpoint := c.powEndpoint
	c.mu.RUnlock()
	if endpoint == "" {
		return nil
	}
	u, err := appendQuery(endpoint, map[string]string{"type": configKey})
	if err != nil {
		return err
	}
	powReq, err := c.newRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(powReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("PoW session HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var session struct {
		ID              string `json:"id"`
		ChallengeBase64 string `json:"challengeBase64"`
		DifficultyBits  int    `json:"difficultyBits"`
		Algorithm       string `json:"algorithm"`
	}
	if err := json.Unmarshal(body, &session); err != nil {
		return err
	}
	challenge, err := base64.StdEncoding.DecodeString(session.ChallengeBase64)
	if err != nil {
		return err
	}
	solution, err := SolvePoW(ctx, challenge, session.DifficultyBits, session.Algorithm)
	if err != nil {
		return err
	}
	req.Header.Set("X-BTN-PowID", session.ID)
	req.Header.Set("X-BTN-PowSolution", base64.StdEncoding.EncodeToString(solution))
	return nil
}

func (c *Client) newRequest(ctx context.Context, method, targetURL string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(c.opts.AppID) != "" && strings.TrimSpace(c.opts.AppSecret) != "" {
		req.Header.Set("X-BTN-AppID", c.opts.AppID)
		req.Header.Set("X-BTN-AppSecret", c.opts.AppSecret)
		req.Header.Set("Authentication", "Bearer "+c.opts.AppID+"@"+c.opts.AppSecret)
	} else {
		req.Header.Set("X-BTN-InstallationID", c.installationID)
	}
	return req, nil
}

func (c *Client) MatchAllow(ip string) (string, bool) {
	return c.allowList.Load().Match(ip)
}

func (c *Client) MatchPermissive(ip string) (string, bool) {
	return c.permissiveList.Load().Match(ip)
}

func (c *Client) MatchDeny(ip string) (string, bool) {
	return c.denyList.Load().Match(ip)
}

func (c *Client) MatchPeerIdentity(peerID, clientName, ip string, port int) (ruleName, desc string, hit bool) {
	pi := c.peerIdentity.Load()
	if pi == nil {
		return "", "", false
	}
	for name, list := range pi.PeerID {
		if act, r := rules.MatchRuleList(list, peerID); act == rules.ActionBan {
			return name, "BTN peer_id rule: " + r.Content, true
		}
	}
	for name, list := range pi.ClientName {
		if act, r := rules.MatchRuleList(list, clientName); act == rules.ActionBan {
			return name, "BTN client_name rule: " + r.Content, true
		}
	}
	for name, ipList := range pi.IP {
		if _, ok := ipList.Match(ip); ok {
			return name, "BTN rule_peer_identity IP: " + name, true
		}
	}
	for name, ports := range pi.Port {
		if _, ok := ports[port]; ok {
			return name, fmt.Sprintf("BTN port rule: %d", port), true
		}
	}
	return "", "", false
}

func (c *Client) InstallationID() string {
	return c.installationID
}

func (c *Client) IPQuery() *IPQueryClient {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ipQuery
}

func (c *Client) Status() NetworkStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	list := make([]AbilityStatus, 0, len(c.abilityStatuses))
	for _, st := range c.abilityStatuses {
		list = append(list, st)
	}
	iframe := ""
	if c.ipQuery != nil {
		iframe = c.ipQuery.IframeEndpoint
	}
	return NetworkStatus{
		Enabled:        c.opts.Enabled,
		ConfigSuccess:  c.configSuccess,
		ConfigURL:      c.opts.ConfigURL,
		ConfigResult:   c.configResult,
		InstallationID: c.installationID,
		Submit:         c.opts.Submit,
		ForceIPv4:      c.opts.ForceIPv4,
		Abilities:      list,
		IframeEndpoint: iframe,
	}
}

func (c *Client) setConfigState(ok bool, msg string) {
	c.mu.Lock()
	c.configSuccess = ok
	c.configResult = msg
	c.mu.Unlock()
}

func (c *Client) setAbilityStatus(st AbilityStatus) {
	c.mu.Lock()
	c.abilityStatuses[st.Name] = st
	c.mu.Unlock()
}

func (c *Client) setAbilityConfig(name string, ac baseAbilityConfig) {
	c.mu.Lock()
	c.abilityConfigs[name] = ac
	c.mu.Unlock()
}

func appendQuery(rawURL string, params map[string]string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ErrUpstream is returned when BTN upstream responds with a non-2xx HTTP status.
type ErrUpstream struct {
	Status  int
	Message string
}

func (e *ErrUpstream) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("BTN upstream HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("BTN upstream HTTP %d", e.Status)
}

func IsUpstreamError(err error) (*ErrUpstream, bool) {
	var ue *ErrUpstream
	if errors.As(err, &ue) {
		return ue, true
	}
	return nil, false
}

func (c *Client) RuleCounts() (deny, allow, permissive, peerIdentity int) {
	if c == nil {
		return 0, 0, 0, 0
	}
	if l := c.denyList.Load(); l != nil {
		deny = l.Size()
	}
	if l := c.allowList.Load(); l != nil {
		allow = l.Size()
	}
	if l := c.permissiveList.Load(); l != nil {
		permissive = l.Size()
	}
	if pi := c.peerIdentity.Load(); pi != nil {
		peerIdentity = pi.TotalCount
	}
	return deny, allow, permissive, peerIdentity
}

type PeerIdentityRuleItem struct {
	Category string `json:"category"` // peer_id | client_name | ip | port
	Name     string `json:"name"`
	Method   string `json:"method,omitempty"`
	Content  string `json:"content"`
	Raw      string `json:"raw,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

type CloudRulesPage struct {
	Enabled      bool                   `json:"enabled"`
	Category     string                 `json:"category"`
	Version      string                 `json:"version,omitempty"`
	LastUpdateAt int64                  `json:"last_update_at,omitempty"`
	Counts       map[string]int         `json:"counts"`
	Total        int                    `json:"total"`
	Page         int                    `json:"page"`
	PageSize     int                    `json:"pageSize"`
	IPItems      []rules.IPRuleEntry    `json:"ip_items,omitempty"`
	RuleItems    []PeerIdentityRuleItem `json:"rule_items,omitempty"`
}

func (c *Client) QueryCloudRules(category, query string, page, pageSize int) CloudRulesPage {
	cat := strings.ToLower(strings.TrimSpace(category))
	switch cat {
	case "deny", "allow", "permissive", "peer_identity":
	default:
		cat = "deny"
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	res := CloudRulesPage{
		Category: cat,
		Counts: map[string]int{
			"deny":          0,
			"allow":         0,
			"permissive":    0,
			"peer_identity": 0,
		},
		Page:     page,
		PageSize: pageSize,
	}
	if c == nil || !c.opts.Enabled {
		if cat == "peer_identity" {
			res.RuleItems = []PeerIdentityRuleItem{}
		} else {
			res.IPItems = []rules.IPRuleEntry{}
		}
		return res
	}
	res.Enabled = true

	deny, allow, permissive, peerID := c.RuleCounts()
	res.Counts["deny"] = deny
	res.Counts["allow"] = allow
	res.Counts["permissive"] = permissive
	res.Counts["peer_identity"] = peerID

	abilityKey := map[string]string{
		"deny":          "ip_denylist",
		"allow":         "ip_allowlist",
		"permissive":    "ip_permissivelist",
		"peer_identity": "rule_peer_identity",
	}[cat]
	c.mu.RLock()
	if st, ok := c.abilityStatuses[abilityKey]; ok {
		res.Version = st.RuleVersion
		res.LastUpdateAt = st.LastUpdateAt
	}
	c.mu.RUnlock()

	q := strings.ToLower(strings.TrimSpace(query))

	if cat == "peer_identity" {
		items := flattenPeerIdentity(c.peerIdentity.Load())
		if pi := c.peerIdentity.Load(); pi != nil && res.Version == "" {
			res.Version = pi.Version
		}
		if q != "" {
			filtered := make([]PeerIdentityRuleItem, 0, len(items))
			for _, it := range items {
				if strings.Contains(strings.ToLower(it.Category), q) ||
					strings.Contains(strings.ToLower(it.Name), q) ||
					strings.Contains(strings.ToLower(it.Method), q) ||
					strings.Contains(strings.ToLower(it.Content), q) ||
					strings.Contains(strings.ToLower(it.Raw), q) ||
					strings.Contains(strings.ToLower(it.Comment), q) {
					filtered = append(filtered, it)
				}
			}
			items = filtered
		}
		res.Total = len(items)
		start := (page - 1) * pageSize
		if start > len(items) {
			start = len(items)
		}
		end := start + pageSize
		if end > len(items) {
			end = len(items)
		}
		res.RuleItems = append([]PeerIdentityRuleItem{}, items[start:end]...)
		return res
	}

	var ipList *rules.IPList
	switch cat {
	case "deny":
		ipList = c.denyList.Load()
	case "allow":
		ipList = c.allowList.Load()
	case "permissive":
		ipList = c.permissiveList.Load()
	}
	entries := ipList.Entries()
	if q != "" && len(entries) > 0 {
		filtered := make([]rules.IPRuleEntry, 0, len(entries))
		for _, e := range entries {
			if strings.Contains(strings.ToLower(e.CIDR), q) ||
				strings.Contains(strings.ToLower(e.Comment), q) {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	res.Total = len(entries)
	start := (page - 1) * pageSize
	if start > len(entries) {
		start = len(entries)
	}
	end := start + pageSize
	if end > len(entries) {
		end = len(entries)
	}
	res.IPItems = append([]rules.IPRuleEntry{}, entries[start:end]...)
	return res
}

func flattenPeerIdentity(pi *parsedPeerIdentity) []PeerIdentityRuleItem {
	if pi == nil {
		return nil
	}
	out := make([]PeerIdentityRuleItem, 0, pi.TotalCount)

	appendStringRules := func(category string, m map[string][]*rules.StringRule) {
		names := make([]string, 0, len(m))
		for name := range m {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			for _, r := range m[name] {
				content := r.Content
				if r.Method == "LENGTH" {
					var parts []string
					if r.Min != nil {
						parts = append(parts, fmt.Sprintf("min=%d", *r.Min))
					}
					if r.Max != nil {
						parts = append(parts, fmt.Sprintf("max=%d", *r.Max))
					}
					if len(parts) > 0 {
						content = strings.Join(parts, ", ")
					}
				}
				if content == "" {
					content = r.Raw
				}
				out = append(out, PeerIdentityRuleItem{
					Category: category,
					Name:     name,
					Method:   r.Method,
					Content:  content,
					Raw:      r.Raw,
				})
			}
		}
	}

	appendStringRules("peer_id", pi.PeerID)
	appendStringRules("client_name", pi.ClientName)

	ipNames := make([]string, 0, len(pi.IP))
	for name := range pi.IP {
		ipNames = append(ipNames, name)
	}
	sort.Strings(ipNames)
	for _, name := range ipNames {
		for _, e := range pi.IP[name].Entries() {
			out = append(out, PeerIdentityRuleItem{
				Category: "ip",
				Name:     name,
				Method:   "CIDR",
				Content:  e.CIDR,
				Comment:  e.Comment,
			})
		}
	}

	portNames := make([]string, 0, len(pi.Port))
	for name := range pi.Port {
		portNames = append(portNames, name)
	}
	sort.Strings(portNames)
	for _, name := range portNames {
		ports := make([]int, 0, len(pi.Port[name]))
		for p := range pi.Port[name] {
			ports = append(ports, p)
		}
		sort.Ints(ports)
		for _, p := range ports {
			out = append(out, PeerIdentityRuleItem{
				Category: "port",
				Name:     name,
				Method:   "PORT",
				Content:  strconv.Itoa(p),
			})
		}
	}

	return out
}
