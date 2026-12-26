package btn

import (
	"context"
	"strconv"
	"strings"
	"sync"
)

const (
	DefaultReportHistoryCapacity = 200
	maxReportItemsPerRecord      = 50
)

type ReportItemSummary struct {
	PeerIP           string  `json:"peer_ip"`
	PeerPort         int     `json:"peer_port"`
	PeerClientName   string  `json:"peer_client_name,omitempty"`
	PeerID           string  `json:"peer_id,omitempty"`
	Module           string  `json:"module,omitempty"`
	Rule             string  `json:"rule,omitempty"`
	TorrentIsPrivate bool    `json:"torrent_is_private"`
	PeerProgress     float64 `json:"peer_progress"`
	ToPeerTraffic    int64   `json:"to_peer_traffic"`
	FromPeerTraffic  int64   `json:"from_peer_traffic"`
}

type ReportRecord struct {
	ID         int64               `json:"id"`
	Time       int64               `json:"time"`
	Type       string              `json:"type"` // "submit_bans" | "submit_swarm"
	Success    bool                `json:"success"`
	Count      int                 `json:"count"`
	DurationMs int64               `json:"duration_ms"`
	Message    string              `json:"message"`
	Cursor     int64               `json:"cursor,omitempty"`
	Items      []ReportItemSummary `json:"items,omitempty"`
}

type ReportChannelStatus struct {
	Configured      bool   `json:"configured"`
	Negotiated      bool   `json:"negotiated"`
	Active          bool   `json:"active"`
	IntervalMs      int64  `json:"interval_ms"`
	PoWCaptcha      bool   `json:"pow_captcha"`
	PendingCount    int64  `json:"pending_count"`
	Cursor          int64  `json:"cursor,omitempty"`
	LastSuccess     bool   `json:"last_success"`
	LastMessage     string `json:"last_message"`
	LastUpdateAt    int64  `json:"last_update_at"`
	SessionSent     int64  `json:"session_sent"`
	SessionBatches  int64  `json:"session_batches"`
	SessionFailures int64  `json:"session_failures"`
}

type ReportStatus struct {
	BTNEnabled         bool                `json:"btn_enabled"`
	ConfigSuccess      bool                `json:"config_success"`
	ConfigResult       string              `json:"config_result"`
	SubmitBansEnabled  bool                `json:"submit_bans_enabled"`
	SubmitSwarmEnabled bool                `json:"submit_swarm_enabled"`
	SubmitPrivate      bool                `json:"submit_private"`
	Authenticated      bool                `json:"authenticated"`
	Bans               ReportChannelStatus `json:"bans"`
	Swarm              ReportChannelStatus `json:"swarm"`
	Capacity           int                 `json:"capacity"`
	TotalStored        int                 `json:"total_stored"`
	Records            []ReportRecord      `json:"records"`
}

type channelStats struct {
	sent     int64
	batches  int64
	failures int64
}

// ReportHistory stores recent BTN report attempts in an in-memory ring buffer.
type ReportHistory struct {
	mu       sync.RWMutex
	buf      []ReportRecord
	head     int
	count    int
	capacity int
	nextID   int64
	stats    map[string]*channelStats
}

func NewReportHistory(capacity int) *ReportHistory {
	if capacity <= 0 {
		capacity = DefaultReportHistoryCapacity
	}
	return &ReportHistory{
		buf:      make([]ReportRecord, capacity),
		capacity: capacity,
		stats:    make(map[string]*channelStats),
	}
}

func (h *ReportHistory) Add(rec ReportRecord) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	h.nextID++
	rec.ID = h.nextID
	if len(rec.Items) > maxReportItemsPerRecord {
		rec.Items = append([]ReportItemSummary(nil), rec.Items[:maxReportItemsPerRecord]...)
	} else if len(rec.Items) > 0 {
		rec.Items = append([]ReportItemSummary(nil), rec.Items...)
	}

	st := h.stats[rec.Type]
	if st == nil {
		st = &channelStats{}
		h.stats[rec.Type] = st
	}
	st.batches++
	if rec.Success {
		st.sent += int64(rec.Count)
	} else {
		st.failures++
	}

	if h.count < h.capacity {
		idx := (h.head + h.count) % h.capacity
		h.buf[idx] = rec
		h.count++
	} else {
		h.buf[h.head] = rec
		h.head = (h.head + 1) % h.capacity
	}
}

