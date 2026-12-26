package store

import (
	"context"
	"net/netip"
	"strings"
	"time"
)

type BanFilter struct {
	ActiveOnly  bool
	Search      string
	Module      string
	TorrentHash string
	SortBy      string
	SortDesc    bool
	Page        int
	PageSize    int
	NowMs       int64
}

type TorrentStat struct {
	TorrentHash      string `json:"torrent_hash"`
	TorrentName      string `json:"torrent_name"`
	TorrentSize      int64  `json:"torrent_size"`
	TorrentIsPrivate bool   `json:"torrent_is_private"`
	BanCount         int64  `json:"ban_count"`
	UniqueIPs        int64  `json:"unique_ips"`
	TotalUploaded    int64  `json:"total_uploaded"`
	LastBanAt        int64  `json:"last_ban_at"`
}

type IPRank struct {
	IP             string `json:"ip"`
	BanCount       int64  `json:"ban_count"`
	UniqueTorrents int64  `json:"unique_torrents"`
	TotalUploaded  int64  `json:"total_uploaded"`
	LastClient     string `json:"last_client"`
	LastModule     string `json:"last_module"`
	LastBanAt      int64  `json:"last_ban_at"`
}

type DailyCount struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

type NamedCount struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

type ChartStats struct {
	Days       int          `json:"days"`
	Daily      []DailyCount `json:"daily"`
	ByModule   []NamedCount `json:"by_module"`
	TopClients []NamedCount `json:"top_clients"`
}

type PCBStateView struct {
	Key                  string  `json:"key"`
	TrackingUploaded     int64   `json:"tracking_uploaded"`
	LastReportUploaded   int64   `json:"last_report_uploaded"`
	LastReportProgress   float64 `json:"last_report_progress"`
	LastTorrentCompleted int64   `json:"last_torrent_completed"`
	BanDelayWindowEnd    int64   `json:"ban_delay_window_end"`
	LastTimeSeen         int64   `json:"last_time_seen"`
}

type IPDetail struct {
	IP    string         `json:"ip"`
	Bans  []BanRecord    `json:"bans"`
	Swarm []SwarmRecord  `json:"swarm"`
	PCB   []PCBStateView `json:"pcb"`
}

func (s *Store) QueryBansFiltered(ctx context.Context, f BanFilter) ([]BanRecord, int64, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize < 1 || f.PageSize > 200 {
		f.PageSize = 20
	}
	if f.NowMs <= 0 {
		f.NowMs = time.Now().UnixMilli()
	}

	var conds []string
	var args []any
	if f.ActiveOnly {
		conds = append(conds, "unbanned = 0 AND expire_at > ?")
		args = append(args, f.NowMs)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(peer_ip LIKE ? OR peer_client_name LIKE ? OR peer_id LIKE ? OR module LIKE ? OR rule LIKE ? OR torrent_name LIKE ? OR description LIKE ?)")
		args = append(args, like, like, like, like, like, like, like)
	}
	if m := strings.TrimSpace(f.Module); m != "" {
		conds = append(conds, "module = ?")
		args = append(args, m)
	}
	if th := strings.TrimSpace(f.TorrentHash); th != "" {
		conds = append(conds, "(torrent_hash = ? OR torrent_name = ?)")
		args = append(args, th, th)
	}

	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ban_history "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	orderCol := "id"
	switch f.SortBy {
	case "ban_at":
		orderCol = "ban_at"
	case "expire_at":
		orderCol = "expire_at"
	case "to_peer_traffic":
		orderCol = "to_peer_traffic"
	case "peer_progress":
		orderCol = "peer_progress"
	}
	dir := "DESC"
	if !f.SortDesc {
		dir = "ASC"
	}

	offset := (f.Page - 1) * f.PageSize
	queryArgs := append(append([]any{}, args...), f.PageSize, offset)
	rows, err := s.db.QueryContext(ctx, `
SELECT id, ban_at, expire_at, unbanned, reportable,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_flag,
	from_peer_traffic, to_peer_traffic,
	torrent_hash, torrent_name, torrent_identifier, torrent_is_private, torrent_size, downloader_progress,
	module, rule, description, structured_data
FROM ban_history `+where+` ORDER BY `+orderCol+` `+dir+`, id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	list := make([]BanRecord, 0)
	for rows.Next() {
		r, err := scanBanRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, r)
	}
	return list, total, rows.Err()
}

func (s *Store) ListDistinctModules(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT module FROM ban_history WHERE module != '' ORDER BY module ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) MarkAllUnbanned(ctx context.Context, nowMs int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE ban_history SET unbanned = 1 WHERE unbanned = 0 AND expire_at > ?`, nowMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) QueryTorrentStats(ctx context.Context, search string, page, pageSize int) ([]TorrentStat, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}

	var conds []string
	var args []any
	conds = append(conds, "(torrent_hash != '' OR torrent_name != '')")
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(torrent_name LIKE ? OR torrent_hash LIKE ?)")
		args = append(args, like, like)
	}
	where := "WHERE " + strings.Join(conds, " AND ")

	var total int64
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM (
	SELECT 1 FROM ban_history `+where+` GROUP BY COALESCE(NULLIF(torrent_hash, ''), torrent_name)
)`, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	queryArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.QueryContext(ctx, `
SELECT
	MAX(torrent_hash) AS torrent_hash,
	MAX(torrent_name) AS torrent_name,
	MAX(torrent_size) AS torrent_size,
	MAX(torrent_is_private) AS torrent_is_private,
	COUNT(*) AS ban_count,
	COUNT(DISTINCT peer_ip) AS unique_ips,
	SUM(to_peer_traffic) AS total_uploaded,
	MAX(ban_at) AS last_ban_at
