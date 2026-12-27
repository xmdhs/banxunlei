package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Store struct {
	db *sql.DB
}

type BanRecord struct {
	ID                 int64   `json:"id"`
	BanAt              int64   `json:"ban_at"`
	ExpireAt           int64   `json:"expire_at"`
	Unbanned           bool    `json:"unbanned"`
	Reportable         bool    `json:"reportable"`
	PeerIP             string  `json:"peer_ip"`
	PeerPort           int     `json:"peer_port"`
	PeerID             string  `json:"peer_id"`
	PeerClientName     string  `json:"peer_client_name"`
	PeerProgress       float64 `json:"peer_progress"`
	PeerFlag           string  `json:"peer_flag"`
	FromPeerTraffic    int64   `json:"from_peer_traffic"`
	ToPeerTraffic      int64   `json:"to_peer_traffic"`
	TorrentHash        string  `json:"torrent_hash"`
	TorrentName        string  `json:"torrent_name"`
	TorrentIdentifier  string  `json:"torrent_identifier"`
	TorrentIsPrivate   bool    `json:"torrent_is_private"`
	TorrentSize        int64   `json:"torrent_size"`
	DownloaderProgress float64 `json:"downloader_progress"`
	Module             string  `json:"module"`
	Rule               string  `json:"rule"`
	Description        string  `json:"description"`
	StructuredData     string  `json:"structured_data"`
}

type PCBState struct {
	Key                  string
	TrackingUploaded     int64
	LastReportUploaded   int64
	LastReportProgress   float64
	LastTorrentCompleted int64
	BanDelayWindowEnd    int64
	LastTimeSeen         int64
	FastPCBTestDone      bool
}

type SwarmObservation struct {
	TorrentIdentifier  string
	TorrentIsPrivate   bool
	TorrentSize        int64
	Downloader         string
	DownloaderProgress float64
	PeerIP             string
	PeerPort           int
	PeerID             string
	PeerClientName     string
	PeerProgress       float64
	PeerLastFlags      string
	Uploaded           int64
	Downloaded         int64
	ObservedAt         int64
}

type SwarmRecord struct {
	ID                    int64   `json:"id"`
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
	PeerLastFlags         string  `json:"peer_last_flags"`
	ToPeerTraffic         int64   `json:"to_peer_traffic"`
	ToPeerTrafficOffset   int64   `json:"to_peer_traffic_offset"`
	FromPeerTraffic       int64   `json:"from_peer_traffic"`
	FromPeerTrafficOffset int64   `json:"from_peer_traffic_offset"`
	FirstTimeSeen         int64   `json:"first_time_seen"`
	LastTimeSeen          int64   `json:"last_time_seen"`
}

type SwarmAck struct {
	ID                    int64
	ToPeerTrafficOffset   int64
	FromPeerTrafficOffset int64
	LastTimeSeen          int64
}