func (h *ReportHistory) Capacity() int {
	if h == nil {
		return 0
	}
	return h.capacity
}

func (h *ReportHistory) Len() int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.count
}

func (h *ReportHistory) Stats(reportType string) (sent, batches, failures int64) {
	if h == nil {
		return 0, 0, 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if st := h.stats[reportType]; st != nil {
		return st.sent, st.batches, st.failures
	}
	return 0, 0, 0
}

// List returns stored report records ordered newest-first, optionally filtered by report type.
func (h *ReportHistory) List(filterType string) []ReportRecord {
	if h == nil {
		return []ReportRecord{}
	}
	ft := strings.TrimSpace(filterType)
	h.mu.RLock()
	defer h.mu.RUnlock()

	out := make([]ReportRecord, 0, h.count)
	for i := h.count - 1; i >= 0; i-- {
		rec := h.buf[(h.head+i)%h.capacity]
		if ft != "" && rec.Type != ft {
			continue
		}
		if len(rec.Items) > 0 {
			rec.Items = append([]ReportItemSummary(nil), rec.Items...)
		}
		out = append(out, rec)
	}
	return out
}

func (c *Client) ReportStatus(ctx context.Context, filterType string) ReportStatus {
	if c == nil {
		return ReportStatus{
			ConfigResult: "BTN disabled",
			Capacity:     DefaultReportHistoryCapacity,
			Records:      []ReportRecord{},
		}
	}

	c.mu.RLock()
	cfgOK := c.configSuccess
	cfgRes := c.configResult
	banAb, banHasStatus := c.abilityStatuses["submit_bans"]
	swarmAb, swarmHasStatus := c.abilityStatuses["submit_swarm"]
	banCfg, banNegotiated := c.abilityConfigs["submit_bans"]
	swarmCfg, swarmNegotiated := c.abilityConfigs["submit_swarm"]
	c.mu.RUnlock()

	buildChannel := func(name string, configured, negotiated bool, ac baseAbilityConfig, ab AbilityStatus, hasStatus bool) ReportChannelStatus {
		interval := ac.Interval
		if negotiated && interval <= 0 {
			interval = 600_000
		}
		sent, batches, failures := c.reportHistory.Stats(name)
		ch := ReportChannelStatus{
			Configured:      configured,
			Negotiated:      negotiated,
			Active:          configured && negotiated,
			IntervalMs:      interval,
			PoWCaptcha:      ac.PoWCaptcha,
			SessionSent:     sent,
			SessionBatches:  batches,
			SessionFailures: failures,
		}
		if hasStatus {
			ch.LastSuccess = ab.LastSuccess
			ch.LastMessage = ab.LastMessage
			ch.LastUpdateAt = ab.LastUpdateAt
		}
		return ch
	}

	bansCh := buildChannel("submit_bans", c.CanSubmitBans(false), banNegotiated, banCfg, banAb, banHasStatus)
	swarmCh := buildChannel("submit_swarm", c.CanSubmitSwarm(false), swarmNegotiated, swarmCfg, swarmAb, swarmHasStatus)

	if c.store != nil {
		cursor := int64(0)
		if v, ok, err := c.store.GetMeta(ctx, "btn.submit_bans.cursor"); err == nil && ok {
			if parsed, err := strconv.ParseInt(v, 10, 64); err == nil {
				cursor = parsed
			}
		}
		bansCh.Cursor = cursor
		if n, err := c.store.CountPendingReportableBans(ctx, cursor, c.opts.SubmitPrivate); err == nil {
			bansCh.PendingCount = n
		}
		if n, err := c.store.CountPendingSwarms(ctx, c.opts.SubmitPrivate); err == nil {
			swarmCh.PendingCount = n
		}
	}

	records := c.reportHistory.List(filterType)
	return ReportStatus{
		BTNEnabled:         c.opts.Enabled,
		ConfigSuccess:      cfgOK,
		ConfigResult:       cfgRes,
		SubmitBansEnabled:  c.CanSubmitBans(false),
		SubmitSwarmEnabled: c.CanSubmitSwarm(false),
		SubmitPrivate:      c.opts.SubmitPrivate,
		Authenticated:      strings.TrimSpace(c.opts.AppID) != "" && strings.TrimSpace(c.opts.AppSecret) != "",
		Bans:               bansCh,
		Swarm:              swarmCh,
		Capacity:           c.reportHistory.Capacity(),
		TotalStored:        c.reportHistory.Len(),
		Records:            records,
	}
}