FROM ban_history
`+where+`
GROUP BY COALESCE(NULLIF(torrent_hash, ''), torrent_name)
ORDER BY ban_count DESC, last_ban_at DESC
LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]TorrentStat, 0)
	for rows.Next() {
		var r TorrentStat
		var isPriv int
		if err := rows.Scan(
			&r.TorrentHash, &r.TorrentName, &r.TorrentSize, &isPriv,
			&r.BanCount, &r.UniqueIPs, &r.TotalUploaded, &r.LastBanAt,
		); err != nil {
			return nil, 0, err
		}
		r.TorrentIsPrivate = isPriv != 0
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Store) QueryIPRanks(ctx context.Context, search string, page, pageSize int) ([]IPRank, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}

	var conds []string
	var args []any
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(peer_ip LIKE ? OR peer_client_name LIKE ? OR module LIKE ?)")
		args = append(args, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT peer_ip) FROM ban_history `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	queryArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.QueryContext(ctx, `
SELECT
	b.peer_ip,
	COUNT(*) AS ban_count,
	COUNT(DISTINCT COALESCE(NULLIF(b.torrent_hash, ''), b.torrent_name)) AS unique_torrents,
	SUM(b.to_peer_traffic) AS total_uploaded,
	(SELECT bh.peer_client_name FROM ban_history bh WHERE bh.peer_ip = b.peer_ip ORDER BY bh.id DESC LIMIT 1) AS last_client,
	(SELECT bh.module FROM ban_history bh WHERE bh.peer_ip = b.peer_ip ORDER BY bh.id DESC LIMIT 1) AS last_module,
	MAX(b.ban_at) AS last_ban_at
