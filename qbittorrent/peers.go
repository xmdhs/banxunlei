package qbittorrent

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/samber/lo"
)

func getSome[T any](ctx context.Context, path string, c http.Client) (T, error) {
	var t T
	reqs, err := http.NewRequestWithContext(ctx, "GET", path, nil)
	if err != nil {
		return t, err
	}
	rep, err := c.Do(reqs)
	if err != nil {
		return t, err
	}
	defer rep.Body.Close()
	if rep.StatusCode != 200 {
		return t, ErrStatusNotOk(rep.StatusCode)
	}
	jr := json.NewDecoder(rep.Body)
	err = jr.Decode(&t)
	if err != nil {
		return t, err
	}
	return t, nil
}

type TorrentsInfo struct {
	Hash      string  `json:"hash"`
	State     string  `json:"state"`
	Name      string  `json:"name"`
	UpSpeed   int64   `json:"upspeed"`
	DlSpeed   int64   `json:"dlspeed"`
	TotalSize int64   `json:"total_size"`
	Size      int64   `json:"size"`
	Completed int64   `json:"completed"`
	Progress  float64 `json:"progress"`
	IsPrivate *bool   `json:"is_private"`
}

func (t TorrentsInfo) EffectiveSize() int64 {
	if t.TotalSize > 0 {
		return t.TotalSize
	}
	return t.Size
}

type TorrentProperties struct {
	IsPrivate *bool `json:"is_private"`
	PieceSize int64 `json:"piece_size"`
}

var (
	privateCacheMu sync.RWMutex
	privateCache   = map[string]bool{}
)

func (q *Qbit) GetAllTorrents(ctx context.Context) ([]TorrentsInfo, error) {
	return q.fetchTorrents(ctx, false)
}

func (q *Qbit) GetActiveTorrents(ctx context.Context) ([]TorrentsInfo, error) {
	return q.fetchTorrents(ctx, true)
}

func (q *Qbit) fetchTorrents(ctx context.Context, onlyActive bool) ([]TorrentsInfo, error) {
	const pageSize = 100
	offset := 0
	var all []TorrentsInfo
	seen := make(map[string]struct{})

	for {
		u, err := url.Parse(lo.Must(url.JoinPath(q.root, "/api/v2/torrents/info")))
		if err != nil {
			return nil, fmt.Errorf("fetchTorrents: %w", err)
		}
		v := url.Values{}
		if onlyActive {
			v.Set("filter", "active")
		}
		v.Set("limit", strconv.Itoa(pageSize))
		v.Set("offset", strconv.Itoa(offset))
		u.RawQuery = v.Encode()

		batch, err := getSome[[]TorrentsInfo](ctx, u.String(), q.c)
		if err != nil {
			return nil, fmt.Errorf("fetchTorrents: %w", err)
		}
		if len(batch) == 0 {
			break
		}
		added := 0
		for _, item := range batch {
			if _, ok := seen[item.Hash]; ok {
				continue
			}
			seen[item.Hash] = struct{}{}
			all = append(all, item)
			added++
		}
		if len(batch) < pageSize || added == 0 {
			break
		}
		offset += pageSize
	}
	return all, nil
}

// ResolveIsPrivate resolves whether a torrent is private, falling back to
// /api/v2/torrents/properties with an in-memory cache for older qBittorrent versions.
func (q *Qbit) ResolveIsPrivate(ctx context.Context, t TorrentsInfo) (bool, bool) {
	if t.IsPrivate != nil {
		return *t.IsPrivate, true
	}
	privateCacheMu.RLock()
	val, ok := privateCache[t.Hash]
	privateCacheMu.RUnlock()
	if ok {
		return val, true
	}

	u, err := url.Parse(lo.Must(url.JoinPath(q.root, "/api/v2/torrents/properties")))
	if err != nil {
		return false, false
	}
	v := url.Values{}
	v.Set("hash", t.Hash)
	u.RawQuery = v.Encode()

	props, err := getSome[TorrentProperties](ctx, u.String(), q.c)
	if err != nil || props.IsPrivate == nil {
		return false, false
	}
	isPriv := *props.IsPrivate
	privateCacheMu.Lock()
	if len(privateCache) > 8192 {
		clear(privateCache)
	}
	privateCache[t.Hash] = isPriv
	privateCacheMu.Unlock()
	return isPriv, true
}