func Open(dbPath string) (*Store, error) {
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL&_foreign_keys=ON", dbPath)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single writer connection prevents SQLITE_BUSY under concurrent polling + WebUI + BTN sync.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	// Enable incremental auto_vacuum on freshly created databases so deleted rows can return pages to the OS.
	_, _ = s.db.Exec(`PRAGMA auto_vacuum = INCREMENTAL`)
	const schema = `
CREATE TABLE IF NOT EXISTS kv_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS ban_history (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ban_at INTEGER NOT NULL,
	expire_at INTEGER NOT NULL,
	unbanned INTEGER NOT NULL DEFAULT 0,
	reportable INTEGER NOT NULL DEFAULT 0,
	peer_ip TEXT NOT NULL,
	peer_port INTEGER NOT NULL DEFAULT 0,
	peer_id TEXT NOT NULL DEFAULT '',
	peer_client_name TEXT NOT NULL DEFAULT '',
	peer_progress REAL NOT NULL DEFAULT 0,
	peer_flag TEXT NOT NULL DEFAULT '',
	from_peer_traffic INTEGER NOT NULL DEFAULT 0,
	to_peer_traffic INTEGER NOT NULL DEFAULT 0,
	torrent_hash TEXT NOT NULL DEFAULT '',
	torrent_name TEXT NOT NULL DEFAULT '',
	torrent_identifier TEXT NOT NULL DEFAULT '',
	torrent_is_private INTEGER NOT NULL DEFAULT 0,
	torrent_size INTEGER NOT NULL DEFAULT 0,
	downloader_progress REAL NOT NULL DEFAULT 0,
	module TEXT NOT NULL DEFAULT '',
	rule TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	structured_data TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_ban_history_active ON ban_history(unbanned, expire_at);
CREATE INDEX IF NOT EXISTS idx_ban_history_ip ON ban_history(peer_ip);
CREATE INDEX IF NOT EXISTS idx_ban_history_report ON ban_history(reportable, id);

CREATE TABLE IF NOT EXISTS pcb_state (
	key TEXT PRIMARY KEY,
	tracking_uploaded INTEGER NOT NULL DEFAULT 0,
	last_report_uploaded INTEGER NOT NULL DEFAULT 0,
	last_report_progress REAL NOT NULL DEFAULT 0,
	last_torrent_completed INTEGER NOT NULL DEFAULT 0,
	ban_delay_window_end INTEGER NOT NULL DEFAULT 0,
	last_time_seen INTEGER NOT NULL DEFAULT 0,
	fast_pcb_test_done INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_pcb_state_seen ON pcb_state(last_time_seen);

CREATE TABLE IF NOT EXISTS swarm_tracker (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	torrent_identifier TEXT NOT NULL,
	torrent_is_private INTEGER NOT NULL DEFAULT 0,
	torrent_size INTEGER NOT NULL DEFAULT 0,
	downloader TEXT NOT NULL DEFAULT '',
	downloader_progress REAL NOT NULL DEFAULT 0,
	peer_ip TEXT NOT NULL,
	peer_port INTEGER NOT NULL DEFAULT 0,
	peer_id TEXT NOT NULL DEFAULT '',
	peer_client_name TEXT NOT NULL DEFAULT '',
	peer_progress REAL NOT NULL DEFAULT 0,
	peer_last_flags TEXT NOT NULL DEFAULT '',
	to_peer_traffic INTEGER NOT NULL DEFAULT 0,
	to_peer_traffic_offset INTEGER NOT NULL DEFAULT 0,
	from_peer_traffic INTEGER NOT NULL DEFAULT 0,
	from_peer_traffic_offset INTEGER NOT NULL DEFAULT 0,
	last_raw_uploaded INTEGER NOT NULL DEFAULT 0,
	last_raw_downloaded INTEGER NOT NULL DEFAULT 0,
	first_time_seen INTEGER NOT NULL,
	last_time_seen INTEGER NOT NULL,
	dirty INTEGER NOT NULL DEFAULT 1,
	UNIQUE(downloader, torrent_identifier, peer_ip, peer_port)
);

CREATE INDEX IF NOT EXISTS idx_swarm_tracker_dirty ON swarm_tracker(dirty, last_time_seen);
CREATE INDEX IF NOT EXISTS idx_swarm_tracker_seen ON swarm_tracker(last_time_seen);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate sqlite: %w", err)
	}
	if err := s.ensureColumn("pcb_state", "fast_pcb_test_done", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return fmt.Errorf("migrate pcb_state.fast_pcb_test_done: %w", err)
	}
	return nil
}

func (s *Store) ensureColumn(table, col, colDef string) error {
	rows, err := s.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, col) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, col, colDef))
	return err
}

func (s *Store) GetMeta(ctx context.Context, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM kv_meta WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO kv_meta(key, value, updated_at) VALUES(?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
`, key, value, now)
	return err
}