FROM ban_history b
`+where+`
GROUP BY b.peer_ip
ORDER BY ban_count DESC, last_ban_at DESC
LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]IPRank, 0)
	for rows.Next() {
		var r IPRank
		if err := rows.Scan(
			&r.IP, &r.BanCount, &r.UniqueTorrents, &r.TotalUploaded,
			&r.LastClient, &r.LastModule, &r.LastBanAt,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (s *Store) QueryChartStats(ctx context.Context, days int, now time.Time) (ChartStats, error) {
	if days < 1 {
		days = 7
	}
	if days > 90 {
		days = 90
	}
	loc := now.Location()
	startDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(days - 1))
	startMs := startDay.UnixMilli()

	// 1. Daily trend (bucketed in local timezone)
	countsByDay := make(map[string]int64, days)
	rows, err := s.db.QueryContext(ctx, `SELECT ban_at FROM ban_history WHERE ban_at >= ?`, startMs)
	if err != nil {
		return ChartStats{}, err
	}
	for rows.Next() {
		var ts int64
		if err := rows.Scan(&ts); err != nil {
			rows.Close()
			return ChartStats{}, err
		}
		d := time.UnixMilli(ts).In(loc).Format("2006-01-02")
		countsByDay[d]++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ChartStats{}, err
	}
	rows.Close()

	daily := make([]DailyCount, 0, days)
	for i := 0; i < days; i++ {
		d := startDay.AddDate(0, 0, i).Format("2006-01-02")
		daily = append(daily, DailyCount{Date: d, Count: countsByDay[d]})
	}

	// 2. By module (within window)
	byModule := make([]NamedCount, 0)
	mRows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(NULLIF(module, ''), 'Unknown') AS name, COUNT(*) AS cnt
FROM ban_history
WHERE ban_at >= ?
GROUP BY name
ORDER BY cnt DESC`, startMs)
	if err != nil {
		return ChartStats{}, err
	}
	for mRows.Next() {
		var item NamedCount
		if err := mRows.Scan(&item.Name, &item.Count); err != nil {
			mRows.Close()
			return ChartStats{}, err
		}
		byModule = append(byModule, item)
	}
	if err := mRows.Err(); err != nil {
		mRows.Close()
		return ChartStats{}, err
	}
	mRows.Close()

	// 3. Top clients (within window)
	topClients := make([]NamedCount, 0)
	cRows, err := s.db.QueryContext(ctx, `
SELECT COALESCE(NULLIF(peer_client_name, ''), '(未知客户端)') AS name, COUNT(*) AS cnt
FROM ban_history
WHERE ban_at >= ?
GROUP BY name
ORDER BY cnt DESC
LIMIT 10`, startMs)
	if err != nil {
		return ChartStats{}, err
	}
	for cRows.Next() {
		var item NamedCount
		if err := cRows.Scan(&item.Name, &item.Count); err != nil {
			cRows.Close()
			return ChartStats{}, err
		}
		topClients = append(topClients, item)
	}
	if err := cRows.Err(); err != nil {
		cRows.Close()
		return ChartStats{}, err
	}
	cRows.Close()

	return ChartStats{
		Days:       days,
		Daily:      daily,
		ByModule:   byModule,
		TopClients: topClients,
	}, nil
}

func (s *Store) QueryIPDetail(ctx context.Context, ip string, limit int) (IPDetail, error) {
	ip = strings.TrimSpace(ip)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	detail := IPDetail{
		IP:    ip,
		Bans:  make([]BanRecord, 0),
		Swarm: make([]SwarmRecord, 0),
		PCB:   make([]PCBStateView, 0),
	}
	if ip == "" {
		return detail, nil
	}

	// 1. Recent bans for this IP
	bRows, err := s.db.QueryContext(ctx, `
SELECT id, ban_at, expire_at, unbanned, reportable,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_flag,
	from_peer_traffic, to_peer_traffic,
	torrent_hash, torrent_name, torrent_identifier, torrent_is_private, torrent_size, downloader_progress,
	module, rule, description, structured_data
FROM ban_history
WHERE peer_ip = ?
ORDER BY id DESC
LIMIT ?`, ip, limit)
	if err != nil {
		return detail, err
	}
	for bRows.Next() {
		r, err := scanBanRecord(bRows)
		if err != nil {
			bRows.Close()
			return detail, err
		}
		detail.Bans = append(detail.Bans, r)
	}
	if err := bRows.Err(); err != nil {
		bRows.Close()
		return detail, err
	}
	bRows.Close()

	// 2. Swarm observations for this IP
	sRows, err := s.db.QueryContext(ctx, `
SELECT id, torrent_identifier, torrent_is_private, torrent_size, downloader, downloader_progress,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_last_flags,
	to_peer_traffic, to_peer_traffic_offset, from_peer_traffic, from_peer_traffic_offset,
	first_time_seen, last_time_seen
FROM swarm_tracker
WHERE peer_ip = ?
ORDER BY last_time_seen DESC
LIMIT ?`, ip, limit)
	if err != nil {
		return detail, err
	}
	for sRows.Next() {
		var r SwarmRecord
		var isPriv int
		if err := sRows.Scan(
			&r.ID, &r.TorrentIdentifier, &isPriv, &r.TorrentSize, &r.Downloader, &r.DownloaderProgress,
			&r.PeerIP, &r.PeerPort, &r.PeerID, &r.PeerClientName, &r.PeerProgress, &r.PeerLastFlags,
			&r.ToPeerTraffic, &r.ToPeerTrafficOffset, &r.FromPeerTraffic, &r.FromPeerTrafficOffset,
			&r.FirstTimeSeen, &r.LastTimeSeen,
		); err != nil {
			sRows.Close()
			return detail, err
		}
		r.TorrentIsPrivate = isPriv != 0
		detail.Swarm = append(detail.Swarm, r)
	}
	if err := sRows.Err(); err != nil {
		sRows.Close()
		return detail, err
	}
	sRows.Close()

	// 3. PCB states matching this IP (exact or IPv4 /32 or IPv6 /56 prefix suffix)
	pcbPatterns := []string{"%|" + ip, "%|" + ip + "/%"}
	if addr, err := netip.ParseAddr(ip); err == nil {
		addr = addr.Unmap()
		if addr.Is4() {
			pcbPatterns = append(pcbPatterns, "%|"+netip.PrefixFrom(addr, 32).Masked().String())
		} else if addr.Is6() {
			pcbPatterns = append(pcbPatterns, "%|"+netip.PrefixFrom(addr, 56).Masked().String())
		}
	}
	var conds []string
	var pArgs []any
	for _, pat := range pcbPatterns {
		conds = append(conds, "key LIKE ?")
		pArgs = append(pArgs, pat)
	}
	pArgs = append(pArgs, limit)
	pRows, err := s.db.QueryContext(ctx, `
SELECT key, tracking_uploaded, last_report_uploaded, last_report_progress,
	last_torrent_completed, ban_delay_window_end, last_time_seen
FROM pcb_state
WHERE `+strings.Join(conds, " OR ")+`
ORDER BY last_time_seen DESC
LIMIT ?`, pArgs...)
	if err != nil {
		return detail, err
	}
	for pRows.Next() {
		var r PCBStateView
		if err := pRows.Scan(
			&r.Key, &r.TrackingUploaded, &r.LastReportUploaded, &r.LastReportProgress,
			&r.LastTorrentCompleted, &r.BanDelayWindowEnd, &r.LastTimeSeen,
		); err != nil {
			pRows.Close()
			return detail, err
		}
		detail.PCB = append(detail.PCB, r)
	}
	if err := pRows.Err(); err != nil {
		pRows.Close()
		return detail, err
	}
	pRows.Close()

	return detail, nil
}