type Peer struct {
	IP           string  `json:"ip"`
	Port         int     `json:"port"`
	PeerIdClient string  `json:"peer_id_client"`
	Client       string  `json:"client"`
	Connection   string  `json:"connection"`
	Progress     float64 `json:"progress"`
	Uploaded     int64   `json:"uploaded"`
	Downloaded   int64   `json:"downloaded"`
	UpSpeed      int64   `json:"up_speed"`
	DlSpeed      int64   `json:"dl_speed"`
	Flags        string  `json:"flags"`
}

func (p Peer) IsHandshaking() bool {
	return p.UpSpeed <= 0 && p.DlSpeed <= 0
}

type torrentPeers struct {
	Peers map[string]Peer `json:"peers"`
}

func (q *Qbit) GetPeers(ctx context.Context, hash string) ([]Peer, error) {
	u := lo.Must(url.Parse(lo.Must(url.JoinPath(q.root, "/api/v2/sync/torrentPeers"))))
	v := url.Values{}
	v.Set("hash", hash)
	u.RawQuery = v.Encode()

	t, err := getSome[torrentPeers](ctx, u.String(), q.c)
	if err != nil {
		return nil, fmt.Errorf("GetPeers: %w", err)
	}
	return lo.Values(t.Peers), nil
}

func (q *Qbit) BannedIPs(ctx context.Context) ([]string, error) {
	type preferences struct {
		Banned *string `json:"banned_IPs"`
	}
	prefs, err := getSome[preferences](ctx, lo.Must(url.JoinPath(q.root, "/api/v2/app/preferences")), q.c)
	if err != nil {
		return nil, fmt.Errorf("获取 qBittorrent 封禁列表: %w", err)
	}
	if prefs.Banned == nil {
		return nil, fmt.Errorf("qBittorrent 未返回 banned_IPs，拒绝覆盖")
	}
	return strings.Fields(*prefs.Banned), nil
}

func (q *Qbit) BanIps(ctx context.Context, ip []string) error {
	err := q.ChangeConfig(ctx, map[string]any{
		"banned_IPs": strings.Join(ip, "\n"),
	})
	if err != nil {
		return fmt.Errorf("BanIps: %w", err)
	}
	return nil
}

// BanPeers appends IPs to qBittorrent's ban list via /api/v2/transfer/banPeers without rebuilding the entire list.
func (q *Qbit) BanPeers(ctx context.Context, ips []string) error {
	if len(ips) == 0 {
		return nil
	}
	const batchSize = 200
	endpoint := lo.Must(url.JoinPath(q.root, "/api/v2/transfer/banPeers"))
	for i := 0; i < len(ips); i += batchSize {
		end := min(i+batchSize, len(ips))
		peers := make([]string, 0, end-i)
		for _, ip := range ips[i:end] {
			ip = strings.TrimSpace(ip)
			if ip == "" {
				continue
			}
			peers = append(peers, net.JoinHostPort(ip, "0"))
		}
		if len(peers) == 0 {
			continue
		}
		v := url.Values{}
		v.Set("peers", strings.Join(peers, "|"))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(v.Encode()))
		if err != nil {
			return fmt.Errorf("BanPeers: %w", err)
		}
		req.Header.Set("content-type", "application/x-www-form-urlencoded; charset=UTF-8")
		rep, err := q.c.Do(req)
		if err != nil {
			return fmt.Errorf("BanPeers: %w", err)
		}
		_ = rep.Body.Close()
		if rep.StatusCode != http.StatusOK {
			return fmt.Errorf("BanPeers: %w", ErrStatusNotOk(rep.StatusCode))
		}
	}
	return nil
}