func (s *Store) InsertBan(ctx context.Context, r BanRecord) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
INSERT INTO ban_history(
	ban_at, expire_at, unbanned, reportable,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_flag,
	from_peer_traffic, to_peer_traffic,
	torrent_hash, torrent_name, torrent_identifier, torrent_is_private, torrent_size, downloader_progress,
	module, rule, description, structured_data
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`,
		r.BanAt, r.ExpireAt, boolToInt(r.Unbanned), boolToInt(r.Reportable),
		r.PeerIP, r.PeerPort, r.PeerID, r.PeerClientName, r.PeerProgress, r.PeerFlag,
		r.FromPeerTraffic, r.ToPeerTraffic,
		r.TorrentHash, r.TorrentName, r.TorrentIdentifier, boolToInt(r.TorrentIsPrivate), r.TorrentSize, r.DownloaderProgress,
		r.Module, r.Rule, r.Description, r.StructuredData,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

type ActiveBan struct {
	IP          string
	Port        int
	Expires     int64
	DirectUntil int64
}

func (s *Store) ActiveBans(ctx context.Context, nowMs int64) ([]ActiveBan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT peer_ip, MAX(peer_port), MAX(expire_at),
        MAX(CASE WHEN module != 'banxunlei.auto-range-ban' AND rule != 'pcb-fast-test' THEN expire_at ELSE 0 END)
        FROM ban_history WHERE unbanned=0 AND expire_at>? GROUP BY peer_ip ORDER BY peer_ip`, nowMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bans []ActiveBan
	for rows.Next() {
		var b ActiveBan
		if err := rows.Scan(&b.IP, &b.Port, &b.Expires, &b.DirectUntil); err != nil {
			return nil, err
		}
		bans = append(bans, b)
	}
	return bans, rows.Err()
}

func (s *Store) ListActiveBannedIPs(ctx context.Context, nowMs int64) (map[string]int64, error) {
	bans, err := s.ActiveBans(ctx, nowMs)
	if err != nil {
		return nil, err
	}
	ips := make(map[string]int64, len(bans))
	for _, b := range bans {
		ips[b.IP] = b.Expires
	}
	return ips, nil
}

// 首次升级时还没有上次同步的快照，由历史记录识别本程序曾写入的 IP。
func (s *Store) ManagedIPs(ctx context.Context, key string) ([]string, error) {
	if data, ok, err := s.GetMeta(ctx, key); err != nil || ok {
		return strings.Fields(data), err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT peer_ip FROM ban_history`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ips []string
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		ips = append(ips, ip)
	}
	return ips, rows.Err()
}

func (s *Store) MarkUnbannedByIP(ctx context.Context, ip string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE ban_history SET unbanned = 1 WHERE peer_ip = ? AND unbanned = 0`, ip)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) QueryBans(ctx context.Context, activeOnly bool, search string, page, pageSize int, nowMs int64) ([]BanRecord, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	var conds []string
	var args []any
	if activeOnly {
		conds = append(conds, "unbanned = 0 AND expire_at > ?")
		args = append(args, nowMs)
	}
	if strings.TrimSpace(search) != "" {
		like := "%" + strings.TrimSpace(search) + "%"
		conds = append(conds, "(peer_ip LIKE ? OR peer_client_name LIKE ? OR peer_id LIKE ? OR rule LIKE ? OR torrent_name LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM ban_history "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	queryArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.QueryContext(ctx, `
SELECT id, ban_at, expire_at, unbanned, reportable,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_flag,
	from_peer_traffic, to_peer_traffic,
	torrent_hash, torrent_name, torrent_identifier, torrent_is_private, torrent_size, downloader_progress,
	module, rule, description, structured_data
FROM ban_history `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var list []BanRecord
	for rows.Next() {
		r, err := scanBanRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		list = append(list, r)
	}
	return list, total, rows.Err()
}

func (s *Store) ListReportableBansAfter(ctx context.Context, afterID int64, limit int) ([]BanRecord, error) {
	return s.ReportableBans(ctx, afterID, limit)
}

func (s *Store) ReportableBans(ctx context.Context, afterID int64, limit int) ([]BanRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, ban_at, expire_at, unbanned, reportable,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_flag,
	from_peer_traffic, to_peer_traffic,
	torrent_hash, torrent_name, torrent_identifier, torrent_is_private, torrent_size, downloader_progress,
	module, rule, description, structured_data
FROM ban_history
WHERE reportable = 1 AND id > ?
ORDER BY id ASC
LIMIT ?
`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []BanRecord
	for rows.Next() {
		r, err := scanBanRecord(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) CountPendingReportableBans(ctx context.Context, afterID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM ban_history
WHERE reportable = 1 AND id > ?
`, afterID).Scan(&n)
	return n, err
}

func (s *Store) CountStats(ctx context.Context, nowMs, todayStartMs int64) (activeIPs, totalBans, todayBans int64, err error) {
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT peer_ip) FROM ban_history WHERE unbanned = 0 AND expire_at > ?`, nowMs).Scan(&activeIPs); err != nil {
		return
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ban_history`).Scan(&totalBans); err != nil {
		return
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ban_history WHERE ban_at >= ?`, todayStartMs).Scan(&todayBans); err != nil {
		return
	}
	return
}

func (s *Store) GetPCBState(ctx context.Context, key string) (PCBState, bool, error) {
	var st PCBState
	var fastDone int
	err := s.db.QueryRowContext(ctx, `
SELECT key, tracking_uploaded, last_report_uploaded, last_report_progress,
	last_torrent_completed, ban_delay_window_end, last_time_seen, fast_pcb_test_done
FROM pcb_state WHERE key = ?
`, key).Scan(
		&st.Key, &st.TrackingUploaded, &st.LastReportUploaded, &st.LastReportProgress,
		&st.LastTorrentCompleted, &st.BanDelayWindowEnd, &st.LastTimeSeen, &fastDone,
	)
	st.FastPCBTestDone = fastDone != 0
	if errors.Is(err, sql.ErrNoRows) {
		return PCBState{Key: key}, false, nil
	}
	if err != nil {
		return PCBState{}, false, err
	}
	return st, true, nil
}

// 每个种子的状态按键分批读取，避免逐个 peer 读写数据库。
func (s *Store) LoadPCBStates(ctx context.Context, keys []string) (map[string]PCBState, error) {
	states := make(map[string]PCBState, len(keys))
	for len(keys) > 0 {
		n := min(500, len(keys))
		args := make([]any, n)
		for i, k := range keys[:n] {
			args[i] = k
		}
		rows, err := s.db.QueryContext(ctx, `SELECT key, tracking_uploaded, last_report_uploaded, last_report_progress,
            last_torrent_completed, ban_delay_window_end, last_time_seen, fast_pcb_test_done FROM pcb_state WHERE key IN (?`+strings.Repeat(",?", n-1)+")", args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var st PCBState
			var fastDone int
			if err := rows.Scan(&st.Key, &st.TrackingUploaded, &st.LastReportUploaded, &st.LastReportProgress, &st.LastTorrentCompleted, &st.BanDelayWindowEnd, &st.LastTimeSeen, &fastDone); err != nil {
				rows.Close()
				return nil, err
			}
			st.FastPCBTestDone = fastDone != 0
			states[st.Key] = st
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		keys = keys[n:]
	}
	return states, nil
}

func (s *Store) UpsertPCBState(ctx context.Context, st PCBState) error {
	return s.UpsertPCBStates(ctx, []PCBState{st})
}

func (s *Store) UpsertPCBStates(ctx context.Context, states []PCBState) error {
	if len(states) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO pcb_state(
	key, tracking_uploaded, last_report_uploaded, last_report_progress,
	last_torrent_completed, ban_delay_window_end, last_time_seen, fast_pcb_test_done
) VALUES(?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
	tracking_uploaded = excluded.tracking_uploaded,
	last_report_uploaded = excluded.last_report_uploaded,
	last_report_progress = excluded.last_report_progress,
	last_torrent_completed = excluded.last_torrent_completed,
	ban_delay_window_end = excluded.ban_delay_window_end,
	last_time_seen = excluded.last_time_seen,
	fast_pcb_test_done = excluded.fast_pcb_test_done
`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, st := range states {
		if _, err = stmt.ExecContext(ctx, st.Key, st.TrackingUploaded, st.LastReportUploaded, st.LastReportProgress,
			st.LastTorrentCompleted, st.BanDelayWindowEnd, st.LastTimeSeen, boolToInt(st.FastPCBTestDone)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) CleanupPCBStateBefore(ctx context.Context, thresholdMs int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM pcb_state WHERE last_time_seen < ?`, thresholdMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CleanupBanHistoryBefore removes expired/unbanned ban history older than thresholdMs.
// When maxReportedID >= 0, reportable rows with id > maxReportedID are preserved until BTN reports them.
func (s *Store) CleanupBanHistoryBefore(ctx context.Context, thresholdMs, nowMs, maxReportedID int64) (int64, error) {
	var (
		res sql.Result
		err error
	)
	if maxReportedID >= 0 {
		res, err = s.db.ExecContext(ctx, `
DELETE FROM ban_history
WHERE ban_at < ?
  AND (unbanned = 1 OR expire_at <= ?)
  AND (reportable = 0 OR id <= ?)
`, thresholdMs, nowMs, maxReportedID)
	} else {
		res, err = s.db.ExecContext(ctx, `
DELETE FROM ban_history
WHERE ban_at < ?
  AND (unbanned = 1 OR expire_at <= ?)
`, thresholdMs, nowMs)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) IncrementalVacuum(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, `PRAGMA incremental_vacuum(200)`)
	_, _ = s.db.ExecContext(ctx, `PRAGMA optimize`)
}

func (s *Store) UpsertSwarmObservation(ctx context.Context, obs SwarmObservation) error {
	return s.UpsertSwarmObservations(ctx, []SwarmObservation{obs})
}

// UpsertSwarmObservations persists a batch of swarm peer observations in a single SQLite transaction.
func (s *Store) UpsertSwarmObservations(ctx context.Context, list []SwarmObservation) error {
	if len(list) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	selStmt, err := tx.PrepareContext(ctx, `
SELECT id, to_peer_traffic, to_peer_traffic_offset, from_peer_traffic, from_peer_traffic_offset,
	last_raw_uploaded, last_raw_downloaded, peer_id, peer_client_name, peer_last_flags
FROM swarm_tracker
WHERE downloader = ? AND torrent_identifier = ? AND peer_ip = ? AND peer_port = ?
`)
	if err != nil {
		return err
	}
	defer selStmt.Close()

	insStmt, err := tx.PrepareContext(ctx, `
INSERT INTO swarm_tracker(
	torrent_identifier, torrent_is_private, torrent_size, downloader, downloader_progress,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_last_flags,
	to_peer_traffic, to_peer_traffic_offset, from_peer_traffic, from_peer_traffic_offset,
	last_raw_uploaded, last_raw_downloaded, first_time_seen, last_time_seen, dirty
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
`)
	if err != nil {
		return err
	}
	defer insStmt.Close()

	updStmt, err := tx.PrepareContext(ctx, `
UPDATE swarm_tracker
SET torrent_is_private = ?,
	torrent_size = ?,
	downloader_progress = ?,
	peer_id = ?,
	peer_client_name = ?,
	peer_progress = ?,
	peer_last_flags = ?,
	to_peer_traffic = ?,
	to_peer_traffic_offset = ?,
	from_peer_traffic = ?,
	from_peer_traffic_offset = ?,
	last_raw_uploaded = ?,
	last_raw_downloaded = ?,
	last_time_seen = ?,
	dirty = 1
WHERE id = ?
`)
	if err != nil {
		return err
	}
	defer updStmt.Close()

	fallbackNow := time.Now().UnixMilli()
	for _, obs := range list {
		up := obs.Uploaded
		if up < 0 {
			up = 0
		}
		down := obs.Downloaded
		if down < 0 {
			down = 0
		}
		nowMs := obs.ObservedAt
		if nowMs <= 0 {
			nowMs = fallbackNow
		}

		var (
			id             int64
			prevTo         int64
			prevToOffset   int64
			prevFrom       int64
			prevFromOffset int64
			prevRawUp      int64
			prevRawDown    int64
			prevPeerID     string
			prevClientName string
			prevFlags      string
		)
		err := selStmt.QueryRowContext(ctx, obs.Downloader, obs.TorrentIdentifier, obs.PeerIP, obs.PeerPort).Scan(
			&id, &prevTo, &prevToOffset, &prevFrom, &prevFromOffset,
			&prevRawUp, &prevRawDown, &prevPeerID, &prevClientName, &prevFlags,
		)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err = insStmt.ExecContext(ctx,
				obs.TorrentIdentifier, boolToInt(obs.TorrentIsPrivate), obs.TorrentSize, obs.Downloader, obs.DownloaderProgress,
				obs.PeerIP, obs.PeerPort, obs.PeerID, obs.PeerClientName, obs.PeerProgress, obs.PeerLastFlags,
				up, up, down, down,
				up, down, nowMs, nowMs,
			); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}

		var deltaUp int64
		if up >= prevRawUp {
			deltaUp = up - prevRawUp
		} else {
			deltaUp = up
		}
		var deltaDown int64
		if down >= prevRawDown {
			deltaDown = down - prevRawDown
		} else {
			deltaDown = down
		}

		peerID := obs.PeerID
		if peerID == "" {
			peerID = prevPeerID
		}
		clientName := obs.PeerClientName
		if clientName == "" {
			clientName = prevClientName
		}
		flags := obs.PeerLastFlags
		if flags == "" {
			flags = prevFlags
		}

		if _, err = updStmt.ExecContext(ctx,
			boolToInt(obs.TorrentIsPrivate), obs.TorrentSize, obs.DownloaderProgress,
			peerID, clientName, obs.PeerProgress, flags,
			prevTo+deltaUp, prevToOffset+deltaUp,
			prevFrom+deltaDown, prevFromOffset+deltaDown,
			up, down, nowMs, id,
		); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

func (s *Store) ListDirtySwarms(ctx context.Context, limit int) ([]SwarmRecord, error) {
	return s.PendingSwarms(ctx, limit)
}

func (s *Store) PendingSwarms(ctx context.Context, limit int) ([]SwarmRecord, error) {
	if limit <= 0 || limit > 2000 {
		limit = 1000
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, torrent_identifier, torrent_is_private, torrent_size, downloader, downloader_progress,
	peer_ip, peer_port, peer_id, peer_client_name, peer_progress, peer_last_flags,
	to_peer_traffic, to_peer_traffic_offset, from_peer_traffic, from_peer_traffic_offset,
	first_time_seen, last_time_seen
FROM swarm_tracker
WHERE dirty = 1
ORDER BY last_time_seen ASC, id ASC
LIMIT ?
`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []SwarmRecord
	for rows.Next() {
		var r SwarmRecord
		var isPriv int
		if err := rows.Scan(
			&r.ID, &r.TorrentIdentifier, &isPriv, &r.TorrentSize, &r.Downloader, &r.DownloaderProgress,
			&r.PeerIP, &r.PeerPort, &r.PeerID, &r.PeerClientName, &r.PeerProgress, &r.PeerLastFlags,
			&r.ToPeerTraffic, &r.ToPeerTrafficOffset, &r.FromPeerTraffic, &r.FromPeerTrafficOffset,
			&r.FirstTimeSeen, &r.LastTimeSeen,
		); err != nil {
			return nil, err
		}
		r.TorrentIsPrivate = isPriv != 0
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) CountPendingSwarms(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM swarm_tracker
WHERE dirty = 1
`).Scan(&n)
	return n, err
}

func (s *Store) MarkSwarmsReported(ctx context.Context, acks []SwarmAck) error {
	if len(acks) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	stmt, err := tx.PrepareContext(ctx, `
UPDATE swarm_tracker
SET to_peer_traffic_offset = MAX(0, to_peer_traffic_offset - ?),
	from_peer_traffic_offset = MAX(0, from_peer_traffic_offset - ?),
	dirty = CASE WHEN last_time_seen <= ? AND to_peer_traffic_offset <= ? AND from_peer_traffic_offset <= ? THEN 0 ELSE 1 END
WHERE id = ?
`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, a := range acks {
		if _, err := stmt.ExecContext(ctx,
			a.ToPeerTrafficOffset, a.FromPeerTrafficOffset,
			a.LastTimeSeen, a.ToPeerTrafficOffset, a.FromPeerTrafficOffset,
			a.ID,
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

func (s *Store) CleanupSwarmBefore(ctx context.Context, thresholdMs int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM swarm_tracker WHERE last_time_seen < ?`, thresholdMs)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func scanBanRecord(rows *sql.Rows) (BanRecord, error) {
	var r BanRecord
	var unbanned, reportable, isPrivate int
	err := rows.Scan(
		&r.ID, &r.BanAt, &r.ExpireAt, &unbanned, &reportable,
		&r.PeerIP, &r.PeerPort, &r.PeerID, &r.PeerClientName, &r.PeerProgress, &r.PeerFlag,
		&r.FromPeerTraffic, &r.ToPeerTraffic,
		&r.TorrentHash, &r.TorrentName, &r.TorrentIdentifier, &isPrivate, &r.TorrentSize, &r.DownloaderProgress,
		&r.Module, &r.Rule, &r.Description, &r.StructuredData,
	)
	if err != nil {
		return BanRecord{}, err
	}
	r.Unbanned = unbanned != 0
	r.Reportable = reportable != 0
	r.TorrentIsPrivate = isPrivate != 0
	return r, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
